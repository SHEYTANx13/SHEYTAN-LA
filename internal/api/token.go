package api

// token.go — the authenticated API surface. The core's HTTP API is
// loopback-local by design (the desktop rides the identity-verified
// localipc endpoint; the headless serve mode binds loopback unless the
// operator explicitly re-binds it). When the operator DOES expose the
// API beyond the loopback — a remote/online agent combining local and
// online work — an API token turns every API/WS/MCP request into an
// authenticated one. Fail closed: the guard is active for every path it
// wraps and compares in constant time; an unset token means the guard
// does not exist and the surface stays loopback-only by binding rules.
//
// The guard never appears where identity already exists: the localipc
// endpoint keeps its per-user pipe/socket + handshake-key contract and
// is NEVER wrapped (a desktop client carries no bearer token).

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"
)

// TokenGuard wraps h so that every request must carry the token. An
// empty token returns h unchanged (the loopback-only default; there is
// deliberately no "empty token = allow" state anywhere).
//
// Accepted spellings, in order:
//
//	Authorization: Bearer <token>
//	X-SHEYTAN-API-Key: <token>
//
// The comparison is constant-time over the raw bytes; the header values
// are never logged and never echoed in the refusal.
func TokenGuard(h http.Handler, token string) http.Handler {
	token = strings.TrimSpace(token)
	if token == "" {
		// No token configured: no guard. The server must NOT be bound
		// beyond the loopback in this state — the serve command owns
		// that rule and prints it at startup.
		return h
	}

	want := sha256.Sum256([]byte(token))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(bearerToken(r)))
		// Comparing fixed-length digests: no length leakage, constant
		// time, and the raw credential is never retained.
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="sheytan-la api"`)
			http.Error(w, "unauthorized: a valid API token is required on this surface", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// bearerToken extracts the presented credential from the two accepted
// header spellings ("" when neither is present).
func bearerToken(r *http.Request) string {
	if h := strings.TrimSpace(r.Header.Get("Authorization")); h != "" {
		if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
			return strings.TrimSpace(h[7:])
		}
		// A bare token in Authorization is accepted too (curl-friendly).
		if !strings.ContainsAny(h, " \t") {
			return h
		}
	}
	if k := strings.TrimSpace(r.Header.Get("X-SHEYTAN-API-Key")); k != "" {
		return k
	}
	return ""
}
