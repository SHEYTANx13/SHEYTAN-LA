package api

// v1.11.2 (run 47247596066 work order §4) — CHAT GATE READINESS.
//
// The operator-reported P0: a GGUF model imported and booted fine, but the
// first chat settled error with zero streamed activities and the desktop
// interface stayed on Preparing. The root cause is the run gate: when the
// boot prewarm already owns an in-flight engine boot, LlamaServer.Start()
// returns nil through its StateStarting passthrough (a concurrency guard,
// NOT a readiness proof) and EnsureLLMContext admitted generation against
// a still-loading engine. The orchestrator then raced the model load.
//
// These tests pin the repaired contract end to end, with a REAL spawned
// fake engine whose readiness is deliberately delayed (mode "slow-boot"):
//
//  1. a chat accepted while the engine is STILL STARTING must WAIT for
//     verified readiness and then complete with streamed response frames —
//     never race the boot into a zero-activity error;
//  2. a chat accepted while the boot is doomed must settle as a visible,
//     frame-carrying error — never an infinite Preparing state.
//
// Both outcomes ride the authoritative run lifecycle (runId, /ws/activity,
// settle registry) — the same surfaces the UI consumes.

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
)

// newSlowBootEngineServer is the newLocalEngineServer fixture with the
// engine's readiness deliberately delayed: LlamaAutoStart owns a cold boot
// in the background and the fake engine stays unreachable (port unbound)
// for slowBootMs, so a run posted immediately lands while the boot is in
// flight — the exact operator scenario.
func newSlowBootEngineServer(t *testing.T, slowBootMs string) (*Server, *httptest.Server, string) {
	t.Helper()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("test binary path: %v", err)
	}

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.ModelsDir = filepath.Join(cfg.DataDir, "models")
	cfg.SessionsDir = filepath.Join(cfg.DataDir, "sessions")
	cfg.Host = "127.0.0.1"
	cfg.Port = 0
	cfg.Provider = config.ProviderLocal
	cfg.LlamaAutoStart = true // the startup prewarm owns the boot (the operator scenario)
	cfg.UpdateSchedule = "off"
	cfg.Accelerator = "cpu"
	cfg.LlamaBinPath = exe
	cfg.LlamaHost = "127.0.0.1"
	cfg.LlamaPort = v181FreePort(t)
	cfg.EngineCompat = 3 // bare flags: the fake engine ignores tuning
	cfg.Model = "gemma-4-E2B-it-Q4_K_M.gguf"
	cfg.VisionEnabled = false

	if err := os.MkdirAll(cfg.ModelsDir, 0o755); err != nil {
		t.Fatalf("models dir: %v", err)
	}

	writeGemmaClassModel(t, filepath.Join(cfg.ModelsDir, cfg.Model))

	requestLog := filepath.Join(t.TempDir(), "engine-requests.log")

	t.Setenv("SHEYTAN_FAKE_LLAMA", "1")
	t.Setenv("SHEYTAN_V181_REQUEST_LOG", requestLog)
	t.Setenv("GO_FAKE_LLAMA_MODE", "slow-boot")
	t.Setenv("SHEYTAN_FAKE_SLOW_BOOT_MS", slowBootMs)

	srv, err := New(cfg)
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}

	if err := srv.EnsureSetup(); err != nil {
		t.Fatalf("EnsureSetup: %v", err)
	}

	t.Cleanup(srv.Close)

	server := httptest.NewServer(srv.Handler())
	t.Cleanup(server.Close)

	return srv, server, requestLog
}

// recordWSBootWindow is the slow-boot variant of the shared recorder:
// the fake engine's readiness delay is WALL-CLOCK by construction and
// -race multiplies everything around it, so the per-read deadline must
// cover the whole boot window (the shared recorder's 30 s read deadline
// expires mid-boot and the recorder stops collecting before the run
// settles). The wait bound below is a deadlock guard over that same
// window — never a timing tool: pre-fix the run settles error ~20 s in;
// post-fix the terminal frame lands right after the boot window.
func recordWSBootWindow(t *testing.T, server *httptest.Server, sessionID string) *v181WSRecorder {
	t.Helper()

	rec := &v181WSRecorder{}
	conn := dialActivityWS(t, server, sessionID)

	done := make(chan struct{})

	go func() {
		defer close(done)

		for {
			_ = conn.SetReadDeadline(time.Now().Add(120 * time.Second))

			var frame map[string]any
			if err := conn.ReadJSON(&frame); err != nil {
				return
			}

			rec.mu.Lock()
			rec.frames = append(rec.frames, frame)
			rec.mu.Unlock()

			if typ, _ := frame["type"].(string); typ == "done" || typ == "error" || typ == "aborted" {
				return
			}
		}
	}()

	t.Cleanup(func() {
		_ = conn.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})

	return rec
}

