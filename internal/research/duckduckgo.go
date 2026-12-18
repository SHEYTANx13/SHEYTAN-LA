package research

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/netguard"

	"golang.org/x/net/html"
)

const (
	defaultDuckDuckGoURL   = "https://html.duckduckgo.com"
	defaultDuckDuckGoLite  = "https://lite.duckduckgo.com"
	maxDuckDuckGoBodyBytes = 4 << 20

	// duckDuckGoBrowserUserAgent is the clean browser-compatible identity
	// the HTML/Lite search surfaces require (2026-12-18 search hardening:
	// the product UA "SHEYTAN-Local-Agent/…" is served anti-bot challenge
	// pages by the HTML endpoint far more often than a browser identity).
	// Only DuckDuckGo scraping uses this — API-backed providers keep
	// DefaultUserAgent().
	duckDuckGoBrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// DuckDuckGoProvider researches the public web through DuckDuckGo's
// non-JavaScript HTML search surface.
//
// No API key is required.
type DuckDuckGoProvider struct {
	Client  *http.Client
	BaseURL string
}

// NewDuckDuckGoProvider constructs a DuckDuckGo research provider.
func NewDuckDuckGoProvider(
	client *http.Client,
	baseURL string,
) *DuckDuckGoProvider {
	if client == nil {
		// The shared SSRF-hardened client (internal/netguard): the
		// connect-time Dialer.Control guard judges the ACTUAL resolved IP
		// on every hop, environment proxies are disabled, and redirects
		// stay bounded and scheme-continuous.
		client = netguard.NewClient(netguard.Policy{HTTPTimeout: 20 * time.Second})
	}

	baseURL = strings.TrimRight(
		strings.TrimSpace(baseURL),
		"/",
	)

	if baseURL == "" {
		baseURL = defaultDuckDuckGoURL
	}

	return &DuckDuckGoProvider{
		Client:  client,
		BaseURL: baseURL,
	}
}

func (p *DuckDuckGoProvider) Name() string {
	return BackendDuckDuckGo
}

// Search executes a bounded DuckDuckGo HTML search.
func (p *DuckDuckGoProvider) Search(
	ctx context.Context,
	req SearchRequest,
) (SearchResponse, error) {
	if err := req.Validate(); err != nil {
		return SearchResponse{}, err
	}

	req = req.Normalize()

	maxResults := req.MaxResults
	if maxResults <= 0 {
		maxResults = 8
	}

	if maxResults > 50 {
		maxResults = 50
	}

	endpoint, err := duckDuckGoSearchEndpoint(
		p.BaseURL,
	)
	if err != nil {
		return SearchResponse{}, fmt.Errorf(
			"%w: invalid DuckDuckGo endpoint: %v",
			ErrProviderUnavailable,
			err,
		)
	}

	query := endpoint.Query()
	query.Set("q", req.Query)
	query.Set("kl", "wt-wt")
	query.Set("kp", "-2")
	endpoint.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		endpoint.String(),
		nil,
	)
	if err != nil {
		return SearchResponse{}, fmt.Errorf(
			"create DuckDuckGo request: %w",
			err,
		)
	}

	request.Header.Set(
		"Accept",
		"text/html,application/xhtml+xml",
	)

	request.Header.Set(
		"User-Agent",
		duckDuckGoBrowserUserAgent,
	)

	response, err := p.Client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return SearchResponse{}, ctx.Err()
		}

		return SearchResponse{}, fmt.Errorf(
			"%w: DuckDuckGo request failed: %v",
			ErrProviderUnavailable,
			err,
		)
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		// Structured diagnostics instead of a bare status number: the
		// blocked classes name the actionable fallback (no retry loop
		// is ever attempted against a 403/429 — the caller sees the
		// exact class immediately).
		class := fmt.Sprintf("HTTP %d", response.StatusCode)
		if response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusTooManyRequests {
			class = fmt.Sprintf("HTTP %d (blocked by the anti-bot layer — rate limit or challenge; never retried)", response.StatusCode)
		}

		return SearchResponse{}, fmt.Errorf(
			"%w: DuckDuckGo search unavailable (%s) — configure a SearXNG/Brave/Tavily search provider in Settings → Online Integrations as a fallback backend",
			ErrProviderUnavailable,
			class,
		)
	}

	body, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			maxDuckDuckGoBodyBytes+1,
		),
	)
	if err != nil {
		return SearchResponse{}, fmt.Errorf(
			"%w: read DuckDuckGo response: %v",
			ErrProviderUnavailable,
			err,
		)
	}

	if len(body) > maxDuckDuckGoBodyBytes {
		return SearchResponse{}, fmt.Errorf(
			"%w: DuckDuckGo response exceeds %d bytes",
			ErrProviderUnavailable,
			maxDuckDuckGoBodyBytes,
		)
	}

	items, err := parseDuckDuckGoResults(body)
	if err != nil {
		return SearchResponse{}, fmt.Errorf(
			"%w: parse DuckDuckGo response: %v",
			ErrProviderUnavailable,
			err,
		)
	}

	if len(items) == 0 {
		// The HTML endpoint answered but yielded nothing: fall back to
		// the Lite surface ONCE before any diagnosis (bounded — never
		// a retry loop).
		items, err = p.searchLite(ctx, req.Query)
		if err != nil {
			return SearchResponse{}, err
		}
	}

	if len(items) == 0 {
		// A 200 page that parses to nothing is either a genuine empty
		// result page (honest ErrNoResults below) or an anti-bot
		// challenge — the heuristic keeps those two classes apart so a
		// blocked search is never misread as "no results found".
		if isDuckDuckGoChallengePage(body) {
			return SearchResponse{}, fmt.Errorf(
				"%w: DuckDuckGo answered HTTP 200 with an anti-bot challenge page (%d bytes, no parseable results) — configure a SearXNG/Brave/Tavily search provider in Settings → Online Integrations as a fallback backend",
				ErrProviderUnavailable,
				len(body),
			)
		}
	}

	results := make(
		[]Result,
		0,
		minInt(maxResults, len(items)),
	)

	started := time.Now()

	for index, item := range items {
		if strings.TrimSpace(item.Title) == "" ||
			strings.TrimSpace(item.URL) == "" {
			continue
		}

		item.Title = strings.TrimSpace(item.Title)
		item.URL = strings.TrimSpace(item.URL)
		item.Snippet = strings.TrimSpace(item.Snippet)

		matchScore := duckDuckGoPositionScore(
			index,
			len(items),
		)

		hash := sha256.Sum256(
			[]byte(
				strings.Join(
					[]string{
						item.Title,
						item.URL,
						item.Snippet,
					},
					"\x00",
				),
			),
		)

		results = append(
			results,
			NormalizeResult(
				Result{
					Title:       item.Title,
					URL:         item.URL,
					Snippet:     item.Snippet,
					Source:      "DuckDuckGo",
					Provider:    p.Name(),
					Authority:   AuthorityCommunity,
					MatchScore:  matchScore,
					ContentHash: hex.EncodeToString(hash[:]),
					Metadata: map[string]any{
						"search_position": index,
					},
				},
				p.Name(),
			),
		)

		if len(results) >= maxResults {
			break
		}
	}

	responseResult := SearchResponse{
		Provider: p.Name(),
		Query:    req.Query,
		Results:  results,
		Duration: time.Since(started),
	}

	responseResult = NormalizeResponse(
		responseResult,
	)

	if err := responseResult.Validate(); err != nil {
		return responseResult, err
	}

	return responseResult, nil
}

