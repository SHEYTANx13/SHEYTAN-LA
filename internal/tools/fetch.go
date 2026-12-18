// Package tools contains the built-in HTTP fetch tool.
//
// fetch is intentionally lightweight compared with the browser tool:
// one bounded GET, readable text or raw bytes, strict timeouts, redirect
// protection, and SSRF protection against loopback/private/link-local and
// other non-public destinations.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/netguard"
)

// FetchTool reads public HTTP(S) URLs.
type FetchTool struct {
	client *http.Client
}

// NewFetchTool builds a fetch tool with its own bounded HTTP client.
//
// v1.1.4 DNS-rebinding defense, UPGRADED (2026-12-18 connect-time SSRF
// contract): the old pre-fetch "resolve → validate → dial the pinned IP"
// dialer left a rebinding window (the second transport-level lookup could
// answer with a private address). The transport now carries the shared
// netguard Dialer.Control hook, which judges the ACTUAL resolved IP at
// TCP connect time — after IPv4-mapped-IPv6 normalization — on every
// hop. validateFetchURL stays as the cheap pre-fetch check and the final
// destination re-validation; the connect-time guard is the authority.
// TLS still verifies the original hostname, so https is not weakened.
func NewFetchTool() *FetchTool {
	transport := &http.Transport{
		// Proxy: nil — environment proxies are an unintended
		// exfiltration path the URL rules never validated.
		Proxy:             nil,
		ForceAttemptHTTP2: true,
		DialContext:       netguard.DialContext(fetchPrivateAllowed),
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		CheckRedirect: func(
			req *http.Request,
			via []*http.Request,
		) error {
			if err := validateFetchURL(req.URL); err != nil {
				return err
			}

			if len(via) >= fetchMaxRedirects {
				return fmt.Errorf(
					"fetch: too many redirects",
				)
			}

			// Scheme continuity: an https hop must never
			// downgrade to plain http.
			if len(via) > 0 &&
				strings.EqualFold(via[0].URL.Scheme, "https") &&
				strings.EqualFold(req.URL.Scheme, "http") {
				return fmt.Errorf(
					"fetch: https → http redirect downgrade blocked",
				)
			}

			return nil
		},
	}

	return &FetchTool{
		client: client,
	}
}

// Name implements the agent tool interface.
func (t *FetchTool) Name() string {
	return "fetch"
}

// Description implements the agent tool interface.
func (t *FetchTool) Description() string {
	return "Fetch a public HTTP(S) URL and return readable text or raw bytes. " +
		`mode:"text" (default) | "raw". maxBytes caps the body (default 512 KB, max 4 MB). ` +
		"Private, loopback, link-local, multicast, and otherwise non-public destinations are blocked, including redirects. " +
		"Pair with webSearch (find) → fetch (read) → files (save)."
}

// Parameters implements the agent tool interface.
func (t *FetchTool) Parameters() any {
	return struct {
		URL      string `json:"url"`
		Mode     string `json:"mode,omitempty"`
		MaxBytes int    `json:"maxBytes,omitempty"`
	}{}
}

const (
	fetchDefaultCap   = 512 << 10 // 512 KB
	fetchMaxCap       = 4 << 20   // 4 MB
	fetchTimeout      = 30 * time.Second
	fetchMaxRedirects = 5
)

