package api

import (
	"bytes"
	"fmt"

	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// newDefaultLogManager installs a canonical Manager over a fresh TempDir
// as the process-wide default, mirroring the production wiring the
// runtime-log catchers run under. The Manager's sinks are closed through
// t.Cleanup, registered AFTER t.TempDir's own cleanup, so LIFO order runs
// the close BEFORE the TempDir RemoveAll — the run-46785222957 root
// cause: on Windows an open app.log cannot be unlinked ("The process
// cannot access the file because it is being used by another process"),
// so the failed cleanup failed all three catcher tests on windows/amd64
// while Linux (which unlinks open files) silently hid the handle leak.
// The process-wide default is restored by cleanup as well, so the global
// logger state survives even a panicking test.
func newDefaultLogManager(t *testing.T) *logging.Manager {
	t.Helper()

	mgr, err := logging.New(t.TempDir())
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}

	prev := logging.Default()
	t.Cleanup(func() { logging.SetDefault(prev) })
	t.Cleanup(func() { mgr.Close() })
	logging.SetDefault(mgr)

	return mgr
}

// TestWithErrorLogRecordsUserVisibleErrors pins the v1.11.2 runtime-log
// catcher contract: every user-visible API error answered through
// writeErr is recorded in the runtime log with its method, path, status
// and message — an error shown on the screen always has a log
// counterpart. Successful responses and untagged writers log nothing.
func TestWithErrorLogRecordsUserVisibleErrors(t *testing.T) {
	mgr := newDefaultLogManager(t)

	h := withErrorLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ok":
			writeJSON(w, map[string]string{"ok": "1"})
		case "/api/boom":
			writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("attachment store unavailable"))
		default:
			writeErr(w, http.StatusMethodNotAllowed, errMethodNotAllowed())
		}
	}))

	// 1. The reported netcheck defect shape: POST against a GET-only
	//    endpoint — the UI shows "method not allowed", the log must
	//    record the same error.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/netcheck", nil))

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}

	found := false
	for _, e := range mgr.RecentParsed(50) {
		if strings.Contains(e.Raw, "POST /api/netcheck -> 405: method not allowed") {
			found = true
		}
	}
	if !found {
		t.Fatalf("runtime log must record the user-visible 405; recent=%v", mgr.RecentParsed(50))
	}

	// 2. 5xx errors record at ERROR level.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/boom", nil))

	found = false
	for _, e := range mgr.RecentParsed(50) {
		if strings.Contains(e.Raw, "GET /api/boom -> 503: attachment store unavailable") {
			if e.Level != "ERROR" {
				t.Fatalf("5xx must record at ERROR, got %q", e.Level)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("runtime log must record the 503")
	}

	// 3. Successful responses produce NO error-log entry (no noise).
	before := len(mgr.RecentParsed(500))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ok", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	for _, e := range mgr.RecentParsed(500)[before:] {
		if strings.Contains(e.Raw, "/api/ok") {
			t.Fatalf("success responses must not be logged as errors: %v", e.Raw)
		}
	}
}

// postClientException posts one client-exception payload to the sink.
func postClientException(t *testing.T, ts *httptest.Server, body string) *http.Response {
	t.Helper()

	resp, err := http.Post(ts.URL+"/api/logs/client", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST /api/logs/client: %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })

	return resp
}

