// Command gobuildjsonl is the pure-Go (stdlib-only) replacement for the
// retired scripts/ci/go-build-jsonl-diagnose.py: it parses a `go build
// -json` JSONL stream and surfaces the REAL failure.
//
// Work order section 6.2 (run 44663205241 repair): the previous failure
// handler matched the FIRST metadata line of the stream instead of the
// actual build-fail event, so source locations and diagnostics
// disappeared from the job log exactly when they mattered. The Python
// tool fixed that; this Go tool preserves its exact observable behavior
// (output format, ordering, malformed-line accounting, exit-code
// contract) with zero Python on the runner:
//
//   - parses EVERY line as JSON (never regex-scans raw JSONL);
//   - collects the build-output text per package in stream order;
//   - reports each build-failed package with its FULL compiler output
//     (exact text, including `path/file.go:line:col: diagnostic` lines
//     and linker output), first failing package first;
//   - prints a concise FIRST-FAILURE summary: package, first diagnostic
//     line, and the count of failed packages;
//   - never swallows malformed lines: they are reported, not dropped.
//
// Exit code contract (parity with the Python tool): report paths exit
// ALWAYS 0 — the caller decides failure (the workflow step runs this on
// its `||` path and then exits 1 itself). Usage errors exit 2 and an
// unreadable input exits 1 (the Python tool's argparse/IO behavior);
// the workflow's `|| true` tolerated both there as well.
//
// Summary mode (--summary) prints, per stream, the number of DISTINCT
// packages that produced build events (build-output or build-fail).
// `go build -json` emits events ONLY for packages that produce output or
// fail — silent successful compiles produce no event — so this count is
// an evidence marker that the traced build ran and where its visible
// events came from, NOT a count of every compiled package. Exit code is
// always 0 in summary mode.
//
// The goldens embedded in main_test.go were captured from the retired
// Python tool on the exact same input streams before its deletion; the
// tests pin byte-identical output parity.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

// diagnosticRe is the Go compiler/linker diagnostic location line:
//
//	path/to/file.go:line:col: diagnostic
//	path/to/file.go:line: diagnostic
//
// also CGo headers: include chain lines start with '#'.
var diagnosticRe = regexp.MustCompile(`\S+\.(go|c|h|s|S):\d+(:\d+)?:\s`)

// malformedLine is one reported-not-dropped line: its 1-based stream
// position and a bounded snippet.
type malformedLine struct {
	lineno  int
	snippet string
}

// replaceInvalidUTF8 mirrors the retired Python tool's
// open(..., errors="replace"): undecodable bytes become U+FFFD so the
// snippet never crashes the report on hostile bytes.
func replaceInvalidUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size == 1 {
			sb.WriteRune(0xFFFD)
			i++
			continue
		}
		sb.WriteRune(r)
		i += size
	}
	return sb.String()
}

// pySplitLines splits like Python's str.splitlines on the relevant
// line-boundary set (\r\n, \r, \n, \v, \f, NEL, LS, PS). A trailing
// terminator does not produce a final empty element, matching
// splitlines semantics.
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
			// Fold \r\n into a single boundary.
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

// streamEntry is one yielded line: 1-based physical lineno, the raw
// (trailing-\n-stripped, UTF-8-replaced) line, the parsed JSON value and
// whether JSON parsing succeeded (a parsed NON-DICT value stays an entry;
// collect() reclassifies it as malformed, matching the retired tool).
type streamEntry struct {
	lineno int
	raw    string
	event  interface{}
	parsed bool
}

// readStream yields every non-skipped line of the stream (1-based PHYSICAL
// linenos — enumerate() counts skipped/empty lines too, as the streamB
// golden pins), mirroring read_stream(): universal-newline iteration,
// trailing \n stripped, empty/whitespace-only lines skipped, JSON
// failures yielded as unparsed entries (never dropped).
func readStream(path string) ([]streamEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text := replaceInvalidUTF8(raw)
	var entries []streamEntry
	for idx, line := range pySplitLines(text) {
		line = strings.TrimRight(line, "\n")
		if strings.TrimSpace(line) == "" {
			continue
		}
		entry := streamEntry{lineno: idx + 1, raw: line}
		var event interface{}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			entries = append(entries, entry)
			continue
		}
		entry.event = event
		entry.parsed = true
		entries = append(entries, entry)
	}
	return entries, nil
}

// truthy mirrors Python truthiness for JSON scalar values: nil, "", 0,
// 0.0 and false are falsy.
func truthy(v interface{}) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case float64:
		return x != 0
	case json.Number:
		return x.String() != "0"
	default:
		return true
	}
}

// importPathOf extracts the event's ImportPath the way the retired tool
// did: `event.get("ImportPath") or "<unknown>"` — missing, nil, empty
// or otherwise falsy values all become the "<unknown>" package.
func importPathOf(event map[string]interface{}) string {
	if v, ok := event["ImportPath"]; ok && truthy(v) {
		return fmt.Sprintf("%v", v)
	}
	return "<unknown>"
}

// boundedSnippet mirrors raw[:200] — a 200-CHARACTER (not byte) bound
// so multi-byte runes are never split mid-sequence.
func boundedSnippet(raw string) string {
	if utf8.RuneCountInString(raw) <= 200 {
		return raw
	}
	runes := []rune(raw)
	return string(runes[:200])
}

