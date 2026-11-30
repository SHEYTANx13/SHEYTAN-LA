// Package dataplane is the local-first company-data plane spine
// (blueprint "DATA PLANE + CO-OP AI", 30 Nov 2026, Phase 1 foundation).
//
// It carries two layers, kept deliberately separate:
//
//   - An immutable, content-addressed object store. Original bytes are
//     hashed while they stream to disk, verified after the write, and
//     committed by an atomic rename into a digest-derived path. Object
//     keys are scoped by tenant/workspace so identical content never
//     deduplicates across a tenant boundary and never leaks existence
//     across scopes.
//   - The catalog ports (WorkspaceStore, DocumentStore) that the SQL
//     -backed store will implement. Per the blueprint's driver gate [R05]
//     the SQLite driver choice is deferred until every required desktop
//     and mobile build target compiles and runs database + FTS5 tests, so
//     this increment ships the contract plus a reference in-memory
//     implementation and NOTHING that activates at runtime: no config
//     flag, no runtime.Stack wiring, no API surface. The first wired
//     feature (Phase 2 ingest) lands the flag — defaulting off — together
//     with its reader.
//
// Storage rules enforced here (blueprint §4/§6):
//
//   - Hash the original byte stream as it is copied; verify the digest
//     after the write; never publish an object whose bytes did not verify.
//   - Write to a temporary file inside the store, then atomically rename
//     into the digest-derived location. A failed or canceled put leaves
//     no partial object behind.
//   - No unbounded reads: every Put is capped, the copy buffer is fixed,
//     and readers stream. os.Root bounds every filesystem operation;
//     symlink escapes are rejected by construction.
//   - Path components are validated identifiers (workspace slugs) or the
//     store's own 64-hex digests — user filenames never touch the path.
package dataplane

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// DefaultMaxObjectBytes is the per-object cap applied by NewObjectStore.
// It bounds a single put, not the store. Callers may tighten it per put
// via PutLimited.
const DefaultMaxObjectBytes int64 = 512 << 20 // 512 MiB

// copyBufferSize is the fixed streaming buffer. Puts never read a whole
// source into memory (blueprint: no in-memory whole-file copy).
const copyBufferSize = 128 * 1024

// ErrInvalid identifies rejected identifiers, scopes, digests or limits.
// ErrNotFound identifies a missing object or catalog record. Both are
// sentinel errors so callers can branch without string matching.
var (
	ErrInvalid  = errors.New("dataplane: invalid argument")
	ErrNotFound = errors.New("dataplane: not found")
)

// DefaultTenantID is the implicit single-tenant scope for local use.
// The tenant dimension stays explicit in paths so a future Team Hub
// never changes object identity (blueprint §14).
const DefaultTenantID = "local"

// slugPattern is the strict identifier contract for tenant/workspace
// identifiers. Anything outside it is rejected before it can reach a path.
var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// digestPattern is the store's own content identity: 64 lowercase hex.
var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Scope identifies the tenant/workspace boundary an object belongs to.
type Scope struct {
	TenantID    string
	WorkspaceID string
}

// tenant resolves the effective tenant for this scope.
func (s Scope) tenant() (string, error) {
	tenant := s.TenantID
	if tenant == "" {
		tenant = DefaultTenantID
	}
	if !slugPattern.MatchString(tenant) {
		return "", fmt.Errorf("%w: tenant id %q", ErrInvalid, s.TenantID)
	}
	return tenant, nil
}

// Validate enforces the identifier contract for both scope dimensions.
func (s Scope) Validate() error {
	if _, err := s.tenant(); err != nil {
		return err
	}
	if !slugPattern.MatchString(s.WorkspaceID) {
		return fmt.Errorf("%w: workspace id %q", ErrInvalid, s.WorkspaceID)
	}
	return nil
}

// dir returns the scope-relative directory for this scope (validated).
func (s Scope) dir() (string, error) {
	tenant, err := s.tenant()
	if err != nil {
		return "", err
	}
	if !slugPattern.MatchString(s.WorkspaceID) {
		return "", fmt.Errorf("%w: workspace id %q", ErrInvalid, s.WorkspaceID)
	}
	return filepath.Join(tenant, s.WorkspaceID), nil
}

// ObjectID is the hex-encoded SHA-256 content identity within a scope.
type ObjectID string