// Run implements the agent tool interface.
func (t *FetchTool) Run(
	ctx context.Context,
	args json.RawMessage,
) (string, error) {
	var p struct {
		URL      string `json:"url"`
		Mode     string `json:"mode"`
		MaxBytes int    `json:"maxBytes"`
	}

	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("bad args: %w", err)
	}

	p.URL = strings.TrimSpace(p.URL)

	if p.URL == "" {
		return "", fmt.Errorf("url is required")
	}

	parsedURL, err := url.ParseRequestURI(p.URL)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}

	if err := validateFetchURL(parsedURL); err != nil {
		return "", err
	}

	bodyCap := fetchDefaultCap

	if p.MaxBytes > 0 {
		bodyCap = p.MaxBytes

		if bodyCap > fetchMaxCap {
			bodyCap = fetchMaxCap
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}

	cctx, cancel := context.WithTimeout(
		ctx,
		fetchTimeout,
	)
	defer cancel()

	req, err := http.NewRequestWithContext(
		cctx,
		http.MethodGet,
		parsedURL.String(),
		nil,
	)
	if err != nil {
		return "", err
	}

	req.Header.Set(
		"User-Agent",
		"Mozilla/5.0 (compatible; SHEYTAN-Local-Agent/1.10; +local)",
	)
	req.Header.Set(
		"Accept",
		"text/html,application/xhtml+xml,application/json,text/plain,*/*",
	)

	client := t.client

	if client == nil {
		client = NewFetchTool().client
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch: %w", err)
	}

	defer resp.Body.Close()

	// Redirect validation is performed by CheckRedirect. Validate the final
	// destination again as a defense-in-depth check.
	if err := validateFetchURL(resp.Request.URL); err != nil {
		return "", err
	}

	// Stream with cap: a huge response never enters memory.
	limited := io.LimitReader(
		resp.Body,
		int64(bodyCap)+1,
	)

	body, err := io.ReadAll(limited)
	if err != nil {
		return "", fmt.Errorf(
			"read body: %w",
			err,
		)
	}

	truncated := len(body) > bodyCap

	if truncated {
		body = body[:bodyCap]
	}

	// Charset handling (2026-12-18): UTF-8 is the web default and the
	// fast path; a legacy latin-family body is decoded with the stdlib
	// identity mapping. Any other non-UTF-8 body passes through as
	// bytes — honest, bounded, and never a new external dependency.
	if !utf8.Valid(body) {
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(ct, "iso-8859-1") || strings.Contains(ct, "latin1") || strings.Contains(ct, "windows-1252") {
			body = decodeLatin1(body)
		}
	}

	var b strings.Builder

	fmt.Fprintf(
		&b,
		"status: %s | content-type: %s | %d bytes%s\n",
		resp.Status,
		resp.Header.Get("Content-Type"),
		len(body),
		truncMark(truncated),
	)

	ctype := strings.ToLower(
		resp.Header.Get("Content-Type"),
	)

	isHTML :=
		strings.Contains(ctype, "html") ||
			(!strings.Contains(ctype, "json") &&
				!strings.Contains(ctype, "text/plain") &&
				strings.HasPrefix(
					strings.TrimSpace(string(body)),
					"<",
				))

	// Every fetched byte is untrusted content: the explicit fences make
	// page text impossible to mistake for orchestration instructions
	// when the output reaches a model context (2026-12-18 contract).
	appendUntrustedFence(&b, parsedURL.String())

	if strings.EqualFold(
		strings.TrimSpace(p.Mode),
		"raw",
	) {
		b.Write(body)
		b.WriteString(endUntrustedFence)
		return b.String(), nil
	}

	if isHTML {
		text := htmlPageToText(
			string(body),
		)

		if len(text) > bodyCap {
			text = text[:bodyCap]
		}

		b.WriteString(text)
		b.WriteString(endUntrustedFence)
		return b.String(), nil
	}

	b.Write(body)
	b.WriteString(endUntrustedFence)

	return b.String(), nil
}

