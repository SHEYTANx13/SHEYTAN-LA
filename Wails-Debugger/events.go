package wailsdebug

import (
	"sort"
	"sync"
	"time"
)

// eventLedgerCap bounds the ledger. Beyond the cap the OLDEST
// subscription is evicted and counted — the ledger can never grow
// without limit, and the eviction is observable, never silent.
const eventLedgerCap = 512

// Subscription is one tracked Wails event subscription.
type Subscription struct {
	Handle       int64     `json:"handle"`
	Name         string    `json:"name"`
	Owner        string    `json:"owner"`
	RegisteredAt time.Time `json:"registeredAt"`
}

// EventLedger is the bounded registry every Wails event subscription is
// tracked through. A required listener has a documented owner and a
// matching unregister; Leaks finds the subscriptions that stayed
// registered beyond an age bound, and Drain releases one owner's set at
// lifecycle teardown — the observable counterpart of "correctly managed
// event subscriptions" in the Go-Wails contract.
type EventLedger struct {
	mu      sync.Mutex
	seq     int64
	byID    map[int64]Subscription
	cap     int
	evicted int64
	now     func() time.Time
}

// NewEventLedger returns a ledger at the standard bound.
func NewEventLedger() *EventLedger {
	return &EventLedger{
		byID: make(map[int64]Subscription),
		cap:  eventLedgerCap,
		now:  time.Now,
	}
}

// Register tracks one subscription and returns its handle. The owner
// tag is required — an unattributable listener is exactly what the
// ledger exists to prevent.
func (l *EventLedger) Register(name, owner string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.seq++
	handle := l.seq

	if len(l.byID) >= l.cap {
		var oldestID int64
		var oldestAt time.Time
		first := true
		for id, s := range l.byID {
			if first || s.RegisteredAt.Before(oldestAt) {
				oldestID, oldestAt, first = id, s.RegisteredAt, false
			}
		}
		delete(l.byID, oldestID)
		l.evicted++
	}

	l.byID[handle] = Subscription{
		Handle:       handle,
		Name:         name,
		Owner:        owner,
		RegisteredAt: l.now(),
	}
	return handle
}

// Unregister releases one subscription; false when the handle is
// unknown (double-unregister is observable, never a panic).
func (l *EventLedger) Unregister(handle int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, ok := l.byID[handle]; !ok {
		return false
	}
	delete(l.byID, handle)
	return true
}

// Active snapshots the live subscriptions ordered by handle.
func (l *EventLedger) Active() []Subscription {
	l.mu.Lock()
	defer l.mu.Unlock()

	out := make([]Subscription, 0, len(l.byID))
	for _, s := range l.byID {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Handle < out[j].Handle })
	return out
}

// Leaks reports the live subscriptions registered longer than
// olderThan. Age is measured with the ledger's clock (injectable for
// deterministic tests).
func (l *EventLedger) Leaks(olderThan time.Duration) []Subscription {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	var out []Subscription
	for _, s := range l.byID {
		if now.Sub(s.RegisteredAt) >= olderThan {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Handle < out[j].Handle })
	return out
}

// Drain unregisters every subscription owned by owner (lifecycle
// teardown) and returns the released count.
func (l *EventLedger) Drain(owner string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	removed := 0
	for id, s := range l.byID {
		if s.Owner == owner {
			delete(l.byID, id)
			removed++
		}
	}
	return removed
}

// EvictedCount reports how many subscriptions the bound evicted.
func (l *EventLedger) EvictedCount() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.evicted
}
