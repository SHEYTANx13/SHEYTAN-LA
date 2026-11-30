package mesh

import (
	"context"
	"sync"
	"time"
)

// Test-only seams. These helpers expose the manager's internal ledger /
// coordinator state so the deterministic tests can drive single
// transitions (stale delivery, recovery expiry, create-only) without a
// transport layer. They live ONLY in test files — the production
// surface is Start/Submit/Resume/Cancel/Status/Stop/Close/Register.

func (m *Manager) ledgerGet(id string) (JobRecord, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ledger == nil {
		return JobRecord{}, false
	}
	return m.ledger.Get(id)
}

func (m *Manager) ledgerCreateOnly(env Envelope) (JobRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ledger == nil {
		return JobRecord{}, ErrManagerNotStarted
	}
	rec, err := m.ledger.Create(env, m.cfg)
	if err != nil {
		return JobRecord{}, err
	}
	return *rec, nil
}

func (m *Manager) ledgerSnapshotLen() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ledger == nil {
		return 0
	}
	return len(m.ledger.Snapshot())
}

func (m *Manager) ledgerGrantLease(id, worker string) (JobRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ledger.GrantLease(id, worker, m.cfg.LeaseTTL, m.cfg.RetryCap)
}

// ledgerDeliverStale delivers a result under epoch+1000 — always stale.
func (m *Manager) ledgerDeliverStale(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.ledger.Get(id)
	if !ok {
		return ErrManagerNotStarted
	}
	return m.ledger.DeliverResult(id, rec.Epoch+1000, []byte("stale-result"), m.cfg)
}

// ledgerDeliver delivers result under the given epoch (stale or current).
func (m *Manager) ledgerDeliver(id string, epoch int, result []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ledger == nil {
		return ErrManagerNotStarted
	}
	return m.ledger.DeliverResult(id, epoch, result, m.cfg)
}

// ledgerExpireLeaseForRecovery rewinds the live lease into the past so
// a restart's recover() sees an expired lease (the deterministic
// stand-in for a TTL that lapses while the process is down).
func (m *Manager) ledgerExpireLeaseForRecovery(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := m.ledger.mutate(id, func(j *JobRecord, _ time.Time) error {
		if len(j.Attempts) == 0 {
			return ErrLeaseExpired
		}
		last := &j.Attempts[len(j.Attempts)-1]
		last.ExpiresAt = time.Now().Add(-time.Minute)
		return nil
	})
	return err
}

// fakeClock is the deterministic wall clock for the lease-expiry tests
// (run 46295590658 repair). The original TestLeaseExpiryRequeue used a
// real 60ms lease and a real sleep, which pinned the SECOND attempt to
// the same 60ms wall-clock window: on a loaded hosted runner (the
// android lane host) a scheduling stall between the second GrantLease
// and DeliverResult legitimately expired that lease too, and the job
// failed closed at the retry cap — a load artifact, not a contract
// violation. The fake clock keeps every ledger/coordinator decision
// driven by `now()` while the TEST alone advances it, so the pinned
// contract (expired lease → rejected result → requeue → commit on the
// next epoch) is exercised with zero dependence on host speed.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(start time.Time) *fakeClock { return &fakeClock{now: start} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the clock forward by d in ONE step — the test's
// stand-in for lease TTLs lapsing while the (in-process, synchronous)
// dispatch is parked inside the handler.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// managerSetClock swaps the live ledger and coordinator wall clocks for
// the test's fake. It is a test-only seam over the unexported `now`
// fields — the production surface is unchanged and the production
// default (time.Now) is restored nowhere: the manager under test is
// discarded when the test ends.
func (m *Manager) managerSetClock(fc *fakeClock) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ledger != nil {
		m.ledger.mu.Lock()
		m.ledger.now = fc.Now
		m.ledger.mu.Unlock()
	}
	// The coordinator is lock-free by design: phase-1 dispatch runs one
	// job synchronously in the caller's goroutine, so the `now` swap
	// needs no synchronization on that side.
	if m.coord != nil {
		m.coord.now = fc.Now
	}
}

var _ = context.Background // keep the import if future seams need it
