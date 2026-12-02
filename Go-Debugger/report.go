package godebug

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// Sink is the forwarding surface every debugger diagnostic is emitted
// through. *logging.Manager — the application's central runtime logger —
// satisfies it, so all layers share ONE diagnostic stream. The seam is
// replaceable (fault-injection pattern of internal/logging itself) so
// tests can pin the forwarding contract without touching the real sink.
type Sink interface {
	Warn(category, format string, args ...interface{})
	Error(category, format string, args ...interface{})
	Info(category, format string, args ...interface{})
	Crash(r interface{}, stack []byte) string
}

var (
	sinkMu   sync.RWMutex
	sinkSeam Sink
)

// sink resolves the active sink: the injected seam when set (tests),
// otherwise logging.Default() resolved PER EMIT so the reporter follows
// the application's boot-time SetDefault without package-init ordering.
func sink() Sink {
	sinkMu.RLock()
	s := sinkSeam
	sinkMu.RUnlock()
	if s != nil {
		return s
	}
	return logging.Default()
}

// setSinkForTest replaces the seam; the caller restores the production
// assignment (nil) in a deferred call. Mirrors the fault-injection
// convention of internal/logging (production assignments live directly
// below the seam; tests always restore).
func setSinkForTest(s Sink) func() {
	sinkMu.Lock()
	prev := sinkSeam
	sinkSeam = s
	sinkMu.Unlock()
	return func() {
		sinkMu.Lock()
		sinkSeam = prev
		sinkMu.Unlock()
	}
}

// reporting guards against recursive reporting: a fault raised INSIDE
// the sink while it is handling a diagnostic must not re-enter the same
// sink — the first reporter wins, re-entrant reports fall to one bounded
// stderr line (the channel that survives a broken file logger, the same
// rule internal/logging applies to its own sink faults).
var reporting atomic.Bool

// maxSubsystemRunes and maxMessageRunes bound what one diagnostic may
// contribute to the central log; the logger's own render caps are a
// second line of defense, not a substitute for bounded inputs.
const (
	maxSubsystemRunes = 32
	maxMessageRunes   = 2000
)

// clipRunes truncates s to max runes on rune boundaries.
func clipRunes(s string, max int) string {
	if runes := []rune(s); len(runes) > max {
		return string(runes[:max])
	}
	return s
}

// emit is the ONE forwarding point: severity -> level mapping, bounded
// message, recursion guard. Category is the subsystem tag so central-log
// readers can attribute every line (e.g. `WARN [wails] ...`).
func emit(sev Severity, subsystem, format string, args ...any) {
	subsystem = clipRunes(subsystem, maxSubsystemRunes)
	message := clipRunes(fmt.Sprintf(format, args...), maxMessageRunes)

	if !reporting.CompareAndSwap(false, true) {
		fmt.Fprintf(os.Stderr, "sheytan-debug: recursive diagnostic dropped (%s/%s: %.120s)\n", subsystem, sev, message)
		return
	}
	defer reporting.Store(false)

	s := sink()
	switch sev {
	case SeverityCritical:
		s.Error(subsystem, "%s", message)
	case SeverityRecoverable:
		s.Warn(subsystem, "recoverable: %s", message)
	case SeverityDiagnostic:
		s.Info(subsystem, "%s", message)
	default: // SeverityWarning and anything unrecognized — fail visible, not silent.
		s.Warn(subsystem, "%s", message)
	}
}

// ReportDiagnostic forwards informational evidence (level INFO).
func ReportDiagnostic(subsystem, format string, args ...any) {
	emit(SeverityDiagnostic, subsystem, format, args...)
}

// ReportWarning forwards a degradation (level WARN).
func ReportWarning(subsystem, format string, args ...any) {
	emit(SeverityWarning, subsystem, format, args...)
}

// ReportRecoverable forwards a failure the error path handled
// (level WARN, explicit `recoverable:` prefix).
func ReportRecoverable(subsystem, format string, args ...any) {
	emit(SeverityRecoverable, subsystem, format, args...)
}

// ReportCritical forwards a severe failure the caller has classified
// deliberately (level ERROR).
func ReportCritical(subsystem, format string, args ...any) {
	emit(SeverityCritical, subsystem, format, args...)
}

// ReportPanic forwards one recovered panic: a crash file via the sink's
// Crash catcher (which also writes the app.log ERROR line — one record,
// not two) plus, when the crash file could not be written (no-op or
// bootstrap sink), an explicit ERROR line so the panic is never silent.
func ReportPanic(rec *PanicRecord) {
	if rec == nil {
		return
	}

	if !reporting.CompareAndSwap(false, true) {
		fmt.Fprintf(os.Stderr, "sheytan-debug: recursive panic report dropped (%s/%s: %v)\n", rec.Subsystem, rec.Op, rec.Value)
		return
	}
	defer reporting.Store(false)

	s := sink()
	path := s.Crash(rec.Value, []byte(rec.Stack))
	if path == "" {
		s.Error(rec.Subsystem, "panic recovered in %s: %v (no crash file: sink unavailable)", rec.Op, rec.Value)
	}
}
