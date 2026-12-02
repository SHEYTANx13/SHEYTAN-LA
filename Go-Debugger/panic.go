package godebug

import (
	"errors"
	"fmt"
	"runtime/debug"
	"time"
)

// stackMaxBytes bounds one captured stack. A panic stack in a complex
// process can reach hundreds of frames; the head carries the panic site
// and the first owners, the tail is repetition — the cap keeps every
// forwarded record bounded without losing the actionable part.
const stackMaxBytes = 16 << 10

// stackTruncatedMarker ends a stack that hit the byte cap, so a
// truncated trace is never mistaken for a complete one.
const stackTruncatedMarker = "\n...(stack truncated)\n"

// PanicRecord is one recovered panic, captured with bounded metadata.
// The value is reported as-is (the central logger redacts identity
// tokens at render time); the stack is hard-capped by BoundedStack.
type PanicRecord struct {
	Subsystem string    `json:"subsystem"`
	Op        string    `json:"op"`
	Value     any       `json:"value"`
	Stack     string    `json:"-"`
	Time      time.Time `json:"time"`
}

// Err wraps the record as an error for callers that treat a contained
// panic as a failure result. nil record -> nil error.
func (p *PanicRecord) Err() error {
	if p == nil {
		return nil
	}
	return fmt.Errorf("panic in %s/%s: %v", p.Subsystem, p.Op, p.Value)
}

// BoundedStack captures the current goroutine's stack, hard-capped at
// stackMaxBytes. The head is kept — the panic site sits at the top of a
// trace — and a cut is marked explicitly.
func BoundedStack() string {
	s := debug.Stack()
	if len(s) > stackMaxBytes {
		s = append(s[:stackMaxBytes:len(s)], stackTruncatedMarker...)
	}
	return string(s)
}

// Capture builds the record for one recovered panic value. Call it as
// `Capture(subsystem, op, recover())` DIRECTLY inside the deferred
// function of the guarded code: recover() must be invoked by the deferred
// function itself (the Go runtime rule — a helper that calls recover()
// one frame deeper always gets nil and the panic keeps propagating), so
// Capture takes the recovered value as its parameter. Returns nil when
// v is nil (the deferred call of a clean run).
func Capture(subsystem, op string, v any) *PanicRecord {
	if v == nil {
		return nil
	}
	return &PanicRecord{
		Subsystem: subsystem,
		Op:        op,
		Value:     v,
		Stack:     BoundedStack(),
		Time:      time.Now(),
	}
}

// ErrControlledAbort marks a panic raised DELIBERATELY to unwind through
// frames the code does not own. Controlled aborts classify as
// recoverable (ClassifyPanic); an unexpected panic classifies as
// critical.
var ErrControlledAbort = errors.New("controlled abort")

// Guard runs fn with panic containment: a recovered panic becomes a
// typed error AND is forwarded to the central logger (ReportPanic). The
// function result is fn's error, or the panic-as-error if fn panicked.
func Guard(subsystem, op string, fn func() error) (err error) {
	defer func() {
		if rec := Capture(subsystem, op, recover()); rec != nil {
			err = rec.Err()
			ReportPanic(rec)
		}
	}()

	return fn()
}

// GoSafe runs fn in a NAMED goroutine (registered in the census under
// op). A panic inside fn is contained — classified and forwarded to the
// central logger — so a subsystem's background work cannot kill the
// process. The goroutine deregisters itself from the census on return.
func GoSafe(subsystem, op string, fn func()) {
	handle := censusStart(op)

	go func() {
		if handle >= 0 {
			defer censusEnd(handle)
		}

		defer func() {
			if rec := Capture(subsystem, op, recover()); rec != nil {
				ReportPanic(rec)
			}
		}()

		fn()
	}()
}
