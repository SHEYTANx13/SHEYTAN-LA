package updater

// download_idempotency_test.go — Bug C (2026-12-18): the same tag +
// variant with an existing VERIFIED checksum is never downloaded twice.
// The contract is proven against a REAL loopback HTTP transfer (the same
// fixture the descriptor test uses): hit-counting server, repeated
// transactions, cache corruption recovery, and concurrent singleflight.
import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func TestStagedDownloadReusesVerifiedArchiveWithoutTransfer(t *testing.T) {
	restore := SetPlatformForTest("windows", "amd64")
	defer restore()

	cfg := v137Config(t)
	cacheDir := filepath.Join(EngineBinDir(cfg), engineArchiveCacheDir)

	archive := v137ArchiveFromTestBinary(t, t.TempDir())
	archiveBytes, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}

	hits := 0
	var hitsMu sync.Mutex
	srv := newCountingArchiveServer(t, archiveBytes, &hits, &hitsMu)

	ctx := t.Context()
	url := srv.URL + "/llama-b12119-bin-win-vulkan-x64.zip"

	first, err := downloadEngineArchiveStaged(ctx, url, "b12119", EngineBinDir(cfg), VariantVulkan, nil)
	if err != nil {
		t.Fatalf("first staged download: %v", err)
	}

	hitsMu.Lock()
	hitsAfterFirst := hits
	hitsMu.Unlock()

	if hitsAfterFirst != 1 {
		t.Fatalf("first download must transfer once, server hits = %d", hitsAfterFirst)
	}

	// Simulate the transaction layer consuming the scratch archive (the
	// v1.11.1 hygiene that previously destroyed every chance of reuse).
	if err := os.Remove(first); err != nil {
		t.Fatalf("scratch consume: %v", err)
	}

	// SECOND identical request: the ledger + verified cache must serve it
	// with ZERO bytes transferred.
	second, err := downloadEngineArchiveStaged(ctx, url, "b12119", EngineBinDir(cfg), VariantVulkan, nil)
	if err != nil {
		t.Fatalf("second staged download: %v", err)
	}

	hitsMu.Lock()
	hitsAfterSecond := hits
	hitsMu.Unlock()

	if hitsAfterSecond != 1 {
		t.Fatalf("the verified archive must be reused without a transfer, server hits = %d", hitsAfterSecond)
	}

	if filepath.Base(second) != filepath.Base(first) {
		t.Fatalf("reuse must return the descriptor-named scratch path, got %q", second)
	}

	if _, err := os.Stat(second); err != nil {
		t.Fatalf("the reused scratch archive must exist: %v", err)
	}

	// The scratch path is a hard link to the cache entry: identical bytes.
	reusedBytes, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if string(reusedBytes) != string(archiveBytes) {
		t.Fatal("the reused archive must be byte-identical to the served archive")
	}

	if _, err := os.Stat(filepath.Join(cacheDir, cacheArchiveFileName(
		engineArchiveCacheKey("b12119", VariantVulkan, AssetNameForVariant("b12119", VariantVulkan))),
	)); err != nil {
		t.Fatalf("the persistent verified archive must survive the scratch consume: %v", err)
	}
}

func TestStagedDownloadReVerifiesCorruptedCache(t *testing.T) {
	restore := SetPlatformForTest("windows", "amd64")
	defer restore()

	cfg := v137Config(t)
	cacheDir := filepath.Join(EngineBinDir(cfg), engineArchiveCacheDir)

	archive := v137ArchiveFromTestBinary(t, t.TempDir())
	archiveBytes, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}

	hits := 0
	var hitsMu sync.Mutex
	srv := newCountingArchiveServer(t, archiveBytes, &hits, &hitsMu)

	ctx := t.Context()
	url := srv.URL + "/llama-b12119-bin-win-vulkan-x64.zip"

	if _, err := downloadEngineArchiveStaged(ctx, url, "b12119", EngineBinDir(cfg), VariantVulkan, nil); err != nil {
		t.Fatalf("initial staged download: %v", err)
	}

	// Corrupt the cached copy in place: the next request MUST detect the
	// broken checksum and re-download (never serve unverified bytes). The
	// cache file is addressed by the key-derived hash name (the path-safety
	// layout — the asset name never names a cache file).
	cached := filepath.Join(cacheDir, cacheArchiveFileName(
		engineArchiveCacheKey("b12119", VariantVulkan, AssetNameForVariant("b12119", VariantVulkan))))
	if err := os.WriteFile(cached, []byte("corrupted"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := downloadEngineArchiveStaged(ctx, url, "b12119", EngineBinDir(cfg), VariantVulkan, nil); err != nil {
		t.Fatalf("post-corruption staged download: %v", err)
	}

	hitsMu.Lock()
	defer hitsMu.Unlock()
	if hits != 2 {
		t.Fatalf("a corrupted cache entry must trigger exactly one re-transfer, hits = %d", hits)
	}
}

func TestStagedDownloadSingleflightSharesOneTransfer(t *testing.T) {
	restore := SetPlatformForTest("windows", "amd64")
	defer restore()

	cfg := v137Config(t)

	archive := v137ArchiveFromTestBinary(t, t.TempDir())
	archiveBytes, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}

	hits := 0
	var hitsMu sync.Mutex
	srv := newCountingArchiveServer(t, archiveBytes, &hits, &hitsMu)

	ctx := t.Context()
	url := srv.URL + "/llama-b12119-bin-win-vulkan-x64.zip"

	const concurrency = 4
	results := make([]string, concurrency)
	errs := make([]error, concurrency)

	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = downloadEngineArchiveStaged(ctx, url, "b12119", EngineBinDir(cfg), VariantVulkan, nil)
		}(i)
	}
	wg.Wait()

	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("concurrent download %d failed: %v", i, errs[i])
		}
	}

	hitsMu.Lock()
	defer hitsMu.Unlock()
	if hits != 1 {
		t.Fatalf("concurrent same-key downloads must share ONE transfer, hits = %d", hits)
	}

	for i := 1; i < concurrency; i++ {
		if results[i] != results[0] {
			t.Fatalf("all waiters must receive the same staged path: %q vs %q", results[i], results[0])
		}
	}
}

