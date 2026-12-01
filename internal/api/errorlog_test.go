package api

import (
	"fmt"

	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// TestWithErrorLogRecordsUserVisibleErrors pins the v1.11.2 runtime-log
// catcher contract: every user-visible API error answered through
// writeErr is recorded in the runtime log with its method, path, status
// and message — an error shown on the screen always has a log
// counterpart. Successful responses and untagged writers log nothing.
func TestWithErrorLogRecordsUserVisibleErrors(t *testing.T) {
	mgr, err := logging.New(t.TempDir())
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}

	prev := logging.Default()
	logging.SetDefault(mgr)
	defer logging.SetDefault(prev)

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
