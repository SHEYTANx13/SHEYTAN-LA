package wailsdebug

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// newDebugLogManager installs a canonical Manager over a fresh TempDir
// as the process-wide default (same wiring the central runtime logger
// runs under in production). The Manager's sinks are closed through
// t.Cleanup, registered AFTER t.TempDir's own cleanup, so LIFO order
// runs the close BEFORE the TempDir RemoveAll — on Windows an open
// app.log cannot be unlinked (run-46785222957 root cause:
// ERROR_SHARING_VIOLATION failed the TempDir cleanup of every test that
// leaked the handle; Linux unlinks open files and hid the defect).
func newDebugLogManager(t *testing.T) *logging.Manager {
	t.Helper()

	mgr, err := logging.New(t.TempDir())
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}

	prev := logging.Default()
	t.Cleanup(func() { logging.SetDefault(prev) })
	t.Cleanup(func() { mgr.Close() })
	logging.SetDefault(mgr)

	return mgr
}

// recentLines returns the manager's recent ring as one string for
// substring assertions.
func recentLines(t *testing.T, mgr *logging.Manager, n int) string {
	t.Helper()

	var sb strings.Builder
	for _, e := range mgr.RecentParsed(n) {
		sb.WriteString(e.Raw)
		sb.WriteString("\n")
	}
	return sb.String()
}

// TestEventLedgerLifecycle pins register/unregister/active/drain.
func TestEventLedgerLifecycle(t *testing.T) {
	ledger := NewEventLedger()

	h1 := ledger.Register("workspace:opened", "shell")
	h2 := ledger.Register("workspace:focus", "shell")
	h3 := ledger.Register("theme:changed", "theme")

	active := ledger.Active()
	if len(active) != 3 || active[0].Handle > active[1].Handle || active[1].Handle > active[2].Handle {
		t.Fatalf("active must be handle-ordered, got %+v", active)
	}
	if active[0].Name != "workspace:opened" || active[0].Owner != "shell" {
		t.Fatalf("subscription metadata lost: %+v", active[0])
	}

	if !ledger.Unregister(h3) {
		t.Fatal("unregister of a live handle must succeed")
	}
	if ledger.Unregister(h3) {
		t.Fatal("double unregister must be reported false, never a panic")
	}
	if removed := ledger.Drain("shell"); removed != 2 {
		t.Fatalf("drain must release both shell subscriptions, got %d", removed)
	}
	if len(ledger.Active()) != 0 {
		t.Fatalf("ledger must be empty after drain, got %+v", ledger.Active())
	}
	_ = h1
	_ = h2
}

// TestEventLedgerLeaksAndBound pins leak detection with an injected
// clock and the eviction bound.
func TestEventLedgerLeaksAndBound(t *testing.T) {
	ledger := NewEventLedger()
	base := time.Unix(1700000000, 0)
	clock := base
	ledger.now = func() time.Time { return clock }

	ledger.Register("stale:event", "old-owner")
	clock = base.Add(10 * time.Minute)
	ledger.Register("fresh:event", "shell")

	leaks := ledger.Leaks(5 * time.Minute)
	if len(leaks) != 1 || leaks[0].Name != "stale:event" {
		t.Fatalf("only the stale subscription must leak, got %+v", leaks)
	}

	// Bound: filling past the cap evicts the oldest entries and counts
	// them (two admissions beyond the cap: the stale one and the next
	// oldest — the count is deterministic even under timestamp ties).
	for i := 0; i < eventLedgerCap; i++ {
		ledger.Register(fmt.Sprintf("fill:%d", i), "filler")
	}
	if len(ledger.Active()) != eventLedgerCap {
		t.Fatalf("ledger must hold exactly the cap, got %d", len(ledger.Active()))
	}
	if ledger.EvictedCount() != 2 {
		t.Fatalf("exactly two evictions expected, got %d", ledger.EvictedCount())
	}
}