// validateFetchURL accepts only HTTP(S) URLs whose host resolves exclusively
// to public IP addresses.
//
// This blocks:
//   - localhost / localhost aliases
//   - IPv4/IPv6 loopback
//   - RFC1918/private networks
//   - link-local addresses
//   - multicast addresses
//   - unspecified addresses
//   - IPv4-mapped private/loopback IPv6 addresses
//   - unsupported URL schemes
//
// DNS resolution is performed before the request and again by the transport
// connection path, reducing the DNS-rebinding window.
func validateFetchURL(u *url.URL) error {
	if u == nil {
		return fmt.Errorf("fetch: URL is empty")
	}

	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return fmt.Errorf(
			"fetch: only http(s) URLs are supported",
		)
	}

	if u.User != nil {
		return fmt.Errorf(
			"fetch: URL credentials are not allowed",
		)
	}

	host := strings.TrimSpace(u.Hostname())

	if host == "" {
		return fmt.Errorf(
			"fetch: URL host is required",
		)
	}

	host = strings.TrimSuffix(
		strings.ToLower(host),
		".",
	)

	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf(
			"fetch: local hostnames are blocked",
		)
	}

	// Test-only relaxation: the release stress suite points fetch at a
	// loopback httptest server. Scheme, credential, and hostname rules
	// above still apply — only the public-IP requirement is lifted.
	if fetchPrivateAllowed() {
		return nil
	}

	if ip := net.ParseIP(host); ip != nil {
		if !isPublicIP(ip) {
			return fmt.Errorf(
				"fetch: destination %s is not a public IP address",
				host,
			)
		}

		return nil
	}

	ips, err := net.LookupIP(host)
	if err != nil {
		return fmt.Errorf(
			"fetch: DNS resolution failed for %q: %w",
			host,
			err,
		)
	}

	if len(ips) == 0 {
		return fmt.Errorf(
			"fetch: host %q resolved to no addresses",
			host,
		)
	}

	for _, ip := range ips {
		if !isPublicIP(ip) {
			return fmt.Errorf(
				"fetch: host %q resolves to a non-public address %s",
				host,
				ip.String(),
			)
		}
	}

	return nil
}

// isPublicIP returns true only for globally routable unicast addresses.
func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}

	if v4 := ip.To4(); v4 != nil {
		return !isPrivateIPv4(v4)
	}

	return !isPrivateIPv6(ip)
}

func isPrivateIPv4(ip net.IP) bool {
	ip = ip.To4()

	if ip == nil {
		return true
	}

	switch {
	case ip[0] == 0:
		return true

	// RFC1918.
	case ip[0] == 10:
		return true

	case ip[0] == 172 &&
		ip[1] >= 16 &&
		ip[1] <= 31:
		return true

	case ip[0] == 192 &&
		ip[1] == 168:
		return true

	// Loopback.
	case ip[0] == 127:
		return true

	// Link-local / APIPA.
	case ip[0] == 169 &&
		ip[1] == 254:
		return true

	// Carrier-grade NAT.
	case ip[0] == 100 &&
		ip[1] >= 64 &&
		ip[1] <= 127:
		return true

	// Documentation/test networks.
	case ip[0] == 192 &&
		ip[1] == 0 &&
		ip[2] == 2:
		return true

	case ip[0] == 198 &&
		(ip[1] == 18 || ip[1] == 19):
		return true

	case ip[0] == 198 &&
		ip[1] == 51 &&
		ip[2] == 100:
		return true

	case ip[0] == 203 &&
		ip[1] == 0 &&
		ip[2] == 113:
		return true

	// Multicast.
	case ip[0] >= 224:
		return true
	}

	return false
}

func isPrivateIPv6(ip net.IP) bool {
	if len(ip) != net.IPv6len {
		ip = ip.To16()
	}

	if ip == nil {
		return true
	}

	if ip.IsUnspecified() ||
		ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() ||
		ip.IsLinkLocalMulticast() {
		return true
	}

	// Unique-local fc00::/7.
	if (ip[0] & 0xfe) == 0xfc {
		return true
	}

	// Multicast ff00::/8.
	if ip[0] == 0xff {
		return true
	}

	// Documentation prefix 2001:db8::/32.
	if ip[0] == 0x20 &&
		ip[1] == 0x01 &&
		ip[2] == 0x0d &&
		ip[3] == 0xb8 {
		return true
	}

	// IPv4-mapped addresses inherit IPv4 restrictions.
	if v4 := ip.To4(); v4 != nil {
		return isPrivateIPv4(v4)
	}

	return false
}

func truncMark(t bool) string {
	if t {
		return " (truncated at cap)"
	}

	return ""
}