// collect returns the ordered failed packages, the build-output text per
// package and the malformed lines of one stream. Malformed = JSON parse
// failures AND parsed-but-non-dict values, in stream order, exactly as
// the retired tool's collect() accounted them.
func collect(path string) ([]string, map[string][]string, []malformedLine, error) {
	entries, err := readStream(path)
	if err != nil {
		return nil, nil, nil, err
	}
	outputList := make(map[string][]string)
	var failedOrder []string
	failedSet := make(map[string]bool)
	var malformed []malformedLine
	for _, entry := range entries {
		dict, ok := entry.event.(map[string]interface{})
		if !entry.parsed || !ok {
			malformed = append(malformed, malformedLine{lineno: entry.lineno, snippet: boundedSnippet(entry.raw)})
			continue
		}
		pkg := importPathOf(dict)
		action, _ := dict["Action"].(string)
		switch action {
		case "build-output":
			out, _ := dict["Output"].(string)
			outputList[pkg] = append(outputList[pkg], out)
		case "build-fail":
			if !failedSet[pkg] {
				failedSet[pkg] = true
				failedOrder = append(failedOrder, pkg)
			}
		}
	}
	return failedOrder, outputList, malformed, nil
}

// firstDiagnostic returns the first line carrying a source location,
// else the first non-# line, else the honest no-output marker.
func firstDiagnostic(text string) string {
	for _, line := range pySplitLines(text) {
		if diagnosticRe.MatchString(line) {
			return line
		}
	}
	for _, line := range pySplitLines(text) {
		s := strings.TrimSpace(line)
		if s != "" && !strings.HasPrefix(s, "#") {
			return s
		}
	}
	return "(no compiler output captured)"
}

// reportFailures writes the failure report for every stream, in order,
// to w and reports whether EVERY stream was readable (the retired tool
// crashed with exit 1 on unreadable inputs). Mirrors report_failures().
func reportFailures(paths []string, w io.Writer) bool {
	allReadable := true
	anyFail := false
	for _, path := range paths {
		failedOrder, outputs, malformed, err := collect(path)
		fmt.Fprintf(w, "=== go build -json stream: %s\n", path)
		if err != nil {
			// The retired tool crashed on unreadable inputs (traceback,
			// exit 1); the reason still reaches the log here and run()
			// applies the exit-1 contract.
			fmt.Fprintf(w, "  unreadable stream: %v\n", err)
			allReadable = false
			anyFail = true
			continue
		}
		if len(malformed) > 0 {
			fmt.Fprintf(w, "  non-JSON lines (reported, never dropped): %d\n", len(malformed))
			for i, m := range malformed {
				if i >= 5 {
					break
				}
				fmt.Fprintf(w, "    line %d: %s\n", m.lineno, m.snippet)
			}
		}
		if len(failedOrder) == 0 {
			fmt.Fprintln(w, "  no build-fail events in this stream")
			continue
		}
		anyFail = true
		fmt.Fprintf(w, "  build-failed packages: %d\n", len(failedOrder))
		for _, pkg := range failedOrder {
			text := strings.Join(outputs[pkg], "")
			fmt.Fprintf(w, "  --- FAILED: %s\n", pkg)
			fmt.Fprintf(w, "  first diagnostic: %s\n", firstDiagnostic(text))
			if strings.TrimSpace(text) != "" {
				fmt.Fprintln(w, "  full compiler output (exact):")
				for _, line := range pySplitLines(text) {
					fmt.Fprintf(w, "    | %s\n", line)
				}
			} else {
				fmt.Fprintln(w, "    | (no build-output events captured for this package)")
			}
		}
	}
	if anyFail {
		fmt.Fprintln(w, "go build -json: report complete. The full raw JSONL stream is preserved as the job's evidence; the exit decision belongs to the caller.")
	}
	return allReadable
}

// reportSummary writes the per-stream distinct-package counts to w.
func reportSummary(paths []string, w io.Writer) {
	fmt.Fprintln(w, "=== go build -json stream evidence")
	fmt.Fprintln(w, "    (events exist only for packages that produced output or failed;")
	fmt.Fprintln(w, "     silent successful compiles emit no event - this is NOT a count")
	fmt.Fprintln(w, "     of every compiled package)")
	for _, path := range paths {
		entries, err := readStream(path)
		if err != nil {
			fmt.Fprintf(w, "  %s: unreadable (%v)\n", path, err)
			continue
		}
		packages := make(map[string]bool)
		for _, entry := range entries {
			dict, ok := entry.event.(map[string]interface{})
			if !entry.parsed || !ok {
				continue
			}
			if v, ok := dict["ImportPath"]; ok && truthy(v) {
				packages[fmt.Sprintf("%v", v)] = true
			}
		}
		fmt.Fprintf(w, "  %s: %d distinct packages produced build events\n", path, len(packages))
	}
}

// run executes the CLI contract and returns the process exit code.
func run(args []string, stdout io.Writer) int {
	fs := flag.NewFlagSet("gobuildjsonl", flag.ContinueOnError)
	summary := fs.Bool("summary", false, "print per-stream package-capture counts instead of failure details")
	fs.SetOutput(stdout)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	files := fs.Args()
	if len(files) == 0 {
		fmt.Fprintln(stdout, "usage: gobuildjsonl [--summary] FILE [FILE...]")
		fmt.Fprintln(stdout, "gobuildjsonl: error: the following arguments are required: files")
		return 2
	}
	allReadable := true
	if *summary {
		reportSummary(files, stdout)
	} else {
		allReadable = reportFailures(files, stdout)
	}
	// Exit code is ALWAYS 0 on the report paths — the caller decides
	// failure (parity with the retired Python tool's contract). An
	// unreadable input is the one IO-failure parity exception: exit 1.
	if !allReadable {
		return 1
	}
	return 0
}

func main() {
	// The workflow invokes this on the failure path and decides the exit
	// itself; report paths always exit 0 (the run() contract).
	os.Exit(run(os.Args[1:], os.Stdout))
}
