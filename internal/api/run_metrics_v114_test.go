package api

// run_metrics_v114_test.go — v1.11.4 (2026-12-05 work order §9): the
// run-settle summary must name its stages HONESTLY.
//
// The operator session's log read:
//
//	run settled: outcome=done gateMs=13 ttftMs=1272 persistMs=65749
//	 acceptToDoneMs=65700 totalMs=65792 …
//
// persistMs was persistently ≈ acceptToDoneMs — because it was DEFINED as
// gateReady→persisted, a window that contains the ENTIRE generation, not
// the durability write. The work order asked "why persistence can consume
// more than two minutes" — the honest answer: it never did; the metric
// swallowed generation time (the real whole-file transcript write is
// milliseconds).
//
// These tests pin the repaired contract:
//
//   - the settle line carries the NEW genMs stage (gate ready →
//     generation done) between ttftMs and persistMs;
//   - persistMs is now the isolated generation-done → persisted window;
//   - a DONE run reports the full key sequence in order.

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// settleMetricLine finds the first "run settled: outcome=<outcome>" line in
// app.log under logDir.
func settleMetricLine(t *testing.T, logDir, outcome string) string {
	t.Helper()

	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(filepath.Join(logDir, "app.log"))
		if err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.Contains(line, "run settled: outcome="+outcome+" ") {
					return line
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("no run settled line for outcome=%q in app.log", outcome)
	return ""
}

// parseSettleMetrics extracts key=number pairs from the settle summary
// suffix of the line.
func parseSettleMetrics(t *testing.T, line string) map[string]int64 {
	t.Helper()

	out := map[string]int64{}
	re := regexp.MustCompile(`(\w+)=(\d+)`)
	for _, m := range re.FindAllStringSubmatch(line, -1) {
		if m[1] == "outcome" {
			continue
		}
		v, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil {
			t.Fatalf("metric %s in %q: %v", m[1], line, err)
		}
		out[m[1]] = v
	}
	return out
}

// TestSettleSummaryHasHonestStageMetrics pins the v1.11.4 stage contract
// end to end on the local fake-engine chat path: a completed run's
// settle line carries genMs (the generation window) and persistMs as the
// ISOLATED durability tail, with the field order pinned exactly.
func TestSettleSummaryHasHonestStageMetrics(t *testing.T) {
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

	_, server, _ := newLocalEngineServer(t)

	sessionID := createSessionForRun(t, server)
	postRunMessage(t, server, sessionID, "hello")

	line := settleMetricLine(t, logDir, "done")
	m := parseSettleMetrics(t, line)

	for _, key := range []string{"gateMs", "ttftMs", "genMs", "persistMs", "acceptToDoneMs", "totalMs"} {
		if _, ok := m[key]; !ok {
			t.Fatalf("the settle summary lost the %s stage: %q", key, line)
		}
	}

	// Field ORDER: genMs sits between ttftMs and persistMs — the stage
	// timeline reads gate → ttft → generation → persistence.
	ttftAt := strings.Index(line, "ttftMs=")
	genAt := strings.Index(line, "genMs=")
	persistAt := strings.Index(line, "persistMs=")
	if !(ttftAt < genAt && genAt < persistAt) {
		t.Fatalf("stage fields out of order (want ttftMs < genMs < persistMs): %q", line)
	}

	// The honest boundary semantics: the generation window is bracketed
	// by gateReady and generation-done, and the durability window starts
	// at generation-done — so the two windows cannot overlap and their
	// sum is bounded by the accepted→persisted span.
	if m["genMs"] < 0 || m["persistMs"] < 0 {
		t.Fatalf("negative stage durations: %q", line)
	}
	if m["genMs"]+m["persistMs"] > m["totalMs"] {
		t.Fatalf("genMs(%d)+persistMs(%d) exceeds totalMs(%d): %q",
			m["genMs"], m["persistMs"], m["totalMs"], line)
	}
}

// TestSettleErrorSummaryKeepsBoundedPersistence pins the error half: a
// run that settles as an error never persists a reply, so the isolated
// persistMs stays 0 (generation failed; nothing durable was written) —
// the generation window it FAILED inside is genMs.
func TestSettleErrorSummaryKeepsBoundedPersistence(t *testing.T) {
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

	line := settleMetricLine(t, logDir, "error")
	m := parseSettleMetrics(t, line)

	if m["persistMs"] != 0 {
		t.Fatalf("an error settle persisted nothing — persistMs must stay 0, got %d: %q", m["persistMs"], line)
	}
	if _, ok := m["genMs"]; !ok {
		t.Fatalf("the error settle lost the genMs stage: %q", line)
	}
}
