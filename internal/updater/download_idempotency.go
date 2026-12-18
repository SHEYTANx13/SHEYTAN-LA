package updater

// download_idempotency.go — the Bug-C contract (2026-12-18): startup,
// user-triggered and AUTO-probe engine updates must share ONE idempotent
// download state so the same tag + variant with an existing VERIFIED
// checksum is never downloaded twice in a row (the operator's log
// recorded three llama-b13408 archive transfers inside 84 seconds).
//
// Mechanism, stdlib only:
//   - a PERSISTENT verified-archive cache lives in <binDir>/.engine-cache/
//     (the scratch archive in .engine-download/ is consumed by the swap
//     and deleted by the transaction layer — it was never a cache);
//   - a JSON ledger records the verified identity of every archive
//     (tag + variant + asset + sha256 + size): a cache hit is re-hashed
//     before reuse — the checksum is verified EVERY time, never assumed;
//   - a process-wide singleflight collapses concurrent same-key
//     downloads into one transfer; waiters share the result.
//
// The scratch path handed to the transaction layer is a HARD LINK to the
// cached archive: deleting the scratch (the transaction's v1.11.1
// hygiene) never deletes the cache entry.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/downloader"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// archiveLedgerFileName is the verified-download ledger inside the cache
// directory.
const archiveLedgerFileName = "verified-archives.json"

// engineArchiveCacheDir is the persistent archive cache directory name
// beside the managed bin tree.
const engineArchiveCacheDir = ".engine-cache"

// verifiedArchiveEntry is ONE verified archive identity in the ledger.
type verifiedArchiveEntry struct {
	Tag        string `json:"tag"`
	Variant    string `json:"variant"`
	Asset      string `json:"asset"`
	SHA256     string `json:"sha256"`
	SizeBytes  int64  `json:"sizeBytes"`
	CachedPath string `json:"cachedPath"`
	VerifiedAt string `json:"verifiedAt"`
}

// archiveLedger is the on-disk map cache key → verified archive identity.
type archiveLedger map[string]verifiedArchiveEntry

// archiveFlight is one in-flight singleflight transfer.
type archiveFlight struct {
	done chan struct{}
	path string
	err  error
}

var (
	archiveFlightMu sync.Mutex
	archiveFlights  = map[string]*archiveFlight{}

	archiveLedgerMu sync.Mutex
)

// engineCacheDir resolves (and creates) the persistent archive cache dir.
func engineCacheDir(binDir string) (string, error) {
	dir := filepath.Join(binDir, engineArchiveCacheDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// loadArchiveLedger reads the ledger (missing/corrupt = empty — the cache
// then simply re-verifies or re-downloads; never trusts a broken ledger).
func loadArchiveLedger(cacheDir string) archiveLedger {
	data, err := os.ReadFile(filepath.Join(cacheDir, archiveLedgerFileName))
	if err != nil {
		return archiveLedger{}
	}

	var ledger archiveLedger
	if err := json.Unmarshal(data, &ledger); err != nil {
		return archiveLedger{}
	}

	return ledger
}

// saveArchiveLedger persists the ledger atomically (tmp + rename).
func saveArchiveLedger(cacheDir string, ledger archiveLedger) error {
	data, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		return err
	}

	path := filepath.Join(cacheDir, archiveLedgerFileName)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}

	return os.Rename(tmp, path)
}

// hashFile returns the lowercase hex sha256 and byte size of path.
func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}

	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// reuseVerifiedArchive returns a scratch path hard-linked to the cached
// archive when the ledger entry matches AND the cached file re-verifies
// byte-exactly (sha256 computed fresh — never assumed). ok=false means
// the caller must download.
func reuseVerifiedArchive(cacheDir, key, scratchDir, asset string) (string, bool) {
	archiveLedgerMu.Lock()
	ledger := loadArchiveLedger(cacheDir)
	entry, ok := ledger[key]
	archiveLedgerMu.Unlock()

	if !ok || entry.CachedPath == "" || entry.Asset != asset || entry.SHA256 == "" {
		return "", false
	}

	got, size, err := hashFile(entry.CachedPath)
	if err != nil || got != entry.SHA256 || size != entry.SizeBytes {
		// Corrupt or vanished cache entry: drop it and re-download.
		_ = os.Remove(entry.CachedPath)
		return "", false
	}

	scratch := filepath.Join(scratchDir, asset)
	_ = os.Remove(scratch)

	if err := linkOrCopy(entry.CachedPath, scratch); err != nil {
		return "", false
	}

	logging.Default().Info("updater",
		"reusing verified engine archive (idempotent download, 0 bytes transferred): %s (%s variant, sha256 %.12s…)",
		entry.Asset, entry.Variant, entry.SHA256)

	return scratch, true
}

