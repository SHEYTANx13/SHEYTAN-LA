package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// pagesJSON is the synthetic paginated Code Scanning alerts response the
// retired Python generator produced the captured golden from: two alert
// pages plus a null page, one byte-identical cross-page duplicate, one
// fixed and one dismissed record (counted but not listed).
const pagesJSON = `[
 [
  {"number": 7, "state": "open", "created_at": "2026-12-01T10:00:00Z", "updated_at": "2026-12-02T11:00:00Z",
   "html_url": "https://github.com/SHEYTANx13/SHEYTAN-LA/security/code-scanning/7",
   "rule": {"id": "go/sec-code injection", "name": "Code injection", "severity": "error", "security_severity_level": "high",
            "description": "First line of description\nSecond line of description", "full_description": "Full desc", "tags": ["security", "go"], "help": "Remediation text", "help_uri": "https://cwe.example/78"},
   "tool": {"name": "CodeQL", "version": "2.28.0"},
   "most_recent_instance": {"ref": "refs/heads/main", "commit_sha": "abc123", "category": "/language:go",
     "location": {"path": "internal/tools/exec.go", "start_line": 42, "end_line": 42, "start_column": 9, "end_column": 20},
     "message": {"text": "Unsafe command construction"},
     "classifications": ["test"], "related_locations": [
        {"location": {"path": "internal/tools/args.go", "start_line": 10, "end_line": 12}, "message": {"text": "source"}},
        {"location": {"path": "internal/tools/run.go", "start_line": 30}, "message": {}}]}},
  {"number": 12, "state": "open", "created_at": "2026-12-03T09:00:00Z", "updated_at": "2026-12-03T09:30:00Z",
   "html_url": "https://github.com/SHEYTANx13/SHEYTAN-LA/security/code-scanning/12",
   "rule": {"id": "go/unsafe-ptr", "severity": "warning", "description": "Use of unsafe pointer"},
   "tool": {"name": "CodeQL", "version": "2.28.0"},
   "most_recent_instance": {"location": {"path": "a/b.go", "start_line": 3, "end_line": 9}, "message": {"text": "msg"}}}
 ],
 [
  {"number": 7, "state": "open", "created_at": "2026-12-01T10:00:00Z", "updated_at": "2026-12-02T11:00:00Z",
   "html_url": "https://github.com/SHEYTANx13/SHEYTAN-LA/security/code-scanning/7",
   "rule": {"id": "go/sec-code injection", "name": "Code injection", "severity": "error", "security_severity_level": "high",
            "description": "First line of description\nSecond line of description", "full_description": "Full desc", "tags": ["security", "go"], "help": "Remediation text", "help_uri": "https://cwe.example/78"},
   "tool": {"name": "CodeQL", "version": "2.28.0"},
   "most_recent_instance": {"ref": "refs/heads/main", "commit_sha": "abc123", "category": "/language:go",
     "location": {"path": "internal/tools/exec.go", "start_line": 42, "end_line": 42, "start_column": 9, "end_column": 20},
     "message": {"text": "Unsafe command construction"},
     "classifications": ["test"], "related_locations": [
        {"location": {"path": "internal/tools/args.go", "start_line": 10, "end_line": 12}, "message": {"text": "source"}},
        {"location": {"path": "internal/tools/run.go", "start_line": 30}, "message": {}}]}},
  {"number": 3, "state": "fixed", "rule": {"id": "go/fixed-thing", "severity": "note"}, "most_recent_instance": {"location": {"path": "x/y.go", "start_line": 1}}},
  {"number": 5, "state": "dismissed", "dismissed_reason": "false positive", "dismissed_comment": "Reviewed", "dismissed_by": {"login": "SHEYTANx13"}, "dismissed_at": "2026-12-05T00:00:00Z",
   "rule": {"id": "go/dismissed-thing", "severity": "low"}, "most_recent_instance": {"location": {"path": "p/q.go", "start_line": 2, "end_line": 2}}}
 ],
 null
]
`

