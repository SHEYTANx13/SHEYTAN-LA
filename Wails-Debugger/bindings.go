package wailsdebug

import (
	"context"
	"sync"
	"time"

	godebug "github.com/SHEYTANx13/SHEYTAN-LA/Go-Debugger"
)

// bindingHistoryCap and bindingErrMaxRunes bound the call history and
// one forwarded error text.
const (
	bindingHistoryCap  = 128
	bindingErrMaxRunes = 500
)

// clipRunes truncates s to max runes on rune boundaries.
func clipRunes(s string, max int) string {
	if runes := []rune(s); len(runes) > max {
		return string(runes[:max])
	}
	return s
}

// CallRecord is one guarded bridge/binding call outcome.
type CallRecord struct {
	Name     string        `json:"name"`
	OK       bool          `json:"ok"`
	Err      string        `json:"err,omitempty"`
	Duration time.Duration `json:"duration"`
	At       time.Time     `json:"at"`
}

// Binding is the guarded-call envelope for the Go-frontend bridge: a
// pre-cancelled context fails fast, a panicking callee is contained by
// the Go-Debugger Guard, every outcome is timed and recorded in a
// bounded history, and failures are classified and forwarded to the
// central runtime log (recoverable vs warning — never a silent failure,
// never an unclassified one).
type Binding struct {
	mu      sync.Mutex
	history []CallRecord
}

// NewBinding returns an envelope with the standard history bound.
func NewBinding() *Binding {
	return &Binding{}
}

// Call runs one bridge operation under the full guard set. The returned
// error is fn's error, the context error, or the contained panic as a
// typed error — the caller's failure path stays in charge.
func (b *Binding) Call(ctx context.Context, name string, fn func(ctx context.Context) error) error {
	start := time.Now()

	err := ctx.Err()
	if err == nil {
		err = godebug.Guard("wails", "binding/"+name, func() error {
			return fn(ctx)
		})
	}

	rec := CallRecord{
		Name:     name,
		OK:       err == nil,
		Duration: time.Since(start),
		At:       time.Now(),
	}
	if err != nil {
		rec.Err = clipRunes(err.Error(), bindingErrMaxRunes)
	}
	b.record(rec)

	if err != nil {
		if godebug.ClassifyError(err) == godebug.SeverityRecoverable {
			godebug.ReportRecoverable("wails", "binding %s: %v", name, err)
		} else {
			godebug.ReportWarning("wails", "binding %s: %v", name, err)
		}
	}

	return err
}

// record appends one outcome, bounded at bindingHistoryCap (oldest
// evicted).
func (b *Binding) record(rec CallRecord) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.history) >= bindingHistoryCap {
		b.history = b.history[1:]
	}
	b.history = append(b.history, rec)
}

// Recent returns the last n outcomes in chronological order.
func (b *Binding) Recent(n int) []CallRecord {
	b.mu.Lock()
	defer b.mu.Unlock()

	if n <= 0 || n > len(b.history) {
		n = len(b.history)
	}
	out := make([]CallRecord, n)
	copy(out, b.history[len(b.history)-n:])
	return out
}