// PutResult reports one committed object.
type PutResult struct {
	ID    ObjectID
	Scope Scope
	// SizeBytes is the logical (uncompressed) size. StoredBytes equals it
	// today; a compression codec (blueprint §4) may diverge them later,
	// and a codec change must not change the content identity.
	SizeBytes   int64
	StoredBytes int64
	// Deduplicated is true when an object with the same digest already
	// existed in the same scope and the new bytes were not re-stored.
	Deduplicated bool
}

// ObjectStore is the content-addressed object store for one data root.
type ObjectStore struct {
	root *os.Root
	dir  string
	max  int64
}

// NewObjectStore opens (creating if needed) the object store under dir.
// The directory and every scope subdirectory are created 0700; objects
// are written 0600.
func NewObjectStore(dir string) (*ObjectStore, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("%w: empty object store root", ErrInvalid)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("dataplane: create object root: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("dataplane: open object root: %w", err)
	}
	return &ObjectStore{root: root, dir: dir, max: DefaultMaxObjectBytes}, nil
}

// Close releases the root handle.
func (o *ObjectStore) Close() error { return o.root.Close() }

// Dir reports the store root (for diagnostics only).
func (o *ObjectStore) Dir() string { return o.dir }

// objectRel derives the validated relative path for an object. Only the
// scope slug and the store's own digest reach the path.
func (o *ObjectStore) objectRel(scope Scope, id ObjectID) (string, error) {
	if !digestPattern.MatchString(string(id)) {
		return "", fmt.Errorf("%w: object id %q is not a sha256 digest", ErrInvalid, id)
	}
	base, err := scope.dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, string(id)), nil
}

// Put streams r into the store under scope with the store's default cap.
func (o *ObjectStore) Put(ctx context.Context, scope Scope, r io.Reader) (PutResult, error) {
	return o.put(ctx, scope, r, o.max)
}

// PutLimited behaves like Put with an explicit per-object cap. A cap of
// zero or less is invalid — an absent cap is never interpreted as
// unbounded (fail closed).
func (o *ObjectStore) PutLimited(ctx context.Context, scope Scope, r io.Reader, maxBytes int64) (PutResult, error) {
	if maxBytes <= 0 {
		return PutResult{}, fmt.Errorf("%w: maxBytes %d must be positive", ErrInvalid, maxBytes)
	}
	return o.put(ctx, scope, r, maxBytes)
}

// put is the single streaming path: hash while copying, verify after the
// write, commit by atomic rename. A canceled context, an over-limit
// source or a digest mismatch leaves the store unchanged (fail closed —
// no partial object is ever visible).
func (o *ObjectStore) put(ctx context.Context, scope Scope, r io.Reader, maxBytes int64) (PutResult, error) {
	if r == nil {
		return PutResult{}, fmt.Errorf("%w: nil source reader", ErrInvalid)
	}
	base, err := scope.dir()
	if err != nil {
		return PutResult{}, err
	}
	if err := o.root.MkdirAll(base, 0o700); err != nil {
		return PutResult{}, fmt.Errorf("dataplane: create scope dir: %w", err)
	}

	tmpName, err := randomTempName()
	if err != nil {
		return PutResult{}, err
	}
	tmpRel := filepath.Join(base, tmpName)

	cleanup := true
	defer func() {
		if cleanup {
			_ = o.root.Remove(tmpRel)
		}
	}()

	hash := sha256.New()
	size := int64(0)

	f, err := o.root.OpenFile(tmpRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return PutResult{}, fmt.Errorf("dataplane: create temp: %w", err)
	}

	buf := make([]byte, copyBufferSize)
readLoop:
	for {
		if err := ctx.Err(); err != nil {
			f.Close()
			return PutResult{}, fmt.Errorf("dataplane: put canceled: %w", err)
		}
		n, rerr := r.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if size+int64(n) > maxBytes {
				f.Close()
				return PutResult{}, fmt.Errorf("%w: object exceeds the %d byte cap", ErrInvalid, maxBytes)
			}
			if _, werr := hash.Write(chunk); werr != nil {
				f.Close()
				return PutResult{}, fmt.Errorf("dataplane: hash: %w", werr)
			}
			if _, werr := f.Write(chunk); werr != nil {
				f.Close()
				return PutResult{}, fmt.Errorf("dataplane: write temp: %w", werr)
			}
			size += int64(n)
		}
		switch rerr {
		case nil:
			// keep reading
		case io.EOF:
			break readLoop
		default:
			f.Close()
			return PutResult{}, fmt.Errorf("dataplane: read source: %w", rerr)
		}
	}

	id := ObjectID(hex.EncodeToString(hash.Sum(nil)))
	if err := f.Sync(); err != nil {
		f.Close()
		return PutResult{}, fmt.Errorf("dataplane: sync temp: %w", err)
	}
	if err := f.Close(); err != nil {
		return PutResult{}, fmt.Errorf("dataplane: close temp: %w", err)
	}

	// Verify after the write: re-read the temp file and confirm the bytes
	// on disk hash to the identity we are about to publish.
	if err := o.verifyFile(tmpRel, id); err != nil {
		return PutResult{}, fmt.Errorf("dataplane: temp verification failed: %w", err)
	}

	if existingSize, exists, statErr := o.stat(scope, id); statErr == nil && exists {
		// Dedupe inside the scope only (never across tenant boundaries):
		// the existing object already carries exactly these bytes.
		return PutResult{ID: id, Scope: scope, SizeBytes: existingSize, StoredBytes: existingSize, Deduplicated: true}, nil
	}

	destRel, err := o.objectRel(scope, id)
	if err != nil {
		return PutResult{}, err
	}
	if err := o.root.Rename(tmpRel, destRel); err != nil {
		// Either a concurrent put committed the same content first (fine —
		// dedupe) or a real failure (fail closed).
		if s2, exists, serr := o.stat(scope, id); serr == nil && exists {
			return PutResult{ID: id, Scope: scope, SizeBytes: s2, StoredBytes: s2, Deduplicated: true}, nil
		}
		return PutResult{}, fmt.Errorf("dataplane: commit object: %w", err)
	}
	cleanup = false

	return PutResult{ID: id, Scope: scope, SizeBytes: size, StoredBytes: size}, nil
}

