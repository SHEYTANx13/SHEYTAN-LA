package api

// v1.11.3 (2026-12-05 work order §7 Priority E) — SETTLE-REASON LOGGING.
//
// The 2026-12-05 operator session ended a chat run with:
//
//      run settled: outcome=error … replyChars=0 events=0 deltas=0
//
// and nothing else — zero engine lines, zero LLM lines, and no reason
// anywhere in app.log (llm.jsonl was not attached, and even a perfect
// llm.jsonl cannot explain a gate-stage refusal, which never reaches the
// LLM client). The counts-only settle summary is identifier-free by
// contract (v1.9.5), so the reason needs its own record: every error
// settle now leaves ONE bounded WARN line in app.log carrying its
// system-generated reason. These tests pin that contract.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// TestErrorSettleLeavesReasonInAppLog pins the end-to-end contract: the
// deterministic error settle (a run posted with NO model selected — the
// gate's fail-fast refusal) must leave its reason in app.log as one
// WARN [run] line naming the actual cause.
func TestErrorSettleLeavesReasonInAppLog(t *testing.T) {
	logDir := t.TempDir()
	mgr, err := logging.New(logDir)
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}

	prev := logging.Default()
	logging.SetDefault(mgr)
	t.Cleanup(func() {
		logging.SetDefault(prev)
		_ = mgr.Close()
	})

	// The shared fixture defaults are exactly the refusal precondition:
	// provider=local, no model selected, auto-start off — the run gate's
	// fail-fast path settles deterministically without any engine.
	server, _ := newTestServer(t)

	sessionID := createSessionForRun(t, server)
	postRunMessage(t, server, sessionID, "hello")

	deadline := time.Now().Add(30 * time.Second)
	var found string
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(filepath.Join(logDir, "app.log"))
		if err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.Contains(line, "run settled error:") {
					found = line
					break
				}
			}
		}
		if found != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if found == "" {
		t.Fatal("the error settle left no reason WARN in app.log")
	}
	if !strings.Contains(found, "WARN") || !strings.Contains(found, "[run]") {
		t.Fatalf("the settle reason must be one WARN [run] line, got %q", found)
	}
	if !strings.Contains(found, "no model is selected") {
		t.Fatalf("the settle reason must name the actual cause, got %q", found)
	}
}

// TestSettleErrorLogLineFlattensAndBounds pins the helper: multi-line
// engine-output tails collapse to one single-spaced line, the line is
// rune-bounded with an ellipsis, and an absent caption stays honest.
func TestSettleErrorLogLineFlattensAndBounds(t *testing.T) {
	got := settleErrorLogLine(
		"llama.cpp exited during startup: exit status 1\n\nEngine output (last lines):\nline one\nline two")

	if strings.ContainsAny(got, "\n\r") {
		t.Fatalf("multi-line caption must collapse to one line, got %q", got)
	}
	if strings.Contains(got, "  ") {
		t.Fatalf("collapsed line must be single-spaced, got %q", got)
	}
	if !strings.HasPrefix(got, "llama.cpp exited during startup: exit status 1 Engine output (last lines): line one") {
		t.Fatalf("flattened line lost its beginning, got %q", got)
	}

	long := settleErrorLogLine(strings.Repeat("x", 1000))
	if n := len([]rune(long)); n > settleErrorLogMaxRunes+1 {
		t.Fatalf("bounded line too long: %d runes (max %d+1)", n, settleErrorLogMaxRunes)
	}
	if !strings.HasSuffix(long, "…") {
		t.Fatalf("truncated line must end with an ellipsis, got %q", settleErrorLogLine(long))
	}

	if got := settleErrorLogLine("   \n\t  "); got != "(no reason recorded)" {
		t.Fatalf("empty caption must stay honest, got %q", got)
	}
}
