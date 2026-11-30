package dataplane

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// The object store contract tests (blueprint §4 content-addressed object
// rules and §6 memory-safety rules). Every failure path below must leave
// the store unchanged: no partial object, no temp residue.

func newTestStore(t *testing.T) (*ObjectStore, Scope) {
	t.Helper()
	store, err := NewObjectStore(filepath.Join(t.TempDir(), "objects"))
	if err != nil {
		t.Fatalf("NewObjectStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, Scope{WorkspaceID: "ws-main"}
}

func digestOf(b []byte) ObjectID {
	sum := sha256.Sum256(b)
	return ObjectID(hex.EncodeToString(sum[:]))
}

func TestObjectStorePutOpenRoundTrip(t *testing.T) {
	store, scope := newTestStore(t)
	payload := []byte("SHEYTAN-LA company data object\n")

	res, err := store.Put(context.Background(), scope, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if want := digestOf(payload); res.ID != want {
		t.Fatalf("digest = %s, want %s", res.ID, want)
	}
	if res.SizeBytes != int64(len(payload)) || res.StoredBytes != res.SizeBytes {
		t.Fatalf("sizes = %d/%d, want %d", res.SizeBytes, res.StoredBytes, len(payload))
	}
	if res.Deduplicated {
		t.Fatal("first put must not report deduplication")
	}

	r, size, err := store.Open(scope, res.ID)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer r.Close()
	got, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if size != int64(len(payload)) {
		t.Fatalf("size = %d, want %d", size, len(payload))
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("round-trip content mismatch")
	}
}

func TestObjectStoreDeduplicatesWithinScope(t *testing.T) {
	store, scope := newTestStore(t)
	payload := []byte("identical content")

	first, err := store.Put(context.Background(), scope, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("first put: %v", err)
	}
	second, err := store.Put(context.Background(), scope, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("second put: %v", err)
	}
	if first.ID != second.ID {
		t.Fatal("identical content must map to one identity")
	}
	if !second.Deduplicated {
		t.Fatal("second put must report deduplication")
	}
	// Exactly one file exists in the scope directory.
	entries, err := os.ReadDir(filepath.Join(store.Dir(), DefaultTenantID, scope.WorkspaceID))
	if err != nil {
		t.Fatalf("read scope dir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("scope dir holds %d entries, want 1 (no temp residue)", len(entries))
	}
}

func TestObjectStoreScopeIsolation(t *testing.T) {
	store, scopeA := newTestStore(t)
	scopeB := Scope{WorkspaceID: "ws-other"}
	payload := []byte("tenant-scoped bytes")

	resA, err := store.Put(context.Background(), scopeA, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("put A: %v", err)
	}
	resB, err := store.Put(context.Background(), scopeB, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("put B: %v", err)
	}
	if resB.Deduplicated {
		t.Fatal("identical content in another scope must NOT dedupe across workspaces")
	}
	if _, exists, err := store.Stat(scopeB, resA.ID); err != nil || !exists {
		t.Fatalf("stat B after put B: exists=%v err=%v", exists, err)
	}
	// The objects are separate files in separate scope directories.
	entriesA, err := os.ReadDir(filepath.Join(store.Dir(), DefaultTenantID, scopeA.WorkspaceID))
	if err != nil {
		t.Fatalf("read A: %v", err)
	}
	entriesB, err := os.ReadDir(filepath.Join(store.Dir(), DefaultTenantID, scopeB.WorkspaceID))
	if err != nil {
		t.Fatalf("read B: %v", err)
	}
	if len(entriesA) != 1 || len(entriesB) != 1 {
		t.Fatalf("scope entries A=%d B=%d, want 1/1", len(entriesA), len(entriesB))
	}
}

func TestObjectStoreRejectsUnsafeIdentifiers(t *testing.T) {
	store, scope := newTestStore(t)

	// Path traversal, absolute, uppercase and empty workspace ids are
	// rejected BEFORE any filesystem effect.
	for _, bad := range []string{"", "..", "../escape", "/abs", "UPPER", "has space", "a_b"} {
		if _, err := store.Put(context.Background(), Scope{WorkspaceID: bad}, strings.NewReader("x")); !errors.Is(err, ErrInvalid) {
			t.Fatalf("workspace id %q: err = %v, want ErrInvalid", bad, err)
		}
	}
	if _, err := store.Put(context.Background(), Scope{TenantID: "../evil", WorkspaceID: "ok"}, strings.NewReader("x")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("tenant traversal: err = %v, want ErrInvalid", err)
	}

	validDigest := ObjectID(strings.Repeat("ab", 32))
	for _, id := range []ObjectID{"", "../x", ObjectID(strings.Repeat("AB", 32)), ObjectID(strings.Repeat("a", 63))} {
		if _, _, err := store.Open(scope, id); !errors.Is(err, ErrInvalid) {
			t.Fatalf("object id %q: err = %v, want ErrInvalid", id, err)
		}
		if err := store.Verify(scope, id); !errors.Is(err, ErrInvalid) {
			t.Fatalf("verify id %q: err = %v, want ErrInvalid", id, err)
		}
	}
	if _, exists, err := store.Stat(scope, validDigest); err != nil || exists {
		t.Fatalf("valid unknown digest: exists=%v err=%v", exists, err)
	}
}

func TestObjectStoreCapIsFailClosed(t *testing.T) {
	store, scope := newTestStore(t)
	payload := bytes.Repeat([]byte("x"), 4096)

	_, err := store.PutLimited(context.Background(), scope, bytes.NewReader(payload), 1024)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("over-cap put: err = %v, want ErrInvalid", err)
	}
	if _, err := store.PutLimited(context.Background(), scope, bytes.NewReader(payload), 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("zero cap: err = %v, want ErrInvalid (no implicit unbounded put)", err)
	}
	// No object was published and no temp residue remains.
	entries, err := os.ReadDir(filepath.Join(store.Dir(), DefaultTenantID, scope.WorkspaceID))
	if err != nil {
		t.Fatalf("read scope dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed put left %d entries behind, want 0", len(entries))
	}
}

func TestObjectStoreCancelLeavesNoTrace(t *testing.T) {
	store, scope := newTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := store.Put(ctx, scope, bytes.NewReader(bytes.Repeat([]byte("y"), 2048)))
	if err == nil {
		t.Fatal("canceled put must fail")
	}
	entries, err := os.ReadDir(filepath.Join(store.Dir(), DefaultTenantID, scope.WorkspaceID))
	if err != nil {
		if os.IsNotExist(err) {
			return // scope dir not even created — fine
		}
		t.Fatalf("read scope dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("canceled put left %d entries, want 0", len(entries))
	}
}

func TestObjectStoreVerifyDetectsTampering(t *testing.T) {
	store, scope := newTestStore(t)
	payload := []byte("original bytes")

	res, err := store.Put(context.Background(), scope, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := store.Verify(scope, res.ID); err != nil {
		t.Fatalf("verify fresh object: %v", err)
	}

	// Tamper out-of-band (external corruption is exactly what Verify exists
	// to catch) and confirm the sweep fails closed.
	victim := filepath.Join(store.Dir(), DefaultTenantID, scope.WorkspaceID, string(res.ID))
	if err := os.WriteFile(victim, []byte("tampered"), 0o600); err != nil {
		t.Fatalf("tamper: %v", err)
	}
	if err := store.Verify(scope, res.ID); err == nil {
		t.Fatal("verify must fail on tampered bytes")
	}
}

func TestObjectStoreRejectsSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics differ on windows; os.Root behavior is exercised on unix lanes")
	}
	store, scope := newTestStore(t)
	payload := []byte("the real object")
	res, err := store.Put(context.Background(), scope, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	_ = res

	// A symlink placed where another object would live, pointing OUTSIDE
	// the store, must never be followed.
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	linkName := ObjectID(strings.Repeat("cd", 32))
	linkPath := filepath.Join(store.Dir(), DefaultTenantID, scope.WorkspaceID, string(linkName))
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, _, err := store.Open(scope, linkName); err == nil {
		t.Fatal("os.Root must reject a symlink escaping the store")
	}
}

func TestObjectStoreConcurrentIdenticalPuts(t *testing.T) {
	store, scope := newTestStore(t)
	payload := []byte("raced content")

	const n = 16
	ids := make([]ObjectID, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, err := store.Put(context.Background(), scope, bytes.NewReader(payload))
			ids[i], errs[i] = res.ID, err
		}(i)
	}
	wg.Wait()

	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("put %d failed: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("put %d produced identity %s, want %s", i, ids[i], ids[0])
		}
	}
	entries, err := os.ReadDir(filepath.Join(store.Dir(), DefaultTenantID, scope.WorkspaceID))
	if err != nil {
		t.Fatalf("read scope dir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("raced identical puts left %d files, want exactly 1", len(entries))
	}
}

func TestObjectStoreOpenMissingObject(t *testing.T) {
	store, scope := newTestStore(t)
	id := digestOf([]byte("never stored"))
	if _, _, err := store.Open(scope, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("open missing: err = %v, want ErrNotFound", err)
	}
	if err := store.Remove(scope, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("remove missing: err = %v, want ErrNotFound", err)
	}
}