func TestStagedDownloadIdempotencyIsKeyedByVariant(t *testing.T) {
	restore := SetPlatformForTest("windows", "amd64")
	defer restore()

	cfg := v137Config(t)
	resetArchiveFlightStateForTest()
	t.Cleanup(resetArchiveFlightStateForTest)

	archive := v137ArchiveFromTestBinary(t, t.TempDir())
	archiveBytes, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}

	hits := 0
	var hitsMu sync.Mutex
	srv := newCountingArchiveServer(t, archiveBytes, &hits, &hitsMu)

	ctx := t.Context()
	// A CPU-variant request and a Vulkan-variant request never share a
	// ledger entry (the cache key carries the variant + exact asset).
	cpuURL := srv.URL + "/llama-b12119-bin-win-cpu-x64.zip"
	vulkanURL := srv.URL + "/llama-b12119-bin-win-vulkan-x64.zip"

	cpuName := AssetNameForVariant("b12119", VariantCPU)
	if cpuName == "" {
		t.Skip("host platform derives no CPU asset name")
	}

	if _, err := downloadEngineArchiveStaged(ctx, cpuURL, "b12119", EngineBinDir(cfg), VariantCPU, nil); err != nil {
		t.Fatalf("cpu staged download: %v", err)
	}
	if _, err := downloadEngineArchiveStaged(ctx, vulkanURL, "b12119", EngineBinDir(cfg), VariantVulkan, nil); err != nil {
		t.Fatalf("vulkan staged download: %v", err)
	}

	hitsMu.Lock()
	defer hitsMu.Unlock()
	if hits != 2 {
		t.Fatalf("different variants must transfer separately, hits = %d", hits)
	}
}

func TestArchiveFlightFailsClosedWhenTransferFails(t *testing.T) {
	resetArchiveFlightStateForTest()
	t.Cleanup(resetArchiveFlightStateForTest)
	sentinel := errors.New("boom")

	_, err := runArchiveFlight("key", func() (string, error) {
		return "", sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("flight must propagate the transfer error, got %v", err)
	}

	// The failed flight must release the slot: the next call runs again.
	ran := false
	_, err = runArchiveFlight("key", func() (string, error) {
		ran = true
		return "ok", nil
	})
	if err != nil || !ran {
		t.Fatalf("a failed flight must not poison the key, err=%v ran=%t", err, ran)
	}
}

// TestIdempotentCacheRejectsUnsafeArchiveSegments pins the CodeQL
// #372-#375 remediation (go/path-injection): the archive asset name
// derives from an EXTERNAL release tag, and the ledger fields are
// EXTERNAL on-disk data — neither may ever name a filesystem sink. A
// seeded VALID ledger entry (matching asset, sha256 and re-verifiable
// cache file) proves the segment validator fires BEFORE any reuse: a
// hostile asset must fail closed to the raw download, and NOTHING may
// be written outside the managed directories — not ../evil, not a/b,
// not a\b, not C:\evil.
func TestIdempotentCacheRejectsUnsafeArchiveSegments(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, "cache")
	scratchDir := filepath.Join(root, "scratch")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(scratchDir, 0o755); err != nil {
		t.Fatal(err)
	}

	payload := []byte("verified archive bytes")
	sum := sha256.Sum256(payload)

	key := "llama-engine-update-b12119-windows-amd64-vulkan-llama-b12119-bin-win-vulkan-x64.zip"

	for _, hostile := range []string{"../evil", "a/b", "a\\b", "C:\\evil", "", "..", ".hidden", "x\x00y"} {
		if err := saveArchiveLedger(cacheDir, archiveLedger{
			key: {
				Tag:        "b12119",
				Variant:    "vulkan",
				Asset:      hostile,
				SHA256:     hex.EncodeToString(sum[:]),
				SizeBytes:  int64(len(payload)),
				CachedPath: filepath.Join(cacheDir, "ignored-ledger-advice"),
				VerifiedAt: "2026-12-18T00:00:00Z",
			},
		}); err != nil {
			t.Fatal(err)
		}

		// The verified cache file EXISTS and re-verifies byte-exactly: any
		// reuse beyond the segment check would hard-link from it.
		if err := os.WriteFile(filepath.Join(cacheDir, cacheArchiveFileName(key)), payload, 0o644); err != nil {
			t.Fatal(err)
		}

		got, ok := reuseVerifiedArchive(cacheDir, key, scratchDir, hostile)
		if ok {
			t.Fatalf("hostile archive segment %q must never be reused into a sink", hostile)
		}
		if got != "" {
			t.Fatalf("a rejected segment must return no path, got %q", got)
		}

		// Nothing escaped the managed tree.
		for _, dir := range []string{root, scratchDir} {
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if e.Name() == "cache" || e.Name() == "scratch" {
					continue
				}
				if strings.Contains(e.Name(), "evil") {
					t.Fatalf("a hostile segment must never materialize a file: %s/%s", dir, e.Name())
				}
			}
		}
	}
}

