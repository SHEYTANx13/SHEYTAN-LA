package godebug

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

// checkErrMaxRunes bounds one check's forwarded error text.
const checkErrMaxRunes = 500

// CheckFunc runs one bounded self-check. It must honor ctx; a check
// that ignores its budget is reported as failed, not allowed to stall
// the report.
type CheckFunc func(ctx context.Context) error

// CheckResult is one self-check outcome.
type CheckResult struct {
	Name     string        `json:"name"`
	OK       bool          `json:"ok"`
	Err      string        `json:"err,omitempty"`
	Duration time.Duration `json:"duration"`
}

// RunChecks executes the named checks concurrently, each under its own
// timeout budget. A check that outlives the budget FAILS with an
// explicit timeout result and its goroutine is abandoned — Go cannot
// kill a goroutine, so the budget bounds the REPORT, not the leak (the
// abandonment is stated in the result, never hidden). Panics inside a
// check are contained by Guard like any other guarded call. Results are
// ordered by name for deterministic output.
func RunChecks(parent context.Context, budget time.Duration, checks map[string]CheckFunc) []CheckResult {
	names := make([]string, 0, len(checks))
	for name := range checks {
		names = append(names, name)
	}
	sort.Strings(names)

	type slot struct {
		ch     chan CheckResult
		filled bool
	}

	slots := make([]slot, len(names))
	results := make([]CheckResult, len(names))
	var wg sync.WaitGroup

	for i, name := range names {
		check := checks[name]
		slots[i].ch = make(chan CheckResult, 1)

		wg.Add(1)
		go func(name string, check CheckFunc, ch chan<- CheckResult) {
			defer wg.Done()

			ctx, cancel := context.WithTimeout(parent, budget)
			defer cancel()

			start := time.Now()
			err := Guard("godebug", "check/"+name, func() error { return check(ctx) })

			res := CheckResult{Name: name, OK: err == nil, Duration: time.Since(start)}
			if err != nil {
				res.Err = clipRunes(err.Error(), checkErrMaxRunes)
			}
			ch <- res
		}(name, check, slots[i].ch)
	}

	deadline := time.NewTimer(budget)
	defer deadline.Stop()

	for i := range slots {
		select {
		case res := <-slots[i].ch:
			slots[i].filled = true
			results[i] = res
		case <-deadline.C:
			// The total budget is spent: every check that has not reported
			// (including ones still inside their own budget) is marked
			// failed-with-timeout — the report never stalls on a hung check.
			for j := i; j < len(slots); j++ {
				results[j] = CheckResult{Name: names[j], Err: errAbandonedCheck.Error()}
			}
			return results
		}
	}

	return results
}

// errAbandonedCheck is kept as a named sentinel for callers that want to
// distinguish timeout failures from check failures programmatically.
var errAbandonedCheck = errors.New("check exceeded the self-check budget (goroutine abandoned)")