// TestBindingCallOutcomes covers success, error, pre-cancelled context
// and contained panic, with forwarding pinned against the real central
// logger.
func TestBindingCallOutcomes(t *testing.T) {
	mgr := newDebugLogManager(t)
	binding := NewBinding()

	if err := binding.Call(context.Background(), "list-workspaces", func(ctx context.Context) error {
		return nil
	}); err != nil {
		t.Fatalf("clean call must succeed, got %v", err)
	}

	err := binding.Call(context.Background(), "open-workspace", func(ctx context.Context) error {
		return errors.New("workspace store unavailable")
	})
	if err == nil || !strings.Contains(err.Error(), "workspace store unavailable") {
		t.Fatalf("error must pass through, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = binding.Call(ctx, "send-event", func(ctx context.Context) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled context must fail fast with ctx.Err(), got %v", err)
	}

	err = binding.Call(context.Background(), "explode", func(ctx context.Context) error {
		panic("boom-binding")
	})
	if err == nil || !strings.Contains(err.Error(), "panic in wails/binding/explode") {
		t.Fatalf("panic must be contained as a typed error, got %v", err)
	}

	lines := recentLines(t, mgr, 50)
	if !strings.Contains(lines, "WARN  [wails] binding open-workspace: workspace store unavailable") {
		t.Fatalf("error binding must reach the central log as a warning; got %q", lines)
	}
	if !strings.Contains(lines, "WARN  [wails] recoverable: binding send-event: context canceled") {
		t.Fatalf("cancellation must reach the central log as recoverable; got %q", lines)
	}
	if !strings.Contains(lines, "ERROR [crash] recovered panic: boom-binding") {
		t.Fatalf("the contained binding panic must reach the central crash catcher; got %q", lines)
	}

	history := binding.Recent(10)
	if len(history) != 4 {
		t.Fatalf("history must keep 4 outcomes, got %d", len(history))
	}
	if history[0].Name != "list-workspaces" || !history[0].OK {
		t.Fatalf("history order corrupted: %+v", history[0])
	}
}

// TestBindingHistoryBound pins the bounded history.
func TestBindingHistoryBound(t *testing.T) {
	binding := NewBinding()

	for i := 0; i < bindingHistoryCap+20; i++ {
		_ = binding.Call(context.Background(), "ping", func(ctx context.Context) error { return nil })
	}

	history := binding.Recent(bindingHistoryCap + 100)
	if len(history) != bindingHistoryCap {
		t.Fatalf("history must stay bounded at %d, got %d", bindingHistoryCap, len(history))
	}
	if history[len(history)-1].Name != "ping" || !history[len(history)-1].OK {
		t.Fatalf("the newest outcome must be kept: %+v", history[len(history)-1])
	}
}

// TestLifecycleSlowStageAndErrors pins the stage recorder: slow stages
// warn, failing stages forward classified, and the history stays bounded.
func TestLifecycleSlowStageAndErrors(t *testing.T) {
	mgr := newDebugLogManager(t)
	ledger := NewEventLedger()
	lifecycle := NewLifecycleWithBudget(ledger, 10*time.Millisecond)

	time.Sleep(20 * time.Millisecond) // deterministic budget overrun for the first stage
	lifecycle.Mark(StageStartup, nil)
	lifecycle.Mark(StageWindowOpen, errors.New("runtime refused the window"))

	lines := recentLines(t, mgr, 50)
	if !strings.Contains(lines, "WARN  [wails] lifecycle stage startup took") {
		t.Fatalf("the slow stage must be reported as a degradation; got %q", lines)
	}
	if !strings.Contains(lines, "WARN  [wails] lifecycle stage window-open: runtime refused the window") {
		t.Fatalf("the failing stage must reach the central log; got %q", lines)
	}

	history := lifecycle.History(10)
	if len(history) != 2 || history[1].Stage != StageWindowOpen || history[1].OK {
		t.Fatalf("stage history corrupted: %+v", history)
	}
	// The first record's SincePrev must reflect the elapsed time between
	// construction and the first mark (the deliberate 20ms wait).
	if history[0].SincePrev < 20*time.Millisecond {
		t.Fatalf("SincePrev must measure from the previous mark: %+v", history[0])
	}
}