// linkOrCopy creates dst as a hard link to src, falling back to a byte
// copy when the filesystem refuses links (different volumes).
func linkOrCopy(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}

// recordVerifiedArchive hard-links the fresh scratch archive into the
// persistent cache and records its verified identity in the ledger.
func recordVerifiedArchive(cacheDir, key, tag string, variant AssetVariant, asset string, res downloader.Result) {
	if res.SHA256 == "" || res.Path == "" {
		return
	}

	cached := filepath.Join(cacheDir, asset)
	_ = os.Remove(cached)

	if err := linkOrCopy(res.Path, cached); err != nil {
		return // the download itself succeeded; only the cache is skipped
	}

	archiveLedgerMu.Lock()
	ledger := loadArchiveLedger(cacheDir)
	ledger[key] = verifiedArchiveEntry{
		Tag:        tag,
		Variant:    string(variant),
		Asset:      asset,
		SHA256:     res.SHA256,
		SizeBytes:  res.Bytes,
		CachedPath: cached,
		VerifiedAt: time.Now().UTC().Format(time.RFC3339),
	}
	_ = saveArchiveLedger(cacheDir, ledger)
	archiveLedgerMu.Unlock()
}

// runArchiveFlight collapses concurrent same-key downloads into ONE
// transfer: the first caller runs fn, every waiter shares its outcome.
func runArchiveFlight(key string, fn func() (string, error)) (string, error) {
	archiveFlightMu.Lock()

	if fl, ok := archiveFlights[key]; ok {
		archiveFlightMu.Unlock()
		<-fl.done
		return fl.path, fl.err
	}

	fl := &archiveFlight{done: make(chan struct{})}
	archiveFlights[key] = fl
	archiveFlightMu.Unlock()

	fl.path, fl.err = fn()

	archiveFlightMu.Lock()
	delete(archiveFlights, key)
	archiveFlightMu.Unlock()

	close(fl.done)
	return fl.path, fl.err
}

// resetArchiveFlightStateForTest clears the singleflight table (tests
// only; production state is lifecycle-scoped by key).
func resetArchiveFlightStateForTest() {
	archiveFlightMu.Lock()
	archiveFlights = map[string]*archiveFlight{}
	archiveFlightMu.Unlock()
}

// downloadEngineArchiveStagedIdempotent is the idempotent wrapper around
// one raw staged transfer. The raw transfer keeps its own 5-minute
// context and exact-asset discipline.
func downloadEngineArchiveStagedIdempotent(
	ctx context.Context,
	url, tag, binDir string,
	variant AssetVariant,
	onProgress func(downloader.Progress),
	raw func(ctx context.Context, url, tag, binDir string, variant AssetVariant, onProgress func(downloader.Progress)) (string, error),
) (string, error) {
	asset := AssetNameForVariant(tag, variant)
	if asset == "" {
		return raw(ctx, url, tag, binDir, variant, onProgress)
	}

	key := engineArchiveCacheKey(tag, variant, asset)

	cacheDir, err := engineCacheDir(binDir)
	if err != nil {
		return raw(ctx, url, tag, binDir, variant, onProgress)
	}

	scratch := filepath.Join(binDir, ".engine-download")
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		return "", err
	}

	return runArchiveFlight(key, func() (string, error) {
		if path, ok := reuseVerifiedArchive(cacheDir, key, scratch, asset); ok {
			return path, nil
		}

		path, err := raw(ctx, url, tag, binDir, variant, onProgress)
		if err != nil {
			return "", err
		}

		res := downloader.Result{Path: path}
		if sha, size, hashErr := hashFile(path); hashErr == nil {
			res.SHA256 = sha
			res.Bytes = size
		}

		recordVerifiedArchive(cacheDir, key, tag, variant, asset, res)

		return path, nil
	})
}

var _ = fmt.Sprintf // keep fmt when wrappers are trimmed