// goldenReport is the byte-exact report the RETIRED inline Python
// generator wrote for pagesJSON (captured from the extracted heredoc
// immediately before its deletion; the wall-clock Generated UTC line is
// masked in both this golden and the Go output before comparison).
const goldenReport = `SHEYTAN-LA — GITHUB CODEQL SECURITY & QUALITY ALERT REPORT
========================================================================
Repository: SHEYTANx13/SHEYTAN-LA
Analyzed ref: refs/heads/main
Workflow commit: 5a10a1551f9a49dbb7e9e48cc842041d7f823fbf
Workflow run: https://github.com/SHEYTANx13/SHEYTAN-LA/actions/runs/49977549581
Generated UTC: <MASKED>
CodeQL query suite: security-and-quality
API filter: tool_name=CodeQL; all returned alert states (state filter omitted)
Inventory scope: OPEN alerts only (owner directive 2026-11-29)
API pages received: 3
Total alert records: 4
Open alert records (listed below): 2
Distinct alert IDs: 4
Duplicate page records collapsed: 1

SUMMARY BY STATE
----------------
open: 2
fixed: 1
dismissed: 1
closed: 0

SUMMARY BY SEVERITY
-------------------
high: 1
warning: 1

ALERT INVENTORY (OPEN ISSUES ONLY)
===================================
Each OPEN GitHub CodeQL alert is listed once. Distinct alert IDs are preserved.
Fixed/dismissed/closed alerts are NOT listed here; their counts appear
in SUMMARY BY STATE only (owner directive 2026-11-29).

------------------------------------------------------------------------
ALERT #7
------------------------------------------------------------------------
State: open
Rule ID: go/sec-code injection
Rule name: Code injection
Severity: error
Security severity: high
Tool: CodeQL
Tool version: 2.28.0
Location: internal/tools/exec.go:42
Columns: 9-20
Classifications: ["test"]
Instance ref: refs/heads/main
Instance commit: abc123
Analysis category: /language:go
Created: 2026-12-01T10:00:00Z
Updated: 2026-12-02T11:00:00Z
Fixed at: (not provided)
GitHub alert: https://github.com/SHEYTANx13/SHEYTAN-LA/security/code-scanning/7
Rule description:
  First line of description
  Second line of description
Full rule description:
  Full desc
Finding message:
  Unsafe command construction
Rule tags:
  ["security", "go"]
CodeQL remediation guidance:
  Remediation text
CodeQL help URL:
  https://cwe.example/78
Related data-flow locations:
  1. internal/tools/args.go:10-12
     source
  2. internal/tools/run.go:30

------------------------------------------------------------------------
ALERT #12
------------------------------------------------------------------------
State: open
Rule ID: go/unsafe-ptr
Rule name: (not provided)
Severity: warning
Security severity: (not provided)
Tool: CodeQL
Tool version: 2.28.0
Location: a/b.go:3-9
Columns: (not provided)-(not provided)
Classifications: (not provided)
Instance ref: (not provided)
Instance commit: (not provided)
Analysis category: (not provided)
Created: 2026-12-03T09:00:00Z
Updated: 2026-12-03T09:30:00Z
Fixed at: (not provided)
GitHub alert: https://github.com/SHEYTANx13/SHEYTAN-LA/security/code-scanning/12
Rule description:
  Use of unsafe pointer
Full rule description:
  (not provided)
Finding message:
  msg
Rule tags:
  (not provided)
CodeQL remediation guidance:
  (not provided)
CodeQL help URL:
  (not provided)
Related data-flow locations:
  (none provided)`

func envForTest(repo, ref, sha, server, runID string) func(string) string {
	return func(key string) string {
		switch key {
		case "GITHUB_REPOSITORY":
			return repo
		case "CODEQL_REPORT_REF":
			return ref
		case "GITHUB_SHA":
			return sha
		case "GITHUB_SERVER_URL":
			return server
		case "GITHUB_RUN_ID":
			return runID
		}
		return ""
	}
}

func maskUTC(s string) string {
	return regexp.MustCompile("Generated UTC: .*").ReplaceAllString(s, "Generated UTC: <MASKED>")
}