// TestLifecycleShutdownDrain pins the teardown contract: the owner's
// subscriptions are released, leftovers are warned about (bounded), the
// release count is a diagnostic.
func TestLifecycleShutdownDrain(t *testing.T) {
	mgr := newDebugLogManager(t)
	ledger := NewEventLedger()
	lifecycle := NewLifecycle(ledger)

	ledger.Register("shell:a", "shell")
	ledger.Register("shell:b", "shell")
	stale := ledger.Register("legacy:stale", "legacy")
	// Age the stale subscription deterministically.
	ledger.mu.Lock()
	s := ledger.byID[stale]
	s.RegisteredAt = time.Now().Add(-time.Hour)
	ledger.byID[stale] = s
	ledger.mu.Unlock()

	leaks := lifecycle.ShutdownDrain("shell", time.Minute)
	if len(leaks) != 1 || leaks[0].Name != "legacy:stale" {
		t.Fatalf("only the aged foreign subscription must leak, got %+v", leaks)
	}

	lines := recentLines(t, mgr, 50)
	if !strings.Contains(lines, "INFO  [wails] shutdown drain: 2 event subscriptions released (owner shell)") {
		t.Fatalf("the drain must be a diagnostic in the central log; got %q", lines)
	}
	if !strings.Contains(lines, "WARN  [wails] event subscription leak: \"legacy:stale\"") {
		t.Fatalf("the leak must be reported; got %q", lines)
	}
	if len(ledger.Active()) != 1 {
		t.Fatalf("the leaked subscription stays registered until its owner acts: %+v", ledger.Active())
	}
}

// TestBridgeWarnsOnceThenRecovers pins the dedup contract: exactly one
// warning per failure streak, reset by a success.
func TestBridgeWarnsOnceThenRecovers(t *testing.T) {
	mgr := newDebugLogManager(t)
	bridge := NewBridge()

	bridge.RecordFail("window/open", errors.New("fail 1"))
	bridge.RecordFail("window/open", errors.New("fail 2"))
	if snap := bridge.Snapshot(); !snap.Healthy || snap.ConsecutiveFailures != 2 {
		t.Fatalf("two failures must stay within the noise band, got %+v", snap)
	}

	bridge.RecordFail("window/open", errors.New("fail 3"))
	if snap := bridge.Snapshot(); snap.Healthy || snap.ConsecutiveFailures != 3 {
		t.Fatalf("three consecutive failures must be unhealthy, got %+v", snap)
	}

	lines := recentLines(t, mgr, 50)
	if strings.Count(lines, "consecutive failures") != 1 {
		t.Fatalf("exactly one warning per streak expected; got %q", lines)
	}

	bridge.RecordFail("window/open", errors.New("fail 4"))
	lines = recentLines(t, mgr, 50)
	if strings.Count(lines, "consecutive failures") != 1 {
		t.Fatalf("the dedup must hold within the streak; got %q", lines)
	}

	bridge.RecordOK()
	if snap := bridge.Snapshot(); !snap.Healthy || snap.ConsecutiveFailures != 0 {
		t.Fatalf("success must reset the streak, got %+v", snap)
	}

	bridge.RecordFail("window/open", errors.New("fail 5"))
	bridge.RecordFail("window/open", errors.New("fail 6"))
	bridge.RecordFail("window/open", errors.New("fail 7"))
	lines = recentLines(t, mgr, 50)
	if strings.Count(lines, "consecutive failures") != 2 {
		t.Fatalf("a recovered streak must warn again exactly once; got %q", lines)
	}
}

// TestProcessDefaultsStable pins the lazy process-wide instances: stable
// identity, never nil, independent of call order.
func TestProcessDefaultsStable(t *testing.T) {
	if DefaultLedger() == nil || DefaultBinding() == nil || DefaultLifecycle() == nil || DefaultBridge() == nil {
		t.Fatal("the process defaults must never be nil")
	}
	if DefaultLedger() != DefaultLedger() || DefaultLifecycle() != DefaultLifecycle() || DefaultBridge() != DefaultBridge() {
		t.Fatal("the process defaults must be stable singletons")
	}
}
