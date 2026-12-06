package api

// selection_gate_wait_v114_test.go — v1.11.4 (2026-12-05 operator
// session): the model-selection engine start must wait for the STARTUP
// MAINTENANCE GATE.
//
// The silent engine downgrade happened exactly here: the startup gate was
// mid-transaction (files-only install, no switchMu — a nil engine by
// design because no model was selected at gate decision time), the
// operator picked a model mid-install, and the selection's engine boot
// raced the gate's package swap: the binary stat landed in the
// rename-aside window, concluded "no engine installed", and re-provisioned
// through the pinned DefaultEngineTag — silently downgrading the freshly
// committed b13007 back to b10642 (then a manual update was needed).
//
// The run path already enforced the v1.6.0 P0 ordering invariant
// (maintenance completion < engine start); this test pins the SAME
// invariant for the model-selection start path:
//
//   1. while the maintenance gate is held open, a model selection must
//      NOT start the engine (the boot must block behind the gate);
//   2. after the gate completes, the very same selection flow boots the
//      engine and succeeds.

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/netcheck"
)

// newHeldGateEngineServer is the local fake-engine fixture whose startup
// maintenance gate is held open by a blocking latestTag seam until the
// returned release function is called. The gate then finishes WITHOUT an
// update (the seam answers the pinned default == the nothing-installed
// current tag), so no download or swap ever happens in this test.
func newHeldGateEngineServer(t *testing.T) (srv *Server, server *httptest.Server, releaseGate func()) {
	t.Helper()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("test binary path: %v", err)
	}

	netcheck.SetProbe(func() bool { return true })
	t.Cleanup(func() { netcheck.SetProbe(nil) })

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.ModelsDir = filepath.Join(cfg.DataDir, "models")
	cfg.SessionsDir = filepath.Join(cfg.DataDir, "sessions")
	cfg.Host = "127.0.0.1"
	cfg.Port = 0
	cfg.Provider = config.ProviderLocal
	cfg.LlamaAutoStart = true // the selection start path owns the boot here
	cfg.UpdateSchedule = "daily"
	cfg.LastUpdateCheck = "2020-01-01T00:00:00Z" // long expired → the gate runs
	cfg.Accelerator = "cpu"                      // keep the AUTO GPU bootstrap out of this fixture
	cfg.LlamaBinPath = exe
	cfg.LlamaHost = "127.0.0.1"
	cfg.LlamaPort = v181FreePort(t)
	cfg.EngineCompat = 3
	cfg.Model = "" // no model pre-selected — the selection flow selects one
	cfg.VisionEnabled = false

	if err := os.MkdirAll(cfg.ModelsDir, 0o755); err != nil {
		t.Fatalf("models dir: %v", err)
	}

	writeGemmaClassModel(t, filepath.Join(cfg.ModelsDir, "gemma-4-E2B-it-Q4_K_M.gguf"))

	t.Setenv("SHEYTAN_FAKE_LLAMA", "1")

	srv, err = New(cfg)
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	t.Cleanup(srv.Close)

	gateHold := make(chan struct{})
	var released atomic.Bool

	// The seam blocks the maintenance decision until released, then
	// answers the pinned default tag (== the effective current tag with
	// nothing installed) so the gate finishes "engine is current" —
	// deterministically, without any download.
	srv.seams = &maintenanceSeams{
		latestTag: func(ctx context.Context) (string, error) {
			select {
			case <-gateHold:
				return "b10642", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		},
	}

	release := func() {
		if released.CompareAndSwap(false, true) {
			close(gateHold)
		}
	}

	if err := srv.EnsureSetup(); err != nil {
		t.Fatalf("EnsureSetup: %v", err)
	}

	t.Cleanup(release)

	server = httptest.NewServer(srv.Handler())
	t.Cleanup(server.Close)

	return srv, server, release
}

