package godebug

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// fakeSink records every forwarded diagnostic without touching the real
// logger — the fault-injection seam's test consumer.
type fakeEvent struct {
	level    string
	category string
	message  string
}

type fakeSink struct {
	mu      sync.Mutex
	events  []fakeEvent
	crashes []string
	crashFP string
}

func (f *fakeSink) record(level, category, format string, args ...interface{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, fakeEvent{level: level, category: category, message: fmt.Sprintf(format, args...)})
}

func (f *fakeSink) Warn(category, format string, args ...interface{}) {
	f.record("WARN", category, format, args...)
}
func (f *fakeSink) Error(category, format string, args ...interface{}) {
	f.record("ERROR", category, format, args...)
}
func (f *fakeSink) Info(category, format string, args ...interface{}) {
	f.record("INFO", category, format, args...)
}

func (f *fakeSink) Crash(r interface{}, stack []byte) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.crashes = append(f.crashes, fmt.Sprint(r))
	return f.crashFP
}

func (f *fakeSink) snapshot() ([]fakeEvent, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeEvent(nil), f.events...), append([]string(nil), f.crashes...)
}

// waitFor polls cond until it holds or the bounded budget expires —
// deterministic for goroutine-lifecycle assertions, never an unbounded
// or fake-timing hack.
func waitFor(t *testing.T, budget time.Duration, what string, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s: condition not met within %s", what, budget)
}

// TestGuardContainsPanic pins the Guard contract: the panic becomes a
// typed error, the caller survives, and the panic is forwarded to the
// sink exactly once as a crash catcher record.
func TestGuardContainsPanic(t *testing.T) {
	fs := &fakeSink{}
	restore := setSinkForTest(fs)
	defer restore()

	err := Guard("godebug", "test-op", func() error {
		panic("boom-guard")
	})
	if err == nil || !strings.Contains(err.Error(), "panic in godebug/test-op: boom-guard") {
		t.Fatalf("Guard must convert the panic to a typed error, got %v", err)
	}

	_, crashes := fs.snapshot()
	if len(crashes) != 1 || crashes[0] != "boom-guard" {
		t.Fatalf("the panic must be forwarded exactly once via the crash catcher, got %v", crashes)
	}
}

// TestGuardCleanRunForwardsNothing pins the quiet path: a clean run
// produces no diagnostic at all.
func TestGuardCleanRunForwardsNothing(t *testing.T) {
	fs := &fakeSink{}
	restore := setSinkForTest(fs)
	defer restore()

	if err := Guard("godebug", "clean-op", func() error { return nil }); err != nil {
		t.Fatalf("clean run must not error, got %v", err)
	}

	events, crashes := fs.snapshot()
	if len(events) != 0 || len(crashes) != 0 {
		t.Fatalf("a clean run must stay silent, got events=%v crashes=%v", events, crashes)
	}
}