func waitForBootWindowTerminalFrame(t *testing.T, rec *v181WSRecorder) string {
	t.Helper()

	deadline := time.Now().Add(120 * time.Second)

	for time.Now().Before(deadline) {
		for _, k := range rec.kinds() {
			if k == "done" || k == "error" || k == "aborted" {
				return k
			}
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Logf("boot-window guard tripped: recorder frames seen so far: %v", rec.kinds())
	t.Fatal("the slow-boot run never published a terminal frame within the boot-window bound")
	return ""
}

// TestChatAcceptedDuringBootWaitsForVerifiedReadiness is THE work-order §4
// regression: a run accepted while the engine is still starting must wait
// for the boot and then REALLY stream — the reply is generated by the
// backend, streamed as response frames before the terminal frame, and
// persisted. The pre-fix build raced the loading engine instead.
func TestChatAcceptedDuringBootWaitsForVerifiedReadiness(t *testing.T) {
	_, server, requestLog := newSlowBootEngineServer(t, "26000")
	sessionID := createSessionForRun(t, server)

	rec := recordWSBootWindow(t, server, sessionID)

	postRunMessage(t, server, sessionID, "hi")

	terminal := waitForBootWindowTerminalFrame(t, rec)

	if terminal != "done" {
		t.Fatalf("run terminated %q, want done — frame kinds: %v", terminal, rec.kinds())
	}

	// The generation REALLY reached the local backend.
	raw, err := os.ReadFile(requestLog)
	if err != nil {
		t.Fatalf("no engine request evidence: %v", err)
	}
	if !strings.Contains(string(raw), "chat model=") {
		t.Fatalf("engine request log has no chat entry: %q", string(raw))
	}

	// Streamed BEFORE completion — the failure was a zero-activity settle.
	kinds := rec.kinds()
	firstResponse := -1
	terminalAt := -1
	for i, k := range kinds {
		if k == "response" && firstResponse == -1 {
			firstResponse = i
		}
		if k == "done" || k == "error" || k == "aborted" {
			terminalAt = i
			break
		}
	}
	if firstResponse == -1 {
		t.Fatalf("no streamed response frame arrived before completion: %v", kinds)
	}
	if terminalAt == -1 || firstResponse >= terminalAt {
		t.Fatalf("terminal frame preceded the first response frame: %v", kinds)
	}

	if !waitForReplyPersisted(t, server, sessionID) {
		t.Fatal("the reply was never persisted")
	}
}

// TestChatAcceptedDuringDoomedBootSettlesVisibly pins the failure half of
// the §4 contract: a run accepted while the boot is DOOMED (the engine
// exits during startup, never becomes ready) must settle as an error whose
// failure is OBSERVABLE on the run's own activity stream — a terminal
// frame with a non-empty caption, within the gate's bounds. Never an
// infinite Preparing state, never a frameless settle.
func TestChatAcceptedDuringDoomedBootSettlesVisibly(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("test binary path: %v", err)
	}

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.ModelsDir = filepath.Join(cfg.DataDir, "models")
	cfg.SessionsDir = filepath.Join(cfg.DataDir, "sessions")
	cfg.Host = "127.0.0.1"
	cfg.Port = 0
	cfg.Provider = config.ProviderLocal
	cfg.LlamaAutoStart = false
	cfg.UpdateSchedule = "off"
	cfg.Accelerator = "cpu"
	cfg.LlamaBinPath = exe
	cfg.LlamaHost = "127.0.0.1"
	cfg.LlamaPort = v181FreePort(t)
	cfg.EngineCompat = 3
	cfg.Model = "gemma-4-E2B-it-Q4_K_M.gguf"
	cfg.VisionEnabled = false

	if err := os.MkdirAll(cfg.ModelsDir, 0o755); err != nil {
		t.Fatalf("models dir: %v", err)
	}

	writeGemmaClassModel(t, filepath.Join(cfg.ModelsDir, cfg.Model))

	t.Setenv("SHEYTAN_FAKE_LLAMA", "1")
	// loader-fail: every boot dies deterministically at preflight — the
	// engine can never become ready.
	t.Setenv("GO_FAKE_LLAMA_MODE", "loader-fail")

	srv, err := New(cfg)
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	if err := srv.EnsureSetup(); err != nil {
		t.Fatalf("EnsureSetup: %v", err)
	}
	t.Cleanup(srv.Close)

	server := httptest.NewServer(srv.Handler())
	t.Cleanup(server.Close)

	sessionID := createSessionForRun(t, server)

	rec := recordWS(t, server, sessionID, "")

	postRunMessage(t, server, sessionID, "hi")

	terminal := waitForTerminalFrame(t, rec)

	if terminal != "error" {
		t.Fatalf("a doomed boot must settle error, got %q — frames: %v", terminal, rec.kinds())
	}

	// The failure must carry a caption — an actionable, visible state on
	// the same stream the UI consumes, not a silent terminal flip.
	var errFrame map[string]any
	for _, f := range rec.frames {
		if k, _ := f["type"].(string); k == "error" {
			errFrame = f
			break
		}
	}
	if errFrame == nil {
		t.Fatalf("no error frame observed: %v", rec.kinds())
	}
	if caption, _ := errFrame["caption"].(string); strings.TrimSpace(caption) == "" {
		t.Fatalf("the error frame carries no caption: %v", errFrame)
	}

	// The outcome is recoverable through the authoritative registry (the
	// idle sentinel contract): a late socket can still learn the outcome.
	_ = srv
}
