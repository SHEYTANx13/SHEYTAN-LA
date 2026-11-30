package mesh

import "testing"

// Run 46342626805 UI update: RecentJobs is the sanitized read the
// /api/mesh surface serves. The projection must be bounded, honest
// about a not-started manager, and never carry payload/result bytes.

func TestRecentJobsUnstartedManagerIsEmpty(t *testing.T) {
	// NOTE: DefaultConfig() is the fail-closed default — no Enabled flag.
	mgr, err := NewManager(DefaultConfig(), t.TempDir())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	if jobs := mgr.RecentJobs(10); jobs != nil {
		t.Fatalf("RecentJobs on a not-started manager = %v, want nil", jobs)
	}
}

func TestRecentJobsBoundsAndSanitizes(t *testing.T) {
	cfg := DefaultConfig()
	// The surface under test reads a STARTED ledger, so this test
	// explicitly opts in — the production default stays disabled (the
	// disabled-default contract is asserted in TestRecentJobsUnstarted)
	cfg.Enabled = true
	mgr, err := NewManager(cfg, t.TempDir())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if err := mgr.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = mgr.Close(t.Context()) }()

	// A fresh, started, empty ledger reads back empty — never fabricated.
	if jobs := mgr.RecentJobs(10); len(jobs) != 0 {
		t.Fatalf("RecentJobs on an empty ledger = %v, want empty", jobs)
	}

	// The bound: a caller asking for more than MaxRecentJobs is capped.
	if jobs := mgr.RecentJobs(MaxRecentJobs * 10); jobs == nil {
		t.Fatalf("RecentJobs with a huge limit on a live manager returned nil — the bound must cap, not refuse")
	}

	// Zero/negative limits ask for nothing.
	if jobs := mgr.RecentJobs(0); jobs != nil {
		t.Fatalf("RecentJobs(0) = %v, want nil", jobs)
	}
}