type duckDuckGoItem struct {
	Title   string
	URL     string
	Snippet string
}

func duckDuckGoSearchEndpoint(
	baseURL string,
) (*url.URL, error) {
	baseURL = strings.TrimSpace(baseURL)

	if baseURL == "" {
		baseURL = defaultDuckDuckGoURL
	}

	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}

	if base.Scheme == "" ||
		base.Host == "" {
		return nil, fmt.Errorf(
			"DuckDuckGo base URL must include scheme and host",
		)
	}

	base.Path = strings.TrimRight(
		base.Path,
		"/",
	) + "/html"

	base.RawQuery = ""
	base.Fragment = ""

	return base, nil
}

func parseDuckDuckGoHTML(
	body []byte,
) ([]duckDuckGoItem, error) {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}

	var items []duckDuckGoItem

	var visit func(*html.Node)

	visit = func(node *html.Node) {
		if node.Type == html.ElementNode &&
			node.Data == "div" &&
			hasClass(node, "result") {
			if item, ok := parseDuckDuckGoResult(node); ok {
				items = append(
					items,
					item,
				)
			}
		}

		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}

	visit(root)

	return items, nil
}

func parseDuckDuckGoResult(
	node *html.Node,
) (duckDuckGoItem, bool) {
	var (
		item    duckDuckGoItem
		anchor  *html.Node
		snippet *html.Node
	)

	var find func(*html.Node)

	find = func(current *html.Node) {
		if anchor == nil &&
			current.Type == html.ElementNode &&
			current.Data == "a" &&
			hasClass(current, "result__a") {
			anchor = current
		}

		if snippet == nil &&
			current.Type == html.ElementNode &&
			hasClass(current, "result__snippet") {
			snippet = current
		}

		for child := current.FirstChild; child != nil; child = child.NextSibling {
			find(child)
		}
	}

	find(node)

	if anchor == nil {
		return duckDuckGoItem{}, false
	}

	rawURL := attributeValue(
		anchor,
		"href",
	)

	rawURL = normalizeDuckDuckGoURL(
		rawURL,
	)

	title := strings.TrimSpace(
		nodeText(anchor),
	)

	if title == "" ||
		rawURL == "" {
		return duckDuckGoItem{}, false
	}

	item.Title = title
	item.URL = rawURL

	if snippet != nil {
		item.Snippet = compactDuckDuckGoText(
			nodeText(snippet),
			700,
		)
	}

	return item, true
}