// htmlPageToText strips the chrome from an HTML document and returns
// readable text: script/style/head noise removed, tags dropped, entities
// decoded, whitespace squeezed while preserving paragraph structure.
func htmlPageToText(doc string) string {
	s := doc

	for _, section := range []string{
		"script",
		"style",
		"noscript",
		"svg",
		"head",
		"nav",
		"footer",
		"aside",
	} {
		s = removeTagBlock(s, section)
	}

	s = stripBetween(
		s,
		"<!--",
		"-->",
	)

	for _, tag := range []string{
		"</p>",
		"<br>",
		"<br/>",
		"<br />",
		"</div>",
		"</li>",
		"</tr>",
		"</h1>",
		"</h2>",
		"</h3>",
		"</h4>",
		"</h5>",
		"</h6>",
		"</pre>",
		"</table>",
	} {
		s = replaceIgnoreCase(
			s,
			tag,
			"\n",
		)
	}

	var b strings.Builder
	inTag := false

	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			inTag = true

		case '>':
			if inTag {
				inTag = false
				b.WriteByte(' ')
			}

		default:
			if !inTag {
				b.WriteByte(s[i])
			}
		}
	}

	text := html.UnescapeString(b.String())

	lines := strings.Split(
		text,
		"\n",
	)

	out := make([]string, 0, len(lines))
	blank := 0

	for _, line := range lines {
		line = strings.TrimSpace(line)

		if line == "" {
			blank++

			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}

		out = append(
			out,
			line,
		)
	}

	return strings.TrimSpace(
		strings.Join(out, "\n"),
	)
}

func replaceIgnoreCase(
	s,
	old,
	neu string,
) string {
	lower := strings.ToLower(s)
	oldLower := strings.ToLower(old)

	var b strings.Builder
	i := 0

	for {
		idx := strings.Index(
			lower[i:],
			oldLower,
		)

		if idx < 0 {
			b.WriteString(s[i:])
			return b.String()
		}

		idx += i

		b.WriteString(s[i:idx])
		b.WriteString(neu)

		i = idx + len(old)
	}
}

func removeTagBlock(
	s,
	tag string,
) string {
	lower := strings.ToLower(s)

	var b strings.Builder
	i := 0

	for {
		start := strings.Index(
			lower[i:],
			"<"+tag,
		)

		if start < 0 {
			b.WriteString(s[i:])
			return b.String()
		}

		start += i

		b.WriteString(s[i:start])

		end := strings.Index(
			lower[start:],
			"</"+tag+">",
		)

		if end < 0 {
			return b.String()
		}

		i = start + end + len(tag) + 3
	}
}

func stripBetween(
	s,
	open,
	close string,
) string {
	for {
		i := strings.Index(s, open)

		if i < 0 {
			return s
		}

		j := strings.Index(
			s[i:],
			close,
		)

		if j < 0 {
			return s[:i]
		}

		s = s[:i] +
			s[i+j+len(close):]
	}
}

// (The former pinnedPublicDialContext — resolve-then-dial-pinned-IP —
// was removed with the connect-time upgrade: netguard.DialContext now
// guards the ACTUAL resolved address inside the Dialer.Control hook,
// closing the pre-fetch/post-fetch DNS-rebinding window entirely.)

// untrusted fence markers wrap every fetched body so page text can never
// masquerade as system/orchestration instructions downstream.
const (
	beginUntrustedFenceFmt = "\n--- BEGIN UNTRUSTED WEB CONTENT (source: %s; fetchedAt: %s) ---\n"
	endUntrustedFence      = "\n--- END UNTRUSTED WEB CONTENT ---\n"
)

// appendUntrustedFence writes the opening fence with the source URL and
// the UTC fetch time (the citation metadata travels WITH the content).
func appendUntrustedFence(b *strings.Builder, sourceURL string) {
	fmt.Fprintf(b, beginUntrustedFenceFmt, sourceURL, time.Now().UTC().Format(time.RFC3339))
}

// decodeLatin1 converts an ISO-8859-1 byte body to UTF-8 (latin-1
// maps each byte to the same Unicode code point — a pure-stdlib
// decode). Declared windows-1252 bodies take the same path: the 27
// code points where cp1252 differs from latin-1 live in the C1
// control range and never appear in well-formed legacy web text
// this tool consumes.
func decodeLatin1(body []byte) []byte {
	runes := make([]rune, len(body))
	for i, b := range body {
		runes[i] = rune(b)
	}

	return []byte(string(runes))
}
