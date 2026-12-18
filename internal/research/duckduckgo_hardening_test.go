package research

// duckduckgo_hardening_test.go — the 2026-12-18 search-hardening contract:
// browser-compatible UA, HTML→Lite fallback, clean uddg unwrap (single
// decode, protocol-relative wrappers), structured 403/429 diagnostics, and
// challenge-vs-empty classification.
import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const ddgLiteFixture = `<!DOCTYPE html>
<html><head><title>results</title></head><body>
<table>
 <tr><td>1.</td><td><a rel="nofollow" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc%2Farticle" class="result-link">Go documentation</a></td></tr>
 <tr><td class='result-snippet'>Clean destination URLs are required.</td></tr>
 <tr><td>2.</td><td><a rel="nofollow" href="https://go.dev/blog/slices" class="result-link">Go Slices</a></td></tr>
 <tr><td class='result-snippet'>Direct links pass through unwrapped.</td></tr>
</table>
</body></html>`

func TestParseDuckDuckGoLiteParsesLinksAndSnippets(t *testing.T) {
	items, err := parseDuckDuckGoLite([]byte(ddgLiteFixture))
	if err != nil {
		t.Fatalf("parse lite: %v", err)
	}

	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}

	if items[0].Title != "Go documentation" {
		t.Fatalf("title = %q", items[0].Title)
	}

	// The tracking wrapper is stripped back to the CLEAN destination.
	if items[0].URL != "https://go.dev/doc/article" {
		t.Fatalf("uddg unwrap = %q, want the clean destination", items[0].URL)
	}

	if items[0].Snippet != "Clean destination URLs are required." {
		t.Fatalf("snippet = %q", items[0].Snippet)
	}

	if items[1].URL != "https://go.dev/blog/slices" {
		t.Fatalf("direct URL must pass through unwrapped, got %q", items[1].URL)
	}
}

func TestDuckDuckGoNormalizeUnwrapsTrackingRedirectsCleanly(t *testing.T) {
	cases := map[string]struct {
		raw  string
		want string
	}{
		// The destination carries %XX in its own path: the historical
		// double-decode corrupted it ("a%2520b" became "a b"). ONE decode
		// preserves the destination exactly.
		"single decode preserves escapes": {
			"https://duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fpath%2520with%2Bplus",
			"https://example.com/path%20with+plus",
		},
		"protocol relative wrapper": {
			"//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.net%2Fx",
			"https://example.net/x",
		},
		"duck.co wrapper": {
			"https://duck.co/l/?uddg=https%3A%2F%2Fexample.org%2Fy",
			"https://example.org/y",
		},
		"plain result url passes through": {
			"https://example.com/direct",
			"https://example.com/direct",
		},
	}

	for name, tc := range cases {
		if got := normalizeDuckDuckGoURL(tc.raw); got != tc.want {
			t.Fatalf("%s: normalize = %q, want %q", name, got, tc.want)
		}
	}
}

func TestDuckDuckGoProviderUsesBrowserUserAgent(t *testing.T) {
	seen := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`<html><body><div class="no-results">No results found</div></body></html>`))
	}))
	defer server.Close()

	provider := NewDuckDuckGoProvider(server.Client(), server.URL)
	_, _ = provider.Search(context.Background(), SearchRequest{Query: "ua probe"})

	if seen == "" || seen == DefaultUserAgent() {
		t.Fatalf("the HTML endpoint must send the browser-compatible UA, got %q", seen)
	}
}

func TestDuckDuckGoProviderFallsBackToLite(t *testing.T) {
	// The HTML surface answers 200 with an unparseable (empty) page; the
	// Lite surface serves real results. ONE fallback, no retry loop.
	htmlHits := 0
	liteHits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/html"):
			htmlHits++
			_, _ = w.Write([]byte(`<html><body><div class="nothing">nothing here</div></body></html>`))
		case strings.HasSuffix(r.URL.Path, "/lite"):
			liteHits++
			_, _ = w.Write([]byte(ddgLiteFixture))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := NewDuckDuckGoProvider(server.Client(), server.URL)

	response, err := provider.Search(context.Background(), SearchRequest{Query: "fallback"})
	if err != nil {
		t.Fatalf("search with lite fallback: %v", err)
	}

	if htmlHits != 1 || liteHits != 1 {
		t.Fatalf("fallback must be exactly one HTML + one Lite request, got html=%d lite=%d", htmlHits, liteHits)
	}

	if len(response.Results) == 0 {
		t.Fatal("the Lite results must surface")
	}

	if response.Results[0].URL != "https://go.dev/doc/article" {
		t.Fatalf("first result = %q, want the unwrapped destination", response.Results[0].URL)
	}
}

func TestDuckDuckGoProviderNamesBlockedClassWithoutRetry(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()

	provider := NewDuckDuckGoProvider(server.Client(), server.URL)

	_, err := provider.Search(context.Background(), SearchRequest{Query: "blocked"})
	if !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("blocked search must stay in the provider-unavailable class, got %v", err)
	}

	if !strings.Contains(err.Error(), "HTTP 403") || !strings.Contains(err.Error(), "anti-bot") {
		t.Fatalf("the diagnostic must name the blocked class, got %v", err)
	}

	// NO retry loop: one request total (the provider never re-attempts a
	// refused search).
	if hits != 1 {
		t.Fatalf("a 403 must never be retried, hits = %d", hits)
	}
}

func TestDuckDuckGoChallengePageIsNotNoResults(t *testing.T) {
	challenge := []byte(`<html><body><p>Unfortunately, bots use DuckDuckGo too.
	Please complete the following challenge so we can verify that you are human.</p></body></html>`)

	if !isDuckDuckGoChallengePage(challenge) {
		t.Fatal("the challenge page must be classified as a challenge")
	}

	empty := []byte(`<html><body><div class="no-results">No results found</div></body></html>`)
	if isDuckDuckGoChallengePage(empty) {
		t.Fatal("a genuine empty result page must stay in the no-results class")
	}
}
