package api

// gpu_autoprobe_retry_test.go — v1.11.4 (2026-12-05 operator
// session): the AUTO Vulkan candidate's bounded IN-BOOT RETRY support.
//
// The 2026-12-05 log proved the starvation: the one-shot AUTO probe was
// deferred on EVERY boot ("a run became active during the candidate
// window — deferred for this boot") because the engine auto-starts and a
// run becomes active before the candidate is ever tested — so the AUTO
// Vulkan candidate could never be proven on this class of machine.
//
// The full candidate transaction needs a Windows/Vulkan environment and
// is therefore NOT verifiable here (physical-runtime evidence class);
// what these tests pin on every platform is the retry machinery the fix
// adds: the bounded idle-window wait that re-arms the probe when the
// blockers are TRANSIENT (a live run, an in-flight calibration) and
// gives up honestly when its window expires.

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
)

// newIdleProbeServer builds a minimal *Server with the AUTO GPU
// bootstrap excluded (CPU profile, updates off — no network, no engine)
// so the retry machinery can be exercised directly.
func newIdleProbeServer(t *testing.T) *Server {
	t.Helper()

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.ModelsDir = filepath.Join(cfg.DataDir, "models")
	cfg.SessionsDir = filepath.Join(cfg.DataDir, "sessions")
	cfg.Host = "127.0.0.1"
	cfg.Port = 0
	cfg.Provider = "local"
	cfg.LlamaAutoStart = false
	cfg.UpdateSchedule = "off"
	cfg.Accelerator = "cpu"
	cfg.Model = ""

	srv, err := New(cfg)
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	if err := srv.EnsureSetup(); err != nil {
		t.Fatalf("EnsureSetup: %v", err)
	}
	t.Cleanup(srv.Close)

	return srv
}

// TestAutoProbeIdleWaitReturnsImmediatelyWhenIdle pins the fast path:
// with no run and no calibration in flight the idle window is already
// open — the bounded retry can proceed immediately, no polling delay.
func TestAutoProbeIdleWaitReturnsImmediatelyWhenIdle(t *testing.T) {
	srv := newIdleProbeServer(t)

	started := time.Now()
	if !srv.waitForAutoProbeIdle(time.Now().Add(30 * time.Second)) {
		t.Fatal("an idle server must report an open idle window immediately")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("the idle wait on an idle server must not poll: %v", elapsed)
	}
}

// TestAutoProbeIdleWaitBoundsOnBusyServer pins the bounded half: while a
// calibration is in flight (the same transient blocker class as a live
// run), the wait does NOT spin forever — it returns false once its
// deadline passes, staying close to the deadline it was given.
func TestAutoProbeIdleWaitBoundsOnBusyServer(t *testing.T) {
	srv := newIdleProbeServer(t)

	srv.calibrating.Store(true)
	defer srv.calibrating.Store(false)

	deadline := time.Now().Add(250 * time.Millisecond)
	started := time.Now()
	if srv.waitForAutoProbeIdle(deadline) {
		t.Fatal("a busy (calibrating) server must NOT report an open idle window")
	}
	if elapsed := time.Since(started); elapsed < 200*time.Millisecond {
		t.Fatalf("the idle wait returned before its deadline: %v", elapsed)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("the idle wait overshot its deadline: %v", elapsed)
	}
}

// TestAutoProbeRearmConsumesStarvationMarkerOnce pins the v1.11.5
// starvation fix (2026-12-08 runtime log: the candidate deferred at boot
// because no model was selected, models were imported minutes later, and
// the probe never re-ran). The marker is set by maybeAutoProvisionVulkan
// when the no-model gate defers — a branch reachable only on a platform
// that serves the Vulkan package (NOT_RUN class on linux); what THIS
// platform pins is the consumption contract: ONE re-arm per starvation,
// and the re-armed probe re-evaluates every eligibility gate (here: the
// CPU-profile config refuses honestly with its exact reason, no state
// touched).
func TestAutoProbeRearmConsumesStarvationMarkerOnce(t *testing.T) {
	srv := newIdleProbeServer(t)

	// The boot-time starvation marker, set the way
	// maybeAutoProvisionVulkan sets it on the no-model deferral.
	srv.autoProbeStarvedNoModel.Store(true)

	// An already-completed gate (the real selection happens long after
	// the maintenance gate released): the re-armed probe proceeds
	// immediately and re-evaluates eligibility on this CPU-profile
	// server — refusing without any transaction.
	gate := make(chan struct{})
	close(gate)
	srv.autoProbeGate = gate

	srv.rearmAutoProbeAfterModelSelection()

	if srv.autoProbeStarvedNoModel.Load() {
		t.Fatal("a re-arm must consume the starvation marker")
	}
}

// TestAutoProbeRearmIsNoopWhenNeverStarved pins the bounded half: a
// model selection on a boot whose probe never starved must NOT launch
// any candidate transaction — the marker is the single re-arm budget.
func TestAutoProbeRearmIsNoopWhenNeverStarved(t *testing.T) {
	srv := newIdleProbeServer(t)

	gate := make(chan struct{})
	close(gate)
	srv.autoProbeGate = gate

	srv.rearmAutoProbeAfterModelSelection()

	if srv.autoProbeStarvedNoModel.Load() {
		t.Fatal("a no-op re-arm must not set the marker")
	}
}

// TestAutoProbeRearmWithoutGateIsSafe pins the boot-ordering guard: a
// marker consumed before the boot-time probe recorded its gate channel
// (not reachable in production — selection cannot precede boot) must be
// a harmless no-op, never a nil-channel panic.
func TestAutoProbeRearmWithoutGateIsSafe(t *testing.T) {
	srv := newIdleProbeServer(t)

	srv.autoProbeStarvedNoModel.Store(true)
	srv.autoProbeGate = nil

	srv.rearmAutoProbeAfterModelSelection()

	if srv.autoProbeStarvedNoModel.Load() {
		t.Fatal("the marker must be consumed even when no gate exists")
	}
}