// verifyFile re-reads rel and checks its bytes hash to id.
func (o *ObjectStore) verifyFile(rel string, id ObjectID) error {
	f, err := o.root.Open(rel)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.CopyBuffer(h, f, make([]byte, copyBufferSize)); err != nil {
		return err
	}
	got := ObjectID(hex.EncodeToString(h.Sum(nil)))
	if got != id {
		return fmt.Errorf("on-disk digest %s does not match %s", got, id)
	}
	return nil
}

// Open streams an object back. The returned reader is bounded to the
// object itself; callers wrap it if they need their own caps.
func (o *ObjectStore) Open(scope Scope, id ObjectID) (io.ReadCloser, int64, error) {
	rel, err := o.objectRel(scope, id)
	if err != nil {
		return nil, 0, err
	}
	f, err := o.root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, fmt.Errorf("%w: object %s in scope", ErrNotFound, id)
		}
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

// Stat reports whether an object exists and its size.
func (o *ObjectStore) Stat(scope Scope, id ObjectID) (size int64, exists bool, err error) {
	return o.stat(scope, id)
}

func (o *ObjectStore) stat(scope Scope, id ObjectID) (int64, bool, error) {
	rel, err := o.objectRel(scope, id)
	if err != nil {
		return 0, false, err
	}
	info, err := o.root.Lstat(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, false, nil
		}
		return 0, false, err
	}
	return info.Size(), true, nil
}

// Remove deletes one object. Callers own the reference decision: the
// catalog (not this store) proves no live document/version/chunk still
// references the object before reclaiming it (blueprint §8).
func (o *ObjectStore) Remove(scope Scope, id ObjectID) error {
	rel, err := o.objectRel(scope, id)
	if err != nil {
		return err
	}
	if err := o.root.Remove(rel); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: object %s in scope", ErrNotFound, id)
		}
		return err
	}
	return nil
}

// Verify re-hashes a stored object and compares it with its identity.
// This is the building block for the integrity sweeps and backup
// verification the blueprint requires; it returns a descriptive error on
// mismatch and ErrInvalid paths for malformed identities.
func (o *ObjectStore) Verify(scope Scope, id ObjectID) error {
	rel, err := o.objectRel(scope, id)
	if err != nil {
		return err
	}
	return o.verifyFile(rel, id)
}

// randomTempName produces an unpredictable temp file name inside the
// scope directory so concurrent puts never collide.
func randomTempName() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("dataplane: temp name: %w", err)
	}
	return ".put-" + hex.EncodeToString(b[:]) + ".tmp", nil
}
