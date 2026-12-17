package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// valueText mirrors the retired generator's value_text().
func valueText(v interface{}) string {
	if v == nil {
		return "(not provided)"
	}
	switch x := v.(type) {
	case map[string]interface{}:
		return pyJSONDumpCompact(x)
	case []interface{}:
		return pyJSONDumpCompact(x)
	default:
		text := strings.TrimSpace(pyStr(x))
		if text == "" {
			return "(not provided)"
		}
		return text
	}
}

// pySplitLines splits like Python str.splitlines.
func pySplitLines(s string) []string {
	if s == "" {
		return nil
	}
	isBoundary := func(r rune) bool {
		switch r {
		case '\n', '\r', '\v', '\f', 0x85, 0x2028, 0x2029:
			return true
		}
		return false
	}
	var lines []string
	start := 0
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if isBoundary(r) {
			end := i + size
			if r == '\r' && end < len(s) && s[end] == '\n' {
				end++
			}
			lines = append(lines, s[start:i])
			start = end
			i = end
			continue
		}
		i += size
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

// addField mirrors the retired generator's add_field().
func addField(lines []string, label string, value interface{}) []string {
	text := valueText(value)
	items := pySplitLines(text)
	if len(items) == 0 {
		items = []string{"(not provided)"}
	}
	lines = append(lines, label+":")
	for _, item := range items {
		lines = append(lines, "  "+item)
	}
	return lines
}

// canonicalJSON is the deep-equality proxy for duplicate detection
// (json.Marshal sorts object keys, so equal records marshal identically).
func canonicalJSON(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		// Unreachable for UseNumber-decoded JSON; fail closed by making
		// the record never equal another.
		return fmt.Sprintf("<unmarshalable:%p>", v)
	}
	return string(b)
}

// lineRangeOf formats one location's line range like the generator.
func lineRangeOf(start, end interface{}) string {
	if start == nil {
		return "(not provided)"
	}
	s := pyStr(start)
	if end == nil || pyStr(end) == s {
		return s
	}
	return s + "-" + pyStr(end)
}

