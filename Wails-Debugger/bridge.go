package wailsdebug

import (
	"sync"
	"time"

	godebug "github.com/SHEYTANx13/SHEYTAN-LA/Go-Debugger"
)

const (
	// bridgeFailWarnThreshold is the consecutive-failure count at which
	// the bridge reports a degradation — one failure is noise, three in a
	// row is a state.
	bridgeFailWarnThreshold = 3

	// bridgeErrMaxRunes bounds one forwarded failure text.
	bridgeErrMaxRunes = 300
)

// BridgeSnapshot is the observable bridge-health state.
type BridgeSnapshot struct {
	LastOK              time.Time `json:"lastOk,omitempty"`
	LastFail            time.Time `json:"lastFail,omitempty"`
	ConsecutiveFailures int       `json:"consecutiveFailures"`
	Healthy             bool      `json:"healthy"`
}

// Bridge tracks Go<->frontend transport health. Failures are counted
// consecutively; the threshold crossing reports ONE degradation to the
// central log, deduplicated until the next success — a failing bridge
// cannot flood the log it is reporting through (the same rule the
// client-exception sink applies to its own throttle refusals).
type Bridge struct {
	mu       sync.Mutex
	lastOK   time.Time
	lastFail time.Time
	consec   int
	warned   bool
}

// NewBridge returns a health tracker with the standard threshold.
func NewBridge() *Bridge {
	return &Bridge{}
}

// RecordOK marks one successful bridge exchange; the failure streak and
// its dedup state reset.
func (b *Bridge) RecordOK() {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.lastOK = time.Now()
	b.consec = 0
	b.warned = false
}

// RecordFail marks one failed exchange. At the threshold, exactly ONE
// warning is forwarded per failure streak.
func (b *Bridge) RecordFail(op string, err error) {
	b.mu.Lock()

	b.lastFail = time.Now()
	b.consec++
	shouldWarn := b.consec >= bridgeFailWarnThreshold && !b.warned
	if shouldWarn {
		b.warned = true
	}
	consec := b.consec
	b.mu.Unlock()

	if shouldWarn {
		text := "unknown failure"
		if err != nil {
			text = clipRunes(err.Error(), bridgeErrMaxRunes)
		}
		godebug.ReportWarning("wails", "bridge %s: %d consecutive failures (deduplicated until recovery): %s", op, consec, text)
	}
}

// ConsecutiveFailures reports the current failure-streak length.
func (b *Bridge) ConsecutiveFailures() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.consec
}

// Snapshot returns the observable health state. Healthy means no active
// failure streak at the reporting threshold.
func (b *Bridge) Snapshot() BridgeSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()

	return BridgeSnapshot{
		LastOK:              b.lastOK,
		LastFail:            b.lastFail,
		ConsecutiveFailures: b.consec,
		Healthy:             b.consec < bridgeFailWarnThreshold,
	}
}