// TestModelSelectionDoesNotStartEngineWhileGateHeld pins the ordering
// invariant: with the startup maintenance gate held open, a model
// selection must NOT boot the engine — the selection start path waits for
// the gate (pre-v1.11.4 it raced the gate's package swap and re-provisioned
// the pinned default engine, silently downgrading a freshly committed
// build). The SAME request then proceeds and completes once the gate
// finishes — the wait is a gate, not a refusal.
func TestModelSelectionDoesNotStartEngineWhileGateHeld(t *testing.T) {
	srv, server, release := newHeldGateEngineServer(t)

	type result struct {
		completed bool
		status    int
		body      string
	}

	resCh := make(chan result, 1)

	// The selection request rides a generous client timeout — it is
	// expected to BLOCK behind the held gate, then complete after the
	// release.
	go func() {
		client := &http.Client{Timeout: 90 * time.Second}

		resp, err := client.Post(
			server.URL+"/api/models/select",
			"application/json",
			strings.NewReader(`{"model":"gemma-4-E2B-it-Q4_K_M.gguf"}`),
		)
		if err != nil {
			resCh <- result{}
			return
		}
		defer resp.Body.Close()

		raw, _ := io.ReadAll(resp.Body)
		resCh <- result{completed: true, status: resp.StatusCode, body: string(raw)}
	}()

	// While the gate is held, the selection start must be parked behind
	// it. This window would EASILY cover an ungated fake-engine boot (the
	// pre-fix behavior: the request completed and the engine booted
	// here, racing the gate's package swap).
	time.Sleep(900 * time.Millisecond)

	if srv.llama.IsRunning() {
		t.Fatal("the engine booted while the maintenance gate was still open — the selection start raced the gate's package swap (the v1.11.4 downgrade defect class)")
	}

	// The blocked selection is parked mid-flow: neither the prewarm nor
	// the selection may start the engine before the gate completes. Now
	// release the gate; the SAME request must proceed, boot the engine
	// and complete successfully.
	release()

	select {
	case res := <-resCh:
		if !res.completed {
			t.Fatal("the model selection never completed after the gate was released")
		}
		if res.status != http.StatusOK {
			t.Fatalf("post-gate model selection status = %d, want 200, body = %s", res.status, res.body)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("the model selection never completed after the gate was released")
	}

	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if srv.llama.IsRunning() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("the engine never booted after the gate was released and the selection proceeded")
}

// TestSelectionGateWaitIsBounded pins the failure half: when the gate
// NEVER completes and the client walks away, the request context cancels
// and the server-side wait must unwind — never a start racing the gate,
// never an orphaned boot.
func TestSelectionGateWaitIsBounded(t *testing.T) {
	srv, server, release := newHeldGateEngineServer(t)

	// Gate stays held for the whole test; the client walks away after a
	// short wait — the request context cancels and the server-side wait
	// must unwind through the same path (this is the client-disconnect
	// half of the gate-wait contract, not a timing assertion).
	client := &http.Client{Timeout: 400 * time.Millisecond}

	resp, err := client.Post(
		server.URL+"/api/models/select",
		"application/json",
		strings.NewReader(`{"model":"gemma-4-E2B-it-Q4_K_M.gguf"}`),
	)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("the model selection completed under a held gate — unexpected")
	}

	// Give the server goroutine a moment to unwind its canceled context,
	// then confirm the engine was STILL never started.
	time.Sleep(300 * time.Millisecond)

	if srv.llama.IsRunning() {
		t.Fatal("the engine booted under a held gate after the selection request was abandoned")
	}

	// Release the gate INSIDE the test body: the background machinery the
	// release unblocks (the maintenance decision completing, the prewarm it
	// then releases) must settle while the server is fully alive — a
	// release that first fires during t.Cleanup races the TempDir teardown
	// (observed under -race as the logging sink writing past RemoveAll).
	release()

	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if srv.llama.IsRunning() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}

	// The prewarm boot is best-effort background work — the assertion of
	// record is the held-gate behavior above; do not fail on a slow boot.
	// Returning with the boot in flight is safe: the fixture's Close owns
	// the engine lifecycle from here.
}
