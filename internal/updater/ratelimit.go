package updater

// ratelimit.go — the api.github.com rate-limit circuit breaker (the
// 2026-12-18 Bug-B class: the update surface polled api.github.com every
// ~1.5s for 3m40s — ~147 attempts — after GitHub answered HTTP 403 with
// X-RateLimit-Remaining: 0).
//
// Contract (task "Fix CPU/GPU Engine & Updater Bugs"):
//   - the FIRST 403/429 (or a response advertising a zero remaining
//     quota) arms an in-memory cooldown window;
//   - while the window is armed, pageReleasesForAsset returns a typed
//     rate-limit error BEFORE any network call — at most ONE api.github.com
//     attempt per cooldown window;
//   - the typed error is NOT errNoAsset, so every caller (LatestTag,
//     LatestTagForVariant, the variant resolvers) falls through to the
//     rate-limit-free releases Atom feed exactly as before — in ONE call,
//     without a retry loop;
//   - the window length comes from GitHub's own headers (X-RateLimit-Reset
//     / Retry-After) and is capped: a hostile or missing header can never
//     arm a longer cooldown than githubRateLimitMaxCooldown.

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// errGitHubRateLimit marks "api.github.com quota exhausted — the release
// list must come from the Atom feed until the cooldown expires". It is
// deliberately NOT errNoAsset: a rate limit is a network-class failure,
// never a "no prebuilt asset exists" verdict.
var errGitHubRateLimit = errors.New("GitHub API rate limit")

const (
	// githubRateLimitDefaultCooldown arms when GitHub sends no usable
	// reset hint. The anonymous primary quota resets hourly; a bounded
	// 10-minute window keeps one attempt per window without pinning the
	// updater to the full hour.
	githubRateLimitDefaultCooldown = 10 * time.Minute

	// githubRateLimitMaxCooldown caps ANY computed window (a missing,
	// malformed or hostile header can never arm a longer cooldown).
	githubRateLimitMaxCooldown = 15 * time.Minute
)

type githubRateLimitState struct {
	mu     sync.Mutex
	until  time.Time
	reason string
}

// ghRateLimit is the process-wide cooldown state (in memory by design:
// the window only has to outlive a polling storm, not a restart).
var ghRateLimit githubRateLimitState

// githubRateLimitClock is the ONE clock the api.github.com gate and the
// quota-response observer read. Production reads time.Now; tests pin it
// to a fixed logical time so the armed window and the gate verdict are
// computed on the SAME time source. The run-50263048342 all-lane failure
// class: the gate read the real wall clock while a test armed the window
// on a fixed past timestamp, so the window silently expired between arm
// and check and a real network call escaped the "no network while
// armed" contract before any assertion could hold it.
var githubRateLimitClock = time.Now

// markGitHubRateLimited arms the cooldown from ONE rate-limited response.
// The window is max(default, reset-now) capped at the hard ceiling; now
// is injectable for deterministic tests.
func markGitHubRateLimited(resp *http.Response, now time.Time) {
	if resp == nil {
		return
	}

	until := now.Add(githubRateLimitDefaultCooldown)

	if v := resp.Header.Get("X-RateLimit-Reset"); v != "" {
		if epoch, err := strconv.ParseInt(v, 10, 64); err == nil && epoch > 0 {
			if reset := time.Unix(epoch, 0); reset.After(until) {
				until = reset
			}
		}
	}

	if v := resp.Header.Get("Retry-After"); v != "" {
		if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
			if retry := now.Add(time.Duration(secs) * time.Second); retry.After(until) {
				until = retry
			}
		}
	}

	if d := until.Sub(now); d > githubRateLimitMaxCooldown {
		until = now.Add(githubRateLimitMaxCooldown)
	}

	ghRateLimit.mu.Lock()
	ghRateLimit.until = until
	ghRateLimit.reason = fmt.Sprintf(
		"api.github.com responded HTTP %d with the quota exhausted — cooldown until %s",
		resp.StatusCode, until.UTC().Format(time.RFC3339))
	ghRateLimit.mu.Unlock()
}

// githubRateLimited reports whether api.github.com is inside an armed
// cooldown window (and why).
func githubRateLimited(now time.Time) (bool, string) {
	ghRateLimit.mu.Lock()
	defer ghRateLimit.mu.Unlock()

	if now.Before(ghRateLimit.until) {
		return true, ghRateLimit.reason
	}

	return false, ""
}

// checkGitHubRateLimit is the entry gate every api.github.com caller
// passes BEFORE building a request: an armed window returns the typed
// error without touching the network.
func checkGitHubRateLimit(now time.Time) error {
	if limited, why := githubRateLimited(now); limited {
		return fmt.Errorf("%w: %s", errGitHubRateLimit, why)
	}

	return nil
}

// observeGitHubRateLimitResponse inspects one API response and arms the
// cooldown when it is a quota response: HTTP 403/429, or any response
// advertising X-RateLimit-Remaining: 0.
func observeGitHubRateLimitResponse(resp *http.Response, now time.Time) {
	if resp == nil {
		return
	}

	isQuotaStatus := resp.StatusCode == http.StatusForbidden ||
		resp.StatusCode == http.StatusTooManyRequests

	remainingExhausted := resp.Header.Get("X-RateLimit-Remaining") == "0"

	if isQuotaStatus || remainingExhausted {
		markGitHubRateLimited(resp, now)
	}
}

// resetGitHubRateLimitForTest clears the process-wide cooldown (tests
// only — production state is never manually cleared).
func resetGitHubRateLimitForTest() {
	ghRateLimit.mu.Lock()
	ghRateLimit.until = time.Time{}
	ghRateLimit.reason = ""
	ghRateLimit.mu.Unlock()
}
