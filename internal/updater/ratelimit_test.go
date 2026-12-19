package updater

// ratelimit_test.go — the Bug-B contract: one api.github.com quota
// response arms a cooldown; every caller inside the window gets the
// typed error WITHOUT a network attempt; the window honors GitHub's own
// reset hints and is hard-capped.
import (
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestObserveGitHubRateLimitResponseArmsCooldown(t *testing.T) {
	resetGitHubRateLimitForTest()
	defer resetGitHubRateLimitForTest()

	now := time.Date(2026, 12, 18, 8, 30, 0, 0, time.UTC)

	resp := &http.Response{
		StatusCode: http.StatusForbidden,
		Header: http.Header{
			"X-RateLimit-Remaining": []string{"0"},
			"X-RateLimit-Reset":     []string{strconv.FormatInt(now.Add(30*time.Minute).Unix(), 10)},
		},
	}

	observeGitHubRateLimitResponse(resp, now)

	limited, why := githubRateLimited(now.Add(time.Second))
	if !limited {
		t.Fatal("cooldown must be armed right after a 403 quota response")
	}
	if why == "" {
		t.Fatal("cooldown reason must be reported")
	}

	// GitHub's own reset hint is honored but hard-capped at the ceiling.
	limited, _ = githubRateLimited(now.Add(githubRateLimitMaxCooldown))
	if limited {
		t.Fatal("cooldown must expire at the hard cap even with a later reset header")
	}
}

func TestObserveGitHubRateLimitResponseDefaultWindow(t *testing.T) {
	resetGitHubRateLimitForTest()
	defer resetGitHubRateLimitForTest()

	now := time.Date(2026, 12, 18, 8, 30, 0, 0, time.UTC)

	// 429 without any usable headers: the default bounded window arms.
	resp := &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Header:     http.Header{},
	}

	observeGitHubRateLimitResponse(resp, now)

	if limited, _ := githubRateLimited(now.Add(time.Minute)); !limited {
		t.Fatal("default cooldown must arm on a bare 429")
	}

	if limited, _ := githubRateLimited(now.Add(githubRateLimitDefaultCooldown + time.Minute)); limited {
		t.Fatal("default cooldown must expire")
	}
}

func TestCheckGitHubRateLimitBlocksBeforeAnyNetworkCall(t *testing.T) {
	resetGitHubRateLimitForTest()
	defer resetGitHubRateLimitForTest()

	now := time.Date(2026, 12, 18, 8, 30, 0, 0, time.UTC)

	// The gate and the quota observer must read the SAME clock the
	// window was armed on: pin the package clock to the fixed logical
	// time (restored via defer) so the armed window cannot silently
	// expire between arm and check and send a real network call to
	// api.github.com — the run-50263048342 all-lane failure class.
	githubRateLimitClock = func() time.Time { return now }
	defer func() { githubRateLimitClock = time.Now }()

	// Arm the window directly (no response needed for the gate contract).
	observeGitHubRateLimitResponse(&http.Response{
		StatusCode: http.StatusForbidden,
		Header:     http.Header{},
	}, now)

	_, err := pageReleasesForAsset(t.Context(), AssetName)
	if err == nil {
		t.Fatal("pageReleasesForAsset must refuse while the cooldown is armed")
	}

	// The typed error class travels to the caller — NOT a "no asset"
	// verdict, so the Atom-feed fallback engages exactly as designed.
	if !errors.Is(err, errGitHubRateLimit) {
		t.Fatalf("error must wrap errGitHubRateLimit, got %v", err)
	}

	if IsNoAssetError(err) {
		t.Fatal("a rate limit must never be classified as a no-asset verdict")
	}

	// An unarmed window passes the gate.
	resetGitHubRateLimitForTest()
	if err := checkGitHubRateLimit(now); err != nil {
		t.Fatalf("unarmed window must pass the gate, got %v", err)
	}
}