// TestClientExceptionLogRecordsUIErrors pins the v1.11.3 client
// exception catcher contract (NEXT-005 completion): an exception inside
// the shell itself reaches the same runtime log as an API error — ONE
// sanitized WARN line per admitted event. Untrusted client input is
// bounded (body cap, per-field truncation, control-character
// flattening), malformed and oversized payloads answer 400/413 through
// the standard writeErr envelope, and a wrong method answers 405.
func TestClientExceptionLogRecordsUIErrors(t *testing.T) {
	mgr := newDefaultLogManager(t)

	ts := newNativeTestServer(t, "llama")

	// 1. The canonical window.onerror shape: a TypeError inside the
	//    shell, multiline stack — must record as ONE flattened line.
	resp := postClientException(t, ts, `{"kind":"error","message":"Cannot read properties of undefined (reading 'map')","source":"http://127.0.0.1/app.js","line":123,"col":40,"stack":"TypeError: Cannot read properties of undefined\n    at renderWorkspace (app.js:123:40)\n    at applyClass (app.js:77:3)"}`)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("valid POST status = %d, want 204", resp.StatusCode)
	}

	var found bool
	for _, e := range mgr.RecentParsed(100) {
		if !strings.Contains(e.Raw, "client exception: Cannot read properties of undefined (reading 'map') (http://127.0.0.1/app.js:123:40)") {
			continue
		}
		if e.Level != "WARN" {
			t.Fatalf("client exception must record at WARN, got %q", e.Level)
		}
		if strings.ContainsAny(e.Raw, "\n\r") && strings.Contains(e.Raw, "at ") && strings.Count(e.Raw, "\n") > 1 {
			t.Fatalf("event must stay ONE flattened line, got %q", e.Raw)
		}
		// Whitespace-normalized comparison: flattening maps each
		// control char to ONE space, so "\n    at" (newline + original
		// indentation) becomes five spaces — the order and content of
		// the stack frames is the contract, not the space count.
		flat := regexp.MustCompile(`\s+`).ReplaceAllString(e.Raw, " ")
		if !strings.Contains(flat, "stack: TypeError: Cannot read properties of undefined at renderWorkspace (app.js:123:40) at applyClass (app.js:77:3)") {
			t.Fatalf("stack must be present and newline-flattened, got %q", e.Raw)
		}
		found = true
	}
	if !found {
		t.Fatalf("runtime log must record the client exception; recent=%v", mgr.RecentParsed(100))
	}

	// 2. Wrong method: 405 through the standard error envelope (and
	//    recorded by the API-error catcher like every other 4xx).
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/logs/client", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/logs/client: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", resp2.StatusCode)
	}

	// 3. Malformed JSON: 400.
	resp3 := postClientException(t, ts, `{not json`)
	if resp3.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed POST status = %d, want 400", resp3.StatusCode)
	}

	// 4. Oversized body: 413.
	huge := fmt.Sprintf(`{"kind":"error","message":"%s"}`, strings.Repeat("x", clientLogMaxBodyBytes+64))
	resp4 := postClientException(t, ts, huge)
	if resp4.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized POST status = %d, want 413", resp4.StatusCode)
	}

	// 5. Field truncation: a 10k-rune message keeps exactly
	//    clientLogMaxMessage runes — no more leaks into the log.
	resp5 := postClientException(t, ts, fmt.Sprintf(`{"kind":"unhandledrejection","message":"%s"}`, strings.Repeat("y", 10000)))
	if resp5.StatusCode != http.StatusNoContent {
		t.Fatalf("truncation POST status = %d, want 204", resp5.StatusCode)
	}

	var foundTruncated bool
	needle := "client exception: " + strings.Repeat("y", clientLogMaxMessage)
	for _, e := range mgr.RecentParsed(200) {
		if strings.Contains(e.Raw, needle+"yyy") {
			t.Fatalf("message must truncate to %d runes", clientLogMaxMessage)
		}
		if strings.Contains(e.Raw, needle) {
			foundTruncated = true
		}
	}
	if !foundTruncated {
		t.Fatalf("runtime log must record the truncated rejection")
	}
}

// TestClientExceptionLogRateLimited pins the admission contract: the
// fixed-window budget bounds BOTH the accepted events AND the log lines
// they produce; over-budget events answer 429 and — deliberately — the
// 429 itself is never routed into the runtime log, so an exception storm
// cannot fill the log through its own throttle refusals.
func TestClientExceptionLogRateLimited(t *testing.T) {
	mgr := newDefaultLogManager(t)

	ts := newNativeTestServer(t, "llama")

	admitted := 0
	throttled := 0
	for i := 0; i < clientLogBudget+3; i++ {
		resp := postClientException(t, ts, fmt.Sprintf(`{"kind":"error","message":"storm %d"}`, i))
		switch resp.StatusCode {
		case http.StatusNoContent:
			admitted++
		case http.StatusTooManyRequests:
			throttled++
		default:
			t.Fatalf("event %d: unexpected status %d", i, resp.StatusCode)
		}
	}

	if admitted != clientLogBudget || throttled != 3 {
		t.Fatalf("admitted=%d throttled=%d, want %d/3", admitted, throttled, clientLogBudget)
	}

	logged := 0
	for _, e := range mgr.RecentParsed(200) {
		if strings.Contains(e.Raw, "client exception: storm ") {
			logged++
		}
		if strings.Contains(e.Raw, "rate limit exceeded") {
			t.Fatalf("the 429 answer must never reach the runtime log, got %q", e.Raw)
		}
	}
	if logged != clientLogBudget {
		t.Fatalf("runtime log recorded %d client exceptions, want exactly %d", logged, clientLogBudget)
	}
}

// TestClientLogLimiterWindowRollover pins the limiter's fixed-window
// behavior with an injected clock: the budget resets after one full
// window, never mid-window.
func TestClientLogLimiterWindowRollover(t *testing.T) {
	l := newClientLogLimiter(2, time.Minute)
	base := time.Unix(1700000000, 0)

	if !l.allowAt(base) || !l.allowAt(base) {
		t.Fatalf("budget must admit the first two events")
	}
	if l.allowAt(base.Add(59 * time.Second)) {
		t.Fatalf("budget must be exhausted within the same window")
	}
	if !l.allowAt(base.Add(61 * time.Second)) {
		t.Fatalf("budget must reset after the window rolls over")
	}
}