// run executes the CLI contract; env is injected for testability.
func run(args []string, env func(string) string, stdout, stderr io.Writer) int {
	if len(args) != 2 {
		fmt.Fprintln(stderr, "usage: codeqlalertreport <pages.json> <report.txt>")
		return 1
	}
	sourcePath, destPath := args[0], args[1]

	fail := func(msg string) int {
		fmt.Fprintln(stderr, msg)
		return 1
	}

	raw, err := os.ReadFile(sourcePath)
	if err != nil {
		return fail(fmt.Sprintf("Could not read paginated CodeQL API response: %v", err))
	}
	var decoded interface{}
	dec := json.NewDecoder(strings.NewReader(replaceInvalidUTF8(raw)))
	dec.UseNumber()
	if err := dec.Decode(&decoded); err != nil {
		return fail(fmt.Sprintf("Could not parse paginated CodeQL API response: %v", err))
	}
	// Python json.loads succeeds on ANY valid JSON; the page-ARRAY shape
	// check happens separately (a top-level object is a SHAPE error, not
	// a parse error — pinned by the failure-contract test).
	pages, ok := decoded.([]interface{})
	if !ok {
		return fail("Unexpected CodeQL API pagination shape: expected a page array")
	}

	// Deduplicate with the retired generator's contract: identical
	// records collapse, conflicting records fail closed.
	var alerts []map[string]interface{}
	seenByNumber := make(map[string]map[string]interface{})
	duplicateRecords := 0
	for pageIdx, page := range pages {
		pageNumber := pageIdx + 1
		if page == nil {
			continue
		}
		pageAlerts, ok := page.([]interface{})
		if !ok {
			return fail(fmt.Sprintf("Unexpected response for API page %d: expected an array", pageNumber))
		}
		for _, item := range pageAlerts {
			alert, ok := item.(map[string]interface{})
			if !ok {
				return fail(fmt.Sprintf("At least one returned alert on page %d has no valid numeric alert number", pageNumber))
			}
			num, ok := alert["number"]
			if !ok || num == nil || !isIntNumber(num) {
				return fail(fmt.Sprintf("At least one returned alert on page %d has no valid numeric alert number", pageNumber))
			}
			key := num.(json.Number).String()
			previous, seen := seenByNumber[key]
			if !seen {
				seenByNumber[key] = alert
				alerts = append(alerts, alert)
			} else if canonicalJSON(previous) == canonicalJSON(alert) {
				duplicateRecords++
			} else {
				return fail(fmt.Sprintf("Alert #%s was returned with conflicting data across pages; refusing an ambiguous report", key))
			}
		}
	}

	// Sort with the retired generator's exact key, stable.
	sort.SliceStable(alerts, func(i, j int) bool {
		return alertLess(alerts[i], alerts[j])
	})

	states := make(map[string]int)
	for _, a := range alerts {
		states[strings.ToLower(pyStr(orChain(a["state"], "unknown")))]++
	}
	var openAlerts []map[string]interface{}
	severities := make(map[string]int)
	for _, a := range alerts {
		state := strings.ToLower(pyStr(orChain(a["state"], "unknown")))
		if state != "open" {
			continue
		}
		openAlerts = append(openAlerts, a)
		rule := asDict(a["rule"])
		sev := orChain(rule["security_severity_level"], rule["severity"], "unknown")
		severities[pyStr(sev)]++
	}

	generated := time.Now().UTC().Format("2006-01-02T15:04:05+00:00")
	repo := env("GITHUB_REPOSITORY")
	if repo == "" {
		repo = "(unknown)"
	}
	ref := env("CODEQL_REPORT_REF")
	if ref == "" {
		ref = "(unknown)"
	}
	sha := env("GITHUB_SHA")
	if sha == "" {
		sha = "(unknown)"
	}
	server := env("GITHUB_SERVER_URL")
	if server == "" {
		server = "https://github.com"
	}
	runID := env("GITHUB_RUN_ID")
	if runID == "" {
		runID = "(unknown)"
	}
	// The run-URL line defaults repository and run id to EMPTY strings
	// (os.environ.get(key, "") in the retired generator) — only the
	// standalone header fields carry "(unknown)".
	runURL := server + "/" + env("GITHUB_REPOSITORY") + "/actions/runs/" + env("GITHUB_RUN_ID")

	lines := []string{
		"SHEYTAN-LA — GITHUB CODEQL SECURITY & QUALITY ALERT REPORT",
		strings.Repeat("=", 72),
		"Repository: " + repo,
		"Analyzed ref: " + ref,
		"Workflow commit: " + sha,
		"Workflow run: " + runURL,
		"Generated UTC: " + generated,
		"CodeQL query suite: security-and-quality",
		"API filter: tool_name=CodeQL; all returned alert states (state filter omitted)",
		"Inventory scope: OPEN alerts only (owner directive 2026-11-29)",
		fmt.Sprintf("API pages received: %d", len(pages)),
		fmt.Sprintf("Total alert records: %d", len(alerts)),
		fmt.Sprintf("Open alert records (listed below): %d", len(openAlerts)),
		fmt.Sprintf("Distinct alert IDs: %d", len(seenByNumber)),
		fmt.Sprintf("Duplicate page records collapsed: %d", duplicateRecords),
		"",
		"SUMMARY BY STATE",
		"----------------",
	}
	for _, state := range []string{"open", "fixed", "dismissed", "closed"} {
		lines = append(lines, fmt.Sprintf("%s: %d", state, states[state]))
	}
	extraStates := make([]string, 0, len(states))
	for state := range states {
		if _, known := stateOrder[state]; !known {
			extraStates = append(extraStates, state)
		}
	}
	sort.Strings(extraStates)
	for _, state := range extraStates {
		lines = append(lines, fmt.Sprintf("%s: %d", state, states[state]))
	}

	lines = append(lines, "", "SUMMARY BY SEVERITY", "-------------------")
	sevKeys := make([]string, 0, len(severities))
	for sev := range severities {
		sevKeys = append(sevKeys, sev)
	}
	sort.Slice(sevKeys, func(i, j int) bool {
		oi, oj := mapOr(severityOrder, strings.ToLower(sevKeys[i]), 8), mapOr(severityOrder, strings.ToLower(sevKeys[j]), 8)
		if oi != oj {
			return oi < oj
		}
		return sevKeys[i] < sevKeys[j]
	})
	for _, sev := range sevKeys {
		lines = append(lines, fmt.Sprintf("%s: %d", sev, severities[sev]))
	}

	lines = append(lines,
		"",
		"ALERT INVENTORY (OPEN ISSUES ONLY)",
		"===================================",
		"Each OPEN GitHub CodeQL alert is listed once. Distinct alert IDs are preserved.",
		"Fixed/dismissed/closed alerts are NOT listed here; their counts appear",
		"in SUMMARY BY STATE only (owner directive 2026-11-29).",
		"")

	for _, alert := range openAlerts {
		rule := asDict(alert["rule"])
		instance := asDict(alert["most_recent_instance"])
		location := asDict(instance["location"])
		message := asDict(instance["message"])
		tool := asDict(alert["tool"])
		lineRange := lineRangeOf(location["start_line"], location["end_line"])

		lines = append(lines,
			strings.Repeat("-", 72),
			"ALERT #"+pyStr(alert["number"]),
			strings.Repeat("-", 72),
			"State: "+valueText(alert["state"]),
			"Rule ID: "+valueText(rule["id"]),
			"Rule name: "+valueText(rule["name"]),
			"Severity: "+valueText(rule["severity"]),
			"Security severity: "+valueText(rule["security_severity_level"]),
			"Tool: "+valueText(tool["name"]),
			"Tool version: "+valueText(tool["version"]),
			"Location: "+valueText(location["path"])+":"+lineRange,
			"Columns: "+valueText(location["start_column"])+"-"+valueText(location["end_column"]),
			"Classifications: "+valueText(instance["classifications"]),
			"Instance ref: "+valueText(instance["ref"]),
			"Instance commit: "+valueText(instance["commit_sha"]),
			"Analysis category: "+valueText(instance["category"]),
			"Created: "+valueText(alert["created_at"]),
			"Updated: "+valueText(alert["updated_at"]),
			"Fixed at: "+valueText(alert["fixed_at"]),
			"GitHub alert: "+valueText(orValue(alert["html_url"], alert["url"])),
		)

		lines = addField(lines, "Rule description", rule["description"])
		lines = addField(lines, "Full rule description", rule["full_description"])
		lines = addField(lines, "Finding message", orValue(message["text"], message["markdown"]))
		lines = addField(lines, "Rule tags", rule["tags"])
		lines = addField(lines, "CodeQL remediation guidance", rule["help"])
		lines = addField(lines, "CodeQL help URL", rule["help_uri"])

		related := asList(instance["related_locations"])
		lines = append(lines, "Related data-flow locations:")
		if len(related) == 0 {
			lines = append(lines, "  (none provided)")
		} else {
			for idx, item := range related {
				dict := asDict(item)
				relLocation := asDict(dict["location"])
				relMessage := asDict(dict["message"])
				relRange := "(line unavailable)"
				if relLocation["start_line"] != nil {
					relRange = lineRangeOf(relLocation["start_line"], relLocation["end_line"])
				}
				path := "(path unavailable)"
				if p, ok := relLocation["path"]; ok {
					path = pyStr(p)
				}
				lines = append(lines, fmt.Sprintf("  %d. %s:%s", idx+1, path, relRange))
				if text, ok := relMessage["text"]; ok {
					lines = append(lines, "     "+pyStr(text))
				}
			}
		}

		if alert["dismissed_reason"] != nil || alert["dismissed_comment"] != nil || alert["dismissed_by"] != nil {
			lines = append(lines, "Dismissal details:")
			lines = append(lines, "  Reason: "+valueText(alert["dismissed_reason"]))
			lines = append(lines, "  Comment: "+valueText(alert["dismissed_comment"]))
			dismissedBy := alert["dismissed_by"]
			if dict := asDict(dismissedBy); dict != nil {
				if login := dict["login"]; login != nil {
					dismissedBy = login
				} else if name := dict["name"]; name != nil {
					dismissedBy = name
				}
			}
			lines = append(lines, "  By: "+valueText(dismissedBy))
			lines = append(lines, "  At: "+valueText(alert["dismissed_at"]))
		}
		lines = append(lines, "")
	}

	if len(openAlerts) == 0 {
		lines = append(lines,
			"No OPEN CodeQL alerts were returned for this ref by GitHub's Code Scanning API.",
			"This is a valid zero-alert report, not evidence that every possible defect is absent.")
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fail(fmt.Sprintf("cannot create report directory: %v", err))
	}
	report := strings.Join(lines, "\n")
	report = strings.TrimRightFunc(report, unicode.IsSpace) + "\n"
	if err := os.WriteFile(destPath, []byte(report), 0o644); err != nil {
		return fail(fmt.Sprintf("cannot write report: %v", err))
	}
	fmt.Fprintf(stdout, "Generated %s with %d open CodeQL alerts listed (%d records fetched) from %d API page(s).\n",
		destPath, len(openAlerts), len(alerts), len(pages))
	return 0
}

