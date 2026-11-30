package api_test

// token_test.go — the authenticated API surface: fail-closed semantics,
// constant-time comparison shape, both accepted header spellings, and
// the pass-through contract when no token is configured.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/api"
)

func testGuardedHandler(token string) http.Handler {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("core"))
	})
	return api.TokenGuard(inner, token)
}

func TestTokenGuardEmptyTokenIsPassThrough(t *testing.T) {
	h := testGuardedHandler("")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("no token configured: the guard must not exist, got %d", rec.Code)
	}
}

func TestTokenGuardRequiresToken(t *testing.T) {
	h := testGuardedHandler("correct-horse-battery-staple")

	// No credential → 401, typed WWW-Authenticate, no core call.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing credential = %d, want 401", rec.Code)
	}
	if rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatal("the refusal must carry WWW-Authenticate")
	}

	// Wrong credential → 401.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong bearer = %d, want 401", rec.Code)
	}

	// Correct bearer → the core answers.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set("Authorization", "Bearer correct-horse-battery-staple")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "core" {
		t.Fatalf("correct bearer = %d %q, want 200 core", rec.Code, rec.Body.String())
	}

	// Correct key header → the core answers.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set("X-SHEYTAN-API-Key", "correct-horse-battery-staple")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("correct key header = %d, want 200", rec.Code)
	}

	// The refusal body never echoes the presented credential.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set("Authorization", "Bearer secret-credential-value")
	h.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "secret-credential-value") {
		t.Fatal("the refusal must never echo credential material")
	}
}

func TestTokenGuardCoversWebSocketAndMCPPaths(t *testing.T) {
	h := testGuardedHandler("t0k3n")
	for _, path := range []string{"/api/run", "/ws/activity", "/mcp"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("path %s without a credential = %d, want 401", path, rec.Code)
		}
	}
}
