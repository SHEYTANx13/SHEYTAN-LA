// Package netguard provides the ONE shared SSRF-hardened HTTP client for
// every outbound web surface (the fetch tool, the research providers).
//
// The 2026-12-18 task contract ("2026 Connect-Time SSRF Security"):
//
//   - NEVER rely solely on pre-fetch net.LookupIP — resolving before the
//     dial leaves a DNS-rebinding window (the second, transport-level
//     lookup can return a private address) and misses IPv4-mapped IPv6
//     bypasses;
//   - the transport's net.Dialer.Control hook inspects the ACTUAL
//     resolved net.IP at TCP connect time — the last possible moment —
//     after converting IPv4-mapped IPv6 to IPv4 via To4(), closing the
//     ::ffff:127.0.0.1 / ::ffff:169.254.169.254 / ::ffff:100.64.0.1
//     classes;
//   - blocked: 0.0.0.0/8, 10.0.0.0/8, 100.64.0.0/10 (CGNAT), 127.0.0.0/8,
//     169.254.0.0/16 (link-local / cloud metadata), 172.16.0.0/12,
//     192.168.0.0/16, ::1, fc00::/7 (IPv6 ULA), fe80::/10 (IPv6
//     link-local), 64:ff9b::/96 (NAT64), unspecified, multicast, plus the
//     documentation/benchmark ranges;
//   - only http and https schemes, NO environment proxies (Proxy: nil —
//     a proxy is itself a redirect the URL rules never saw), and every
//     redirect hop re-validated (max 5, scheme continuity, no https→http
//     downgrade, no embedded credentials).
//
// Security is Go-owned here: callers cannot bypass the guard by passing
// a URL — the guard runs at connect time on the resolved address.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// Guard defaults (shared by every client built through this package).
const (
	DefaultDialTimeout = 10 * time.Second
	DefaultKeepAlive   = 30 * time.Second
	DefaultHTTPTimeout = 30 * time.Second
	MaxRedirectHops    = 5
)

// ErrBlockedDestination is the typed failure for every connect-time SSRF
// refusal. Callers may surface it; the message names the refused address.
var ErrBlockedDestination = errors.New("netguard: destination address is not a public unicast address")

// Policy configures one hardened client. The zero value is production
// hardened (no private relaxation, 10s dial / 30s client timeout).
type Policy struct {
	// DialTimeout bounds the TCP connect (and the whole DNS resolution
	// the dialer performs).
	DialTimeout time.Duration

	// HTTPTimeout bounds the entire request through the built client.
	HTTPTimeout time.Duration

	// AllowPrivateHook, when non-nil, may relax the private-IP guard —
	// TEST-ONLY relaxation for loopback httptest servers (the same seam
	// pattern as tools.fetchPrivateAllowed). Production code passes nil;
	// the hook is consulted at every connect, so a test can flip it off
	// mid-test and the guard re-engages immediately.
	AllowPrivateHook func() bool
}

// dialTimeout resolves the configured dial timeout.
func (p Policy) dialTimeout() time.Duration {
	if p.DialTimeout > 0 {
		return p.DialTimeout
	}
	return DefaultDialTimeout
}

// httpTimeout resolves the configured client timeout.
func (p Policy) httpTimeout() time.Duration {
	if p.HTTPTimeout > 0 {
		return p.HTTPTimeout
	}
	return DefaultHTTPTimeout
}

// privateAllowed consults the policy's relaxation hook (nil = never).
func (p Policy) privateAllowed() bool {
	if p.AllowPrivateHook == nil {
		return false
	}
	return p.AllowPrivateHook()
}

// DialContext returns the hardened DialContext for custom transports:
// the net.Dialer carries a Control hook that inspects the ACTUAL
// resolved IP at TCP connect time. allowPrivate may be nil.
func DialContext(allowPrivate func() bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return DialContextWithPolicy(Policy{AllowPrivateHook: allowPrivate})
}

// DialContextWithPolicy is DialContext with a full policy.
func DialContextWithPolicy(policy Policy) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout:   policy.dialTimeout(),
		KeepAlive: DefaultKeepAlive,
		Control: func(network, addr string, _ syscall.RawConn) error {
			// TEST RELAXATION: only ever consulted per-connect, so the
			// guard re-engages the moment the hook stops allowing.
			if policy.privateAllowed() {
				return nil
			}

			return GuardConnect(addr)
		},
	}

	return dialer.DialContext
}

// GuardConnect is the connect-time verdict for ONE resolved address in
// host:port form. It runs inside the Dialer.Control hook — AFTER DNS
// resolution, at the last possible moment — and fail-closes on anything
// that is not a globally routable unicast IP. IPv4-mapped IPv6 addresses
// are normalized through To4() BEFORE classification, so
// ::ffff:127.0.0.1 is judged by its IPv4 truth, not its IPv6 costume.
func GuardConnect(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		// No port: treat the whole string as the host (Control always
		// passes host:port for TCP, but fail-closed beats guessing).
		host = addr
	}

	ip := net.ParseIP(TrimHostBrackets(host))
	if ip == nil {
		return fmt.Errorf("%w: unparseable connect address %q", ErrBlockedDestination, addr)
	}

	// IPv4-mapped IPv6 → IPv4 truth first (the ::ffff:bypass class).
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}

	if IsBlockedIP(ip) {
		return fmt.Errorf("%w: %s", ErrBlockedDestination, ip.String())
	}

	return nil
}

// IsBlockedIP reports whether ip must NEVER be dialed from an outbound
// web surface. IPv4-mapped input is normalized (To4) defensively here.
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}

	if v4 := ip.To4(); v4 != nil {
		return isBlockedIPv4(v4)
	}

	return isBlockedIPv6(ip)
}