// orValue returns the first non-nil value (Python's `a or b` where both
// are object lookups; falsy strings behave as in Python).
func orValue(a, b interface{}) interface{} {
	if a == nil {
		return b
	}
	if s, ok := a.(string); ok && s == "" {
		return b
	}
	return a
}

// locationStartLine extracts the sort key's start_line int with the
// retired `int(location.get("start_line") or 0)` semantics.
func locationStartLine(instance map[string]interface{}) int {
	location := asDict(instance["location"])
	v := location["start_line"]
	if v == nil {
		return 0
	}
	if b, ok := v.(bool); ok {
		if b {
			return 1 // Python int(True)
		}
		return 0
	}
	i, err := jsonInt(v)
	if err != nil {
		return 0
	}
	return i
}

// alertLess implements the retired sort_key tuple ordering.
func alertLess(a, b map[string]interface{}) bool {
	stateOf := func(alert map[string]interface{}) string {
		return strings.ToLower(valueText(alert["state"]))
	}
	severityOf := func(alert map[string]interface{}) string {
		rule := asDict(alert["rule"])
		instance := asDict(alert["most_recent_instance"])
		_ = instance
		sev := rule["security_severity_level"]
		if sev == nil {
			sev = rule["severity"]
		}
		if sev == nil {
			sev = "unknown"
		}
		return strings.ToLower(valueText(sev))
	}
	pathOf := func(alert map[string]interface{}) string {
		instance := asDict(alert["most_recent_instance"])
		location := asDict(instance["location"])
		if p, ok := location["path"]; ok && p != nil {
			if s, ok := p.(string); ok && s != "" {
				return s
			}
		}
		return ""
	}
	ruleIDOf := func(alert map[string]interface{}) string {
		rule := asDict(alert["rule"])
		if id, ok := rule["id"]; ok && id != nil {
			if s, ok := id.(string); ok && s != "" {
				return s
			}
		}
		return ""
	}
	number := func(alert map[string]interface{}) int {
		n, _ := jsonInt(alert["number"])
		return n
	}
	si, sj := stateOf(a), stateOf(b)
	if mapOr(stateOrder, si, 9) != mapOr(stateOrder, sj, 9) {
		return mapOr(stateOrder, si, 9) < mapOr(stateOrder, sj, 9)
	}
	vi, vj := severityOf(a), severityOf(b)
	if mapOr(severityOrder, vi, 8) != mapOr(severityOrder, vj, 8) {
		return mapOr(severityOrder, vi, 8) < mapOr(severityOrder, vj, 8)
	}
	pi, pj := pathOf(a), pathOf(b)
	if pi != pj {
		return pi < pj
	}
	li, lj := locationStartLine(asDict(a["most_recent_instance"])), locationStartLine(asDict(b["most_recent_instance"]))
	if li != lj {
		return li < lj
	}
	ri, rj := ruleIDOf(a), ruleIDOf(b)
	if ri != rj {
		return ri < rj
	}
	return number(a) < number(b)
}
