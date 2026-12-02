package wailsdebug

import (
	"sync"
	"time"

	godebug "github.com/SHEYTANx13/SHEYTAN-LA/Go-Debugger"
)

const (
	// lifecycleHistoryCap bounds the stage history.
	lifecycleHistoryCap = 64

	// defaultSlowStage is the stage-duration threshold above which a
	// lifecycle transition is reported as a degradation.
	defaultSlowStage = 5 * time.Second

	// stageErrMaxRunes bounds one forwarded stage error text.
	stageErrMaxRunes = 500

	// maxLeakReports bounds how many leaked subscriptions one shutdown
	// drain reports — the leak LIST stays bounded, the full state remains
	// available via Ledger.Leaks.
	maxLeakReports = 16
)

// Stage names the lifecycle transitions the Wails integration tracks.
type Stage string

const (
	StageStartup     Stage = "startup"
	StageWindowOpen  Stage = "window-open"
	StageWindowClose Stage = "window-close"
	StageShutdown    Stage = "shutdown"
)

// StageRecord is one observed lifecycle transition.
type StageRecord struct {
	Stage     Stage         `json:"stage"`
	OK        bool          `json:"ok"`
	Err       string        `json:"err,omitempty"`
	SincePrev time.Duration `json:"sincePrev"`
	At        time.Time     `json:"at"`
}

// Lifecycle records the Wails integration's stage transitions: durations
// between stages, failures per stage, and slow-stage degradations —
// all forwarded to the central runtime log with the [wails] category.
// The history is bounded; the slow threshold is fixed at construction so
// reads need no lock.
type Lifecycle struct {
	mu      sync.Mutex
	history []StageRecord
	last    time.Time
	slow    time.Duration
	ledger  *EventLedger
}

// NewLifecycle binds the recorder to the shared event ledger.
func NewLifecycle(ledger *EventLedger) *Lifecycle {
	return &Lifecycle{slow: defaultSlowStage, ledger: ledger, last: time.Now()}
}

// NewLifecycleWithBudget is the constructor with an explicit slow-stage
// budget (tests, embedded hosts).
func NewLifecycleWithBudget(ledger *EventLedger, slow time.Duration) *Lifecycle {
	if slow <= 0 {
		slow = defaultSlowStage
	}
	return &Lifecycle{slow: slow, ledger: ledger, last: time.Now()}
}

// Mark records one transition. A failing stage is classified and
// forwarded (recoverable vs warning); a succeeding stage that outlived
// the slow budget is reported as a degradation. The stage record is kept
// either way — evidence first, forwarding second.
func (lc *Lifecycle) Mark(stage Stage, err error) {
	lc.mu.Lock()
	now := time.Now()
	since := now.Sub(lc.last)
	lc.last = now

	rec := StageRecord{Stage: stage, OK: err == nil, SincePrev: since, At: now}
	if err != nil {
		rec.Err = clipRunes(err.Error(), stageErrMaxRunes)
	}

	if len(lc.history) >= lifecycleHistoryCap {
		lc.history = lc.history[1:]
	}
	lc.history = append(lc.history, rec)
	lc.mu.Unlock()

	if err != nil {
		if godebug.ClassifyError(err) == godebug.SeverityRecoverable {
			godebug.ReportRecoverable("wails", "lifecycle stage %s: %v", stage, err)
		} else {
			godebug.ReportWarning("wails", "lifecycle stage %s: %v", stage, err)
		}
		return
	}

	if since > lc.slow {
		godebug.ReportWarning("wails", "lifecycle stage %s took %s (budget %s)", stage, since, lc.slow)
	}
}

// ShutdownDrain releases one owner's event subscriptions at teardown,
// reports the release count, and warns (bounded) about every
// subscription that outlived leakAfter — the observable close of the
// event-management contract.
func (lc *Lifecycle) ShutdownDrain(owner string, leakAfter time.Duration) []Subscription {
	removed := lc.ledger.Drain(owner)
	godebug.ReportDiagnostic("wails", "shutdown drain: %d event subscriptions released (owner %s)", removed, owner)

	leaks := lc.ledger.Leaks(leakAfter)
	for i, s := range leaks {
		if i >= maxLeakReports {
			godebug.ReportWarning("wails", "event subscription leaks: %d more beyond the report bound", len(leaks)-maxLeakReports)
			break
		}
		godebug.ReportWarning("wails", "event subscription leak: %q (owner %s) still registered at shutdown", s.Name, s.Owner)
	}
	return leaks
}

// History returns the last n stage records in chronological order.
func (lc *Lifecycle) History(n int) []StageRecord {
	lc.mu.Lock()
	defer lc.mu.Unlock()

	if n <= 0 || n > len(lc.history) {
		n = len(lc.history)
	}
	out := make([]StageRecord, n)
	copy(out, lc.history[len(lc.history)-n:])
	return out
}