// isBlockedIPv4 classifies a 4-byte IPv4 address.
func isBlockedIPv4(ip net.IP) bool {
	if len(ip) != net.IPv4len {
		ip = ip.To4()
		if ip == nil {
			return true
		}
	}

	switch {
	case ip[0] == 0: // 0.0.0.0/8 — "this network"
		return true
	case ip[0] == 10: // 10.0.0.0/8 — RFC1918 private
		return true
	case ip[0] == 100 && ip[1] >= 64 && ip[1] <= 127: // 100.64.0.0/10 CGNAT
		return true
	case ip[0] == 127: // 127.0.0.0/8 loopback
		return true
	case ip[0] == 169 && ip[1] == 254: // 169.254.0.0/16 link-local / cloud metadata
		return true
	case ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31: // 172.16.0.0/12 RFC1918
		return true
	case ip[0] == 192 && ip[1] == 168: // 192.168.0.0/16 RFC1918
		return true
	case ip[0] == 192 && ip[1] == 0 && ip[2] == 2: // TEST-NET-1
		return true
	case ip[0] == 198 && (ip[1] == 18 || ip[1] == 19): // benchmarking
		return true
	case ip[0] == 198 && ip[1] == 51 && ip[2] == 100: // TEST-NET-2
		return true
	case ip[0] == 203 && ip[1] == 0 && ip[2] == 113: // TEST-NET-3
		return true
	case ip[0] >= 224: // multicast (224/4) + reserved class E (240/4, 255.255.255.255)
		return true
	}

	return false
}

// isBlockedIPv6 classifies a 16-byte IPv6 address.
func isBlockedIPv6(ip net.IP) bool {
	if len(ip) != net.IPv6len {
		ip = ip.To16()
		if ip == nil {
			return true
		}
	}

	if ip.IsUnspecified() ||
		ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() {
		return true
	}

	switch {
	// fc00::/7 — unique local addresses.
	case (ip[0] & 0xfe) == 0xfc:
		return true

	// ff00::/8 — multicast.
	case ip[0] == 0xff:
		return true

	// 64:ff9b::/96 — NAT64 translation prefix (the final 4 bytes embed
	// an IPv4 address; the whole prefix stays blocked for outbound web
	// surfaces).
	case ip[0] == 0x00 && ip[1] == 0x64 && ip[2] == 0xff && ip[3] == 0x9b &&
		ip[4] == 0 && ip[5] == 0 && ip[6] == 0 && ip[7] == 0 &&
		ip[8] == 0 && ip[9] == 0 && ip[10] == 0 && ip[11] == 0:
		return true

	// 2001:db8::/32 — documentation.
	case ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8:
		return true

	// ::ffff:0:0/96 — IPv4-mapped (defensive: callers normalize first).
	case ip[0] == 0 && ip[1] == 0 && ip[2] == 0 && ip[3] == 0 &&
		ip[4] == 0 && ip[5] == 0 && ip[6] == 0 && ip[7] == 0 &&
		ip[8] == 0 && ip[9] == 0 && ip[10] == 0xff && ip[11] == 0xff:
		return true
	}

	return false
}

// NewClient builds the hardened HTTP client: connect-time SSRF guard,
// no environment proxies, HTTP/2 where offered, bounded redirect policy.
func NewClient(policy Policy) *http.Client {
	transport := &http.Transport{
		// Proxy: nil — environment proxies are an unintended exfiltration
		// path (the URL rules above never validated what a proxy does).
		Proxy:             nil,
		ForceAttemptHTTP2: true,
		DialContext:       DialContextWithPolicy(policy),
	}

	return &http.Client{
		Transport:     transport,
		Timeout:       policy.httpTimeout(),
		CheckRedirect: RedirectPolicy(policy.privateAllowed),
	}
}

// RedirectPolicy returns the bounded redirect validator: max 5 hops,
// http/https only, no https→http downgrade, no embedded credentials.
// The CONNECT-TIME guard still re-validates every hop's resolved address
// — the redirect policy is scheme/credential hygiene, not the IP gate.
func RedirectPolicy(allowPrivate func() bool) func(req *http.Request, via []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= MaxRedirectHops {
			return fmt.Errorf("netguard: too many redirects (>= %d hops)", MaxRedirectHops)
		}

		scheme := strings.ToLower(req.URL.Scheme)
		if scheme != "http" && scheme != "https" {
			return fmt.Errorf("%w: redirect scheme %q is not http(s)", ErrBlockedDestination, scheme)
		}

		if len(via) > 0 && strings.ToLower(via[0].URL.Scheme) == "https" && scheme == "http" {
			return fmt.Errorf("%w: https → http redirect downgrade", ErrBlockedDestination)
		}

		if req.URL.User != nil {
			return fmt.Errorf("%w: redirect target carries embedded credentials", ErrBlockedDestination)
		}

		if req.URL.Hostname() == "" {
			return fmt.Errorf("%w: redirect target has no host", ErrBlockedDestination)
		}

		// Test relaxation (loopback httptest redirect chains) mirrors the
		// connect hook: per-hop, re-evaluated every time.
		if allowPrivate != nil && allowPrivate() {
			return nil
		}

		if host := req.URL.Hostname(); net.ParseIP(TrimHostBrackets(host)) != nil {
			ip := net.ParseIP(TrimHostBrackets(host))
			if v4 := ip.To4(); v4 != nil {
				ip = v4
			}
			if IsBlockedIP(ip) {
				return fmt.Errorf("%w: redirect target %s", ErrBlockedDestination, ip.String())
			}
		}

		return nil
	}
}

// TrimHostBrackets strips surrounding brackets from an IPv6 literal.
func TrimHostBrackets(host string) string {
	return strings.Trim(host, "[]")
}