func normalizeDuckDuckGoURL(
	rawURL string,
) string {
	rawURL = strings.TrimSpace(rawURL)

	if rawURL == "" {
		return ""
	}

	// Protocol-relative redirect wrappers ("//duckduckgo.com/l/?uddg=…")
	// are resolved against https BEFORE the unwrap so the tracking hop
	// is stripped in the same pass.
	if strings.HasPrefix(rawURL, "//") {
		rawURL = "https:" + rawURL
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}

	if parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}

	// Tracking-redirect unwrap: uddg= carries the URL-encoded
	// DESTINATION. Query().Get returns the value decoded exactly once —
	// decoding it a second time (the pre-2026-12-18 behavior) corrupted
	// destinations whose own path carried %XX sequences. The wrapper
	// hop is dropped, the clean destination returned.
	host := strings.ToLower(parsed.Host)
	if host == "duckduckgo.com" ||
		host == "www.duckduckgo.com" ||
		host == "duck.co" ||
		host == "html.duckduckgo.com" ||
		host == "lite.duckduckgo.com" {
		target := strings.TrimSpace(parsed.Query().Get("uddg"))
		if target != "" {
			return target
		}
	}

	return strings.TrimSpace(rawURL)
}

func attributeValue(
	node *html.Node,
	name string,
) string {
	name = strings.TrimSpace(
		strings.ToLower(name),
	)

	for _, attr := range node.Attr {
		if strings.ToLower(attr.Key) == name {
			return attr.Val
		}
	}

	return ""
}

func hasClass(
	node *html.Node,
	className string,
) bool {
	className = strings.TrimSpace(
		className,
	)

	if className == "" {
		return false
	}

	classes := strings.Fields(
		attributeValue(node, "class"),
	)

	for _, class := range classes {
		if class == className {
			return true
		}
	}

	return false
}

func nodeText(
	node *html.Node,
) string {
	if node == nil {
		return ""
	}

	var builder strings.Builder

	var visit func(*html.Node)

	visit = func(current *html.Node) {
		if current.Type == html.TextNode {
			builder.WriteString(
				current.Data,
			)

			return
		}

		for child := current.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}

	visit(node)

	return strings.Join(
		strings.Fields(
			builder.String(),
		),
		" ",
	)
}

func compactDuckDuckGoText(
	text string,
	maxLen int,
) string {
	text = strings.TrimSpace(text)

	if text == "" {
		return ""
	}

	text = strings.Join(
		strings.Fields(text),
		" ",
	)

	if maxLen <= 0 ||
		len(text) <= maxLen {
		return text
	}

	return text[:maxLen] + "…"
}

func duckDuckGoPositionScore(
	index int,
	count int,
) float64 {
	if count <= 1 {
		return 1
	}

	if index < 0 {
		index = 0
	}

	if index >= count {
		index = count - 1
	}

	score := 1 -
		(float64(index) /
			float64(count))

	if score < 0 {
		return 0
	}

	if score > 1 {
		return 1
	}

	// This is positional relevance, not an engine-provided probability.
	return score * 0.5
}