func TestGoldenReportParity(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "pages.json")
	dst := filepath.Join(dir, "report.txt")
	if err := os.WriteFile(src, []byte(pagesJSON), 0o644); err != nil {
		t.Fatalf("write pages: %v", err)
	}
	env := envForTest("SHEYTANx13/SHEYTAN-LA", "refs/heads/main",
		"5a10a1551f9a49dbb7e9e48cc842041d7f823fbf", "https://github.com", "49977549581")
	var out, errOut bytes.Buffer
	code := run([]string{src, dst}, env, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errOut.String())
	}
	if got, want := strings.TrimSpace(errOut.String()), ""; got != want {
		t.Errorf("stderr = %q, want empty", got)
	}
	if want := "Generated " + dst + " with 2 open CodeQL alerts listed (4 records fetched) from 3 API page(s)."; strings.TrimSpace(out.String()) != want {
		t.Errorf("stdout = %q, want %q", out.String(), want)
	}
	written, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if got, want := strings.TrimRight(maskUTC(string(written)), "\n"), goldenReport; got != want {
		t.Fatalf("report parity broken\n--- got ---\n%s\n--- want (retired reference generator) ---\n%s", got, want)
	}
}

func writePages(t *testing.T, dir, content string) string {
	t.Helper()
	p := filepath.Join(dir, "pages.json")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write pages: %v", err)
	}
	return p
}

func TestFailureContractsFailClosed(t *testing.T) {
	dir := t.TempDir()
	env := envForTest("r", "refs/heads/main", "s", "https://github.com", "1")

	conflicting := `[
                [{"number": 7, "state": "open"}],
                [{"number": 7, "state": "fixed"}]
        ]`
	var out, errOut bytes.Buffer
	code := run([]string{writePages(t, dir, conflicting), filepath.Join(dir, "r1.txt")}, env, &out, &errOut)
	if code != 1 {
		t.Errorf("conflicting duplicate: exit = %d, want 1 (fail closed)", code)
	}
	if want := "Alert #7 was returned with conflicting data across pages; refusing an ambiguous report"; strings.TrimSpace(errOut.String()) != want {
		t.Errorf("conflicting duplicate: stderr = %q, want %q", errOut.String(), want)
	}

	notArray := `{"pages": []}`
	errOut.Reset()
	code = run([]string{writePages(t, dir, notArray), filepath.Join(dir, "r2.txt")}, env, &out, &errOut)
	if code != 1 {
		t.Errorf("non-array pages: exit = %d, want 1", code)
	}
	if want := "Unexpected CodeQL API pagination shape: expected a page array"; strings.TrimSpace(errOut.String()) != want {
		t.Errorf("non-array pages: stderr = %q, want %q", errOut.String(), want)
	}

	pageNotArray := `[[{"number": 1, "state": "open"}], {"number": 2}]`
	errOut.Reset()
	code = run([]string{writePages(t, dir, pageNotArray), filepath.Join(dir, "r3.txt")}, env, &out, &errOut)
	if code != 1 {
		t.Errorf("page not an array: exit = %d, want 1", code)
	}
	if want := "Unexpected response for API page 2: expected an array"; strings.TrimSpace(errOut.String()) != want {
		t.Errorf("page not an array: stderr = %q, want %q", errOut.String(), want)
	}

	missingNumber := `[[{"state": "open"}]]`
	errOut.Reset()
	code = run([]string{writePages(t, dir, missingNumber), filepath.Join(dir, "r4.txt")}, env, &out, &errOut)
	if code != 1 {
		t.Errorf("missing alert number: exit = %d, want 1", code)
	}
	if want := "At least one returned alert on page 1 has no valid numeric alert number"; strings.TrimSpace(errOut.String()) != want {
		t.Errorf("missing alert number: stderr = %q, want %q", errOut.String(), want)
	}

	brokenJSON := `[[{"number": 1,`
	errOut.Reset()
	code = run([]string{writePages(t, dir, brokenJSON), filepath.Join(dir, "r5.txt")}, env, &out, &errOut)
	if code != 1 {
		t.Errorf("unparseable response: exit = %d, want 1", code)
	}
	if !strings.HasPrefix(strings.TrimSpace(errOut.String()), "Could not parse paginated CodeQL API response:") {
		t.Errorf("unparseable response: stderr = %q", errOut.String())
	}
}