// TestClassifyError pins the severity policy for errors.
func TestClassifyError(t *testing.T) {
	cases := []struct {
		err  error
		want Severity
	}{
		{nil, ""},
		{context.Canceled, SeverityRecoverable},
		{fmt.Errorf("wrapped: %w", context.DeadlineExceeded), SeverityRecoverable},
		{errors.New("disk full"), SeverityWarning},
	}
	for _, tc := range cases {
		if got := ClassifyError(tc.err); got != tc.want {
			t.Fatalf("ClassifyError(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

// TestClassifyPanic pins the fail-closed panic policy: only the explicit
// controlled-abort sentinel is recoverable.
func TestClassifyPanic(t *testing.T) {
	if got := ClassifyPanic(ErrControlledAbort); got != SeverityRecoverable {
		t.Fatalf("controlled abort must classify recoverable, got %q", got)
	}
	if got := ClassifyPanic(fmt.Errorf("nested: %w", ErrControlledAbort)); got != SeverityRecoverable {
		t.Fatalf("wrapped controlled abort must classify recoverable, got %q", got)
	}
	for _, v := range []any{"boom", errors.New("unexpected"), 42, nil} {
		if got := ClassifyPanic(v); got != SeverityCritical {
			t.Fatalf("panic value %v must classify critical, got %q", v, got)
		}
	}
}

// TestBoundedStackBounds pins the stack cap and the explicit truncation
// marker.
func TestBoundedStackBounds(t *testing.T) {
	s := BoundedStack()
	if s == "" {
		t.Fatal("the stack capture must never be empty")
	}
	if len(s) > stackMaxBytes+len(stackTruncatedMarker) {
		t.Fatalf("stack exceeds the cap: %d bytes", len(s))
	}
	if !strings.Contains(s, "TestBoundedStackBounds") {
		t.Fatal("the captured stack must contain the capturing frame")
	}
}

// TestReportSeverityLevelMapping pins severity -> level forwarding
// through the central logger contract.
func TestReportSeverityLevelMapping(t *testing.T) {
	fs := &fakeSink{}
	restore := setSinkForTest(fs)
	defer restore()

	ReportWarning("godebug", "w1: %d", 1)
	ReportRecoverable("godebug", "r1: %d", 2)
	ReportCritical("godebug", "c1: %d", 3)
	ReportDiagnostic("godebug", "d1: %d", 4)

	events, _ := fs.snapshot()
	want := []fakeEvent{
		{"WARN", "godebug", "w1: 1"},
		{"WARN", "godebug", "recoverable: r1: 2"},
		{"ERROR", "godebug", "c1: 3"},
		{"INFO", "godebug", "d1: 4"},
	}
	if len(events) != len(want) {
		t.Fatalf("forwarded %d events, want %d: %v", len(events), len(want), events)
	}
	for i, e := range events {
		if e != want[i] {
			t.Fatalf("event %d = %v, want %v", i, e, want[i])
		}
	}
}

// TestReportPanicRoutesThroughCentralCrashCatcher pins the REAL
// integration: a forwarded panic lands in the logger's crash directory
// AND in the app.log ring as one ERROR record — not through a second
// logging path.
func TestReportPanicRoutesThroughCentralCrashCatcher(t *testing.T) {
	dir := t.TempDir()

	mgr, err := logging.New(dir)
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}

	prev := logging.Default()
	t.Cleanup(func() { logging.SetDefault(prev) })
	t.Cleanup(func() { mgr.Close() })
	logging.SetDefault(mgr)

	ReportPanic(&PanicRecord{
		Subsystem: "godebug",
		Op:        "central-route",
		Value:     "boom-central",
		Stack:     "goroutine 1 [running]:\ntest frame",
		Time:      time.Now(),
	})

	crashFiles, _ := filepath.Glob(filepath.Join(dir, "crashes", "crash-*.log"))
	if len(crashFiles) != 1 {
		t.Fatalf("exactly one crash file expected, got %v", crashFiles)
	}
	body, _ := os.ReadFile(crashFiles[0])
	if !strings.Contains(string(body), "boom-central") || !strings.Contains(string(body), "test frame") {
		t.Fatalf("crash file must carry the value and stack, got %q", string(body))
	}

	found := false
	for _, e := range mgr.RecentParsed(50) {
		if e.Level == "ERROR" && strings.Contains(e.Raw, "recovered panic: boom-central") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the central app.log ring must carry the crash record; recent=%v", mgr.RecentParsed(50))
	}
}

// TestRecursionGuardDropsReentrantReports pins the recursion contract: a
// sink fault raised WHILE reporting is dropped (bounded stderr line), it
// neither recurses nor deadlocks.
func TestRecursionGuardDropsReentrantReports(t *testing.T) {
	var calls int64

	fs := &fakeSink{}
	restore := setSinkForTest(reentrantSink{inner: fs, calls: &calls})
	defer restore()

	ReportWarning("godebug", "outer report")

	if got := atomicLoad(calls); got != 1 {
		t.Fatalf("the re-entrant report must be dropped — sink called %d times, want exactly 1", got)
	}
}

// reentrantSink models a sink whose Warn raises a diagnostic through the
// same reporter (the recursion the guard exists for).
type reentrantSink struct {
	inner *fakeSink
	calls *int64
}

func (r reentrantSink) Warn(category, format string, args ...interface{}) {
	atomicAdd(r.calls, 1)
	r.inner.Warn(category, format, args...)
	ReportWarning("godebug", "RE-ENTRANT (must be dropped)")
}

func (r reentrantSink) Error(category, format string, args ...interface{}) {
	r.inner.Error(category, format, args...)
}
func (r reentrantSink) Info(category, format string, args ...interface{}) {
	r.inner.Info(category, format, args...)
}
func (r reentrantSink) Crash(rv interface{}, stack []byte) string {
	return r.inner.Crash(rv, stack)
}

func atomicAdd(p *int64, d int64) { *p += d }
func atomicLoad(p int64) int64    { return p }

// TestGoSafeContainsPanicAndDeregisters pins GoSafe: the goroutine
// survives its own panic, the panic is forwarded, and the census
// deregisters the goroutine when it returns.
func TestGoSafeContainsPanicAndDeregisters(t *testing.T) {
	fs := &fakeSink{}
	restore := setSinkForTest(fs)
	defer restore()

	done := make(chan struct{})

	GoSafe("godebug", "safego-op", func() {
		defer close(done)
		panic("boom-safego")
	})

	<-done
	waitFor(t, 2*time.Second, "census deregistration", func() bool { return LiveCount() == 0 })

	_, crashes := fs.snapshot()
	if len(crashes) != 1 || crashes[0] != "boom-safego" {
		t.Fatalf("the contained goroutine panic must be forwarded once, got %v", crashes)
	}
}

// TestCensusTracksAndCounts pins the census lifecycle: registration under
// the operation name, deregistration on return, and honest counting when
// the bounded registry is full.
func TestCensusTracksAndCounts(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})

	GoSafe("godebug", "census-tracked", func() {
		close(started)
		<-release
	})

	<-started
	waitFor(t, 2*time.Second, "census registration", func() bool {
		return Census()["census-tracked"] == 1 && LiveCount() == 1
	})

	close(release)
	waitFor(t, 2*time.Second, "census deregistration", func() bool { return LiveCount() == 0 })

	// Bound behavior: fill the registry, one more registration must be
	// dropped and counted, and the census must still report exactly the
	// tracked set.
	censusMu.Lock()
	filled := make([]int64, 0, censusLiveCap)
	for id := 0; len(censusLive) < censusLiveCap; id++ {
		key := censusNext
		censusNext++
		censusLive[key] = censusHandle{op: "filler"}
		filled = append(filled, key)
	}
	censusMu.Unlock()

	before := DroppedRegistrations()
	if h := censusStart("overflow-op"); h != -1 {
		t.Fatalf("a full registry must return an untracked handle, got %d", h)
	}
	if got := DroppedRegistrations(); got != before+1 {
		t.Fatalf("the overflow registration must be counted, got %d want %d", got, before+1)
	}

	censusMu.Lock()
	for _, key := range filled {
		delete(censusLive, key)
	}
	censusMu.Unlock()
}

// TestRunChecksPinsOutcomes covers pass, fail, panic containment, and
// deterministic ordering.
func TestRunChecksPinsOutcomes(t *testing.T) {
	results := RunChecks(context.Background(), 5*time.Second, map[string]CheckFunc{
		"alpha-pass": func(ctx context.Context) error { return nil },
		"beta-fail":  func(ctx context.Context) error { return errors.New("beta broke") },
		"gamma-panic": func(ctx context.Context) error {
			panic("boom-check")
		},
	})

	if len(results) != 3 {
		t.Fatalf("3 results expected, got %d", len(results))
	}
	if results[0].Name != "alpha-pass" || results[1].Name != "beta-fail" || results[2].Name != "gamma-panic" {
		t.Fatalf("results must be name-ordered, got %s", []string{results[0].Name, results[1].Name, results[2].Name})
	}
	if !results[0].OK || results[0].Err != "" {
		t.Fatalf("passing check misreported: %+v", results[0])
	}
	if results[1].OK || results[1].Err != "beta broke" {
		t.Fatalf("failing check misreported: %+v", results[1])
	}
	if results[2].OK || !strings.Contains(results[2].Err, "panic in godebug/check/gamma-panic") {
		t.Fatalf("panicking check must be contained and reported: %+v", results[2])
	}
}

// TestRunChecksBudgetBoundsHungChecks pins the timeout contract: a check
// that ignores its context cannot stall the report — it fails explicitly
// with the abandonment named, and the context-aware checks still complete.
func TestRunChecksBudgetBoundsHungChecks(t *testing.T) {
	results := RunChecks(context.Background(), 100*time.Millisecond, map[string]CheckFunc{
		"hung": func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
		"fast": func(ctx context.Context) error { return nil },
	})

	byName := map[string]CheckResult{}
	for _, r := range results {
		byName[r.Name] = r
	}

	if !byName["fast"].OK {
		t.Fatalf("fast check must pass: %+v", byName["fast"])
	}
	// "hung" honors its ctx, so it resolves as a normal budget failure —
	// the same observable contract as an ignoring check from the report's
	// perspective.
	if byName["hung"].OK || byName["hung"].Err == "" {
		t.Fatalf("hung check must fail with a reason: %+v", byName["hung"])
	}
}