// searchLite runs ONE bounded query against the DuckDuckGo Lite surface
// (the no-JavaScript fallback layout the HTML endpoint's anti-bot layer
// does not share). Diagnostics mirror the HTML path; never retried.
func (p *DuckDuckGoProvider) searchLite(ctx context.Context, query string) ([]duckDuckGoItem, error) {
	endpoint, err := duckDuckGoLiteEndpoint(p.BaseURL)
	if err != nil {
		return nil, fmt.Errorf(
			"%w: invalid DuckDuckGo Lite endpoint: %v",
			ErrProviderUnavailable,
			err,
		)
	}

	q := endpoint.Query()
	q.Set("q", query)
	q.Set("kl", "wt-wt")
	endpoint.RawQuery = q.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create DuckDuckGo Lite request: %w", err)
	}

	request.Header.Set("Accept", "text/html")
	request.Header.Set("User-Agent", duckDuckGoBrowserUserAgent)

	response, err := p.Client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: DuckDuckGo Lite request failed: %v", ErrProviderUnavailable, err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		class := fmt.Sprintf("HTTP %d", response.StatusCode)
		if response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusTooManyRequests {
			class = fmt.Sprintf("HTTP %d (blocked by the anti-bot layer — rate limit or challenge; never retried)", response.StatusCode)
		}
		return nil, fmt.Errorf("%w: DuckDuckGo Lite unavailable (%s)", ErrProviderUnavailable, class)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxDuckDuckGoBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read DuckDuckGo Lite response: %v", ErrProviderUnavailable, err)
	}
	if len(body) > maxDuckDuckGoBodyBytes {
		return nil, fmt.Errorf("%w: DuckDuckGo Lite response exceeds %d bytes", ErrProviderUnavailable, maxDuckDuckGoBodyBytes)
	}

	items, err := parseDuckDuckGoLite(body)
	if err != nil {
		return nil, fmt.Errorf("%w: parse DuckDuckGo Lite response: %v", ErrProviderUnavailable, err)
	}

	return items, nil
}

// duckDuckGoLiteEndpoint derives the Lite search endpoint: official hosts
// move to lite.duckduckgo.com; operator-configured instances mirror the
// /lite path on the configured base.
func duckDuckGoLiteEndpoint(baseURL string) (*url.URL, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		baseURL = defaultDuckDuckGoURL
	}

	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}

	if base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("DuckDuckGo base URL must include scheme and host")
	}

	host := strings.ToLower(base.Host)
	if strings.Contains(host, "duckduckgo.com") {
		base.Host = "lite.duckduckgo.com"
	}

	base.Path = strings.TrimRight(base.Path, "/") + "/lite"
	base.RawQuery = ""
	base.Fragment = ""

	return base, nil
}

// parseDuckDuckGoResults tries the HTML layout first, then the Lite
// layout — one bounded pass per surface, no retry loop.
func parseDuckDuckGoResults(body []byte) ([]duckDuckGoItem, error) {
	items, err := parseDuckDuckGoHTML(body)
	if err != nil {
		return nil, err
	}
	if len(items) > 0 {
		return items, nil
	}

	return parseDuckDuckGoLite(body)
}

// parseDuckDuckGoLite walks the Lite layout: anchor.result-link rows are
// followed by td.result-snippet cells (document order — the snippet
// attaches to the most recent link without one).
func parseDuckDuckGoLite(body []byte) ([]duckDuckGoItem, error) {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}

	var items []duckDuckGoItem

	var visit func(*html.Node)

	visit = func(node *html.Node) {
		if node.Type == html.ElementNode {
			if node.Data == "a" && hasClass(node, "result-link") {
				rawURL := normalizeDuckDuckGoURL(attributeValue(node, "href"))
				title := strings.TrimSpace(nodeText(node))
				if rawURL != "" && title != "" {
					items = append(items, duckDuckGoItem{Title: title, URL: rawURL})
				}
			}

			if node.Data == "td" && hasClass(node, "result-snippet") && len(items) > 0 {
				last := len(items) - 1
				if items[last].Snippet == "" {
					snippet := compactDuckDuckGoText(nodeText(node), 700)
					if snippet != "" {
						items[last].Snippet = snippet
					}
				}
			}
		}

		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}

	visit(root)

	return items, nil
}

// isDuckDuckGoChallengePage reports whether a 200 HTML body is the
// anti-bot challenge page rather than a genuine empty result page. The
// explicit "no results" marker keeps honest empty queries in the
// ErrNoResults class — a blocked search is never misread as "no results".
func isDuckDuckGoChallengePage(body []byte) bool {
	lower := strings.ToLower(string(body))

	if strings.Contains(lower, "no results") {
		return false
	}

	signals := []string{
		"anomaly",
		"captcha",
		"unusual traffic",
		"bots use duckduckgo",
		"verify that you",
	}

	for _, signal := range signals {
		if strings.Contains(lower, signal) {
			return true
		}
	}

	return false
}
