package updater

// download_idempotency_test.go — Bug C (2026-12-18): the same tag +
// variant with an existing VERIFIED checksum is never downloaded twice.
// The contract is proven against a REAL loopback HTTP transfer (the same
// fixture the descriptor test uses): hit-counting server, repeated
// transactions, cache corruption recovery, and concurrent singleflight.
import (
	"errors"
	"os"
	"path/filepath"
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

	// The persistent cache survives the scratch deletion.
	if _, err := os.Stat(filepath.Join(cacheDir, filepath.Base(first))); err != nil {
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
	// broken checksum and re-download (never serve unverified bytes).
	cached := filepath.Join(cacheDir, AssetNameForVariant("b12119", VariantVulkan))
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