func TestZeroAlertReportIsValid(t *testing.T) {
	dir := t.TempDir()
	env := envForTest("r", "refs/heads/main", "s", "https://github.com", "1")
	empty := `[]`
	var out, errOut bytes.Buffer
	dst := filepath.Join(dir, "zero.txt")
	code := run([]string{writePages(t, dir, empty), dst}, env, &out, &errOut)
	if code != 0 {
		t.Fatalf("empty pages: exit = %d, want 0", code)
	}
	report, _ := os.ReadFile(dst)
	text := string(report)
	if !strings.Contains(text, "No OPEN CodeQL alerts were returned for this ref by GitHub's Code Scanning API.") {
		t.Errorf("zero-alert closing lines missing:\n%s", text)
	}
	if !strings.Contains(text, "This is a valid zero-alert report, not evidence that every possible defect is absent.") {
		t.Errorf("zero-alert honesty line missing")
	}
}

// TestJsonIntConstantBoundNarrowing pins the integer-literal conversion
// in jsonInt: the int64 parse result is narrowed to `int` under explicit
// CONSTANT bounds (math.MinInt / math.MaxInt). Negative, zero, max-bound
// and overflow inputs are all covered; the overflow class splits into
// "exceeds int64" (fails on every platform) and "fits int64 but exceeds
// a 32-bit int" (fails closed exactly where a silent wrap used to be
// possible).
func TestJsonIntConstantBoundNarrowing(t *testing.T) {
	num := func(s string) json.Number { return json.Number(s) }

	// Zero and negative values convert exactly.
	if v, err := jsonInt(num("0")); err != nil || v != 0 {
		t.Errorf(`jsonInt("0") = %d, %v; want 0, nil`, v, err)
	}
	if v, err := jsonInt(num("-42")); err != nil || v != -42 {
		t.Errorf(`jsonInt("-42") = %d, %v; want -42, nil`, v, err)
	}

	// Max-bound values: the platform int extremes convert exactly on
	// every architecture (the bounds are constants, so the narrowing
	// is provably safe there).
	if v, err := jsonInt(num(strconv.FormatInt(math.MaxInt, 10))); err != nil || v != math.MaxInt {
		t.Errorf("jsonInt(math.MaxInt literal) = %d, %v; want %d, nil", v, err, math.MaxInt)
	}
	if v, err := jsonInt(num(strconv.FormatInt(math.MinInt, 10))); err != nil || v != math.MinInt {
		t.Errorf("jsonInt(math.MinInt literal) = %d, %v; want %d, nil", v, err, math.MinInt)
	}

	// Overflow beyond int64 fails closed on every platform.
	if _, err := jsonInt(num(strconv.FormatInt(math.MaxInt, 10) + "0")); err == nil {
		t.Error("jsonInt(int64 overflow literal) = nil error; want range error")
	}
	if _, err := jsonInt(num("99999999999999999999999999")); err == nil {
		t.Error(`jsonInt("99999999999999999999999999") = nil error; want range error`)
	}

	// Fits int64 but exceeds a 32-bit int: fails closed exactly on
	// 32-bit hosts (where the old unguarded int(int64) wrapped
	// silently), succeeds on 64-bit hosts.
	v, err := jsonInt(num("4294967296"))
	if strconv.IntSize == 32 {
		if err == nil {
			t.Error("jsonInt(4294967296) on a 32-bit host = nil error; want constant-bounds error")
		}
	} else if err != nil || v != 4294967296 {
		t.Errorf(`jsonInt("4294967296") = %d, %v; want 4294967296, nil`, v, err)
	}

	// Float semantics are unchanged (Python int() truncation).
	if v, err := jsonInt(num("3.7")); err != nil || v != 3 {
		t.Errorf(`jsonInt("3.7") = %d, %v; want 3, nil`, v, err)
	}
	if v, err := jsonInt(num("-3.7")); err != nil || v != -3 {
		t.Errorf(`jsonInt("-3.7") = %d, %v; want -3, nil`, v, err)
	}
	if v, err := jsonInt(num("1e3")); err != nil || v != 1000 {
		t.Errorf(`jsonInt("1e3") = %d, %v; want 1000, nil`, v, err)
	}

	// Non-numeric garbage fails closed.
	if _, err := jsonInt("not-a-number"); err == nil {
		t.Error(`jsonInt("not-a-number") = nil error; want "not a numeric value"`)
	}
}