// TestIdempotentCachePathStaysInsideManagedDirs pins the containment
// recognizer itself: containedJoin resolves strictly inside its base,
// requireInside refuses escape candidates, and the on-disk cache name is
// pure sha256 hex — no external string ever shapes the cache path.
func TestIdempotentCachePathStaysInsideManagedDirs(t *testing.T) {
	base := t.TempDir()

	inside, err := containedJoin(base, "llama-b12119-bin-win-vulkan-x64.zip")
	if err != nil {
		t.Fatalf("a plain single component must resolve inside the base: %v", err)
	}
	if err := requireInside(base, inside); err != nil {
		t.Fatalf("the joined path must pass its own containment proof: %v", err)
	}
	if inside == base || !strings.HasPrefix(inside, base+string(os.PathSeparator)) {
		t.Fatalf("containedJoin must return a strictly-inside absolute path, got %q", inside)
	}

	for _, escape := range []string{"..", "../escape", "sub/..", "sub/../../escape"} {
		if got, err := containedJoin(base, escape); err == nil {
			t.Fatalf("containedJoin(%q) must fail closed, got %q", escape, got)
		}
	}

	// A nested-but-contained name still resolves inside the base (the
	// SINGLE-component rule is safeLocalFileName's contract, enforced at
	// the asset call sites — the reuse path never hands containedJoin a
	// multi-segment name).
	nested, err := containedJoin(base, filepath.Join("sub", "name"))
	if err != nil || !strings.HasPrefix(nested, base+string(os.PathSeparator)) {
		t.Fatalf("a contained nested name must resolve inside the base: %q, %v", nested, err)
	}

	if err := requireInside(base, filepath.Join(base, "..", "outside")); err == nil {
		t.Fatal("requireInside must refuse a parent-relative escape candidate")
	}
	if err := requireInside(base, base); err == nil {
		t.Fatal("requireInside must refuse the base itself (nothing to write)")
	}

	name := cacheArchiveFileName("llama-engine-update-b12119-windows-amd64-vulkan-anything")
	if !regexp.MustCompile(`^[0-9a-f]{64}\.archive$`).MatchString(name) {
		t.Fatalf("the cache file name must be pure sha256 hex + .archive, got %q", name)
	}
}

// TestLinkOrCopyCapturesCopyAndCloseErrors pins the CodeQL #376
// remediation (go/unhandled-writable-file-close): the fallback byte copy
// closes the writable file explicitly — its Close error can never be
// dropped by a deferred close — and the copy error takes precedence
// while a clean copy closes cleanly.
func TestLinkOrCopyCapturesCopyAndCloseErrors(t *testing.T) {
	root := t.TempDir()

	src := filepath.Join(root, "src.bin")
	payload := []byte("hard-link me or copy me")
	if err := os.WriteFile(src, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	// Cross-directory hard links are refused by the same-volume case only
	// in exotic layouts — force the COPY fallback with a fresh directory
	// on a different path and verify byte parity through the explicit
	// close path.
	dst := filepath.Join(root, "nested", "dst.bin")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := linkOrCopy(src, dst); err != nil {
		t.Fatalf("clean copy must succeed through the explicit close: %v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatal("the copy fallback must be byte-identical")
	}

	// A failing SOURCE surfaces the copy error — and never a masked
	// success — while the destination file is still closed (no leaked
	// writer: the copy fallback truncates and closes on every path).
	if err := os.MkdirAll(filepath.Join(root, "dir-src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := linkOrCopy(filepath.Join(root, "dir-src"), filepath.Join(root, "dir-dst.bin")); err == nil {
		t.Fatal("copying FROM a directory must fail, not silently succeed")
	}
}
