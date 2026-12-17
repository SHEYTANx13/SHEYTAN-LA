package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The goldens below were captured from the retired
// scripts/ci/go-build-jsonl-diagnose.py (byte-exact stdout) on the exact
// input streams this test reconstructs, immediately before the .py file
// was deleted. They pin the Go tool's output parity: identical bytes,
// identical ordering, identical malformed-line accounting.

const goldenStreamA = "{\"ImportPath\": \"example.com/app/pkgone\", \"Action\": \"build-output\", \"Output\": \"# example.com/app/pkgone\\n\"}\n" +
	"{\"ImportPath\": \"example.com/app/pkgone\", \"Action\": \"build-output\", \"Output\": \"internal/tools/tool.go:42:5: undefined: helper\\n\"}\n" +
	"{\"ImportPath\": \"example.com/app/pkgone\", \"Action\": \"build-fail\"}\n" +
	"{\"ImportPath\": \"example.com/app/pkgtwo\", \"Action\": \"build-output\", \"Output\": \"# example.com/app/pkgtwo\\n\"}\n" +
	"{\"ImportPath\": \"example.com/app/pkgtwo\", \"Action\": \"build-fail\"}\n"

const goldenStreamB = "{\"ImportPath\": \"x\", \"Action\": \"build-output\"}\n" +
	"\n" +
	"not json at all\n" +
	"[1, 2, 3]\n" +
	"{\"ImportPath\": \"x\", \"Action\": \"build-fail\"}\n"

const goldenFailureReport = `=== go build -json stream: streamA.jsonl
  build-failed packages: 2
  --- FAILED: example.com/app/pkgone
  first diagnostic: internal/tools/tool.go:42:5: undefined: helper
  full compiler output (exact):
    | # example.com/app/pkgone
    | internal/tools/tool.go:42:5: undefined: helper
  --- FAILED: example.com/app/pkgtwo
  first diagnostic: (no compiler output captured)
  full compiler output (exact):
    | # example.com/app/pkgtwo
=== go build -json stream: streamB.jsonl
  non-JSON lines (reported, never dropped): 2
    line 3: not json at all
    line 4: [1, 2, 3]
  build-failed packages: 1
  --- FAILED: x
  first diagnostic: (no compiler output captured)
    | (no build-output events captured for this package)
go build -json: report complete. The full raw JSONL stream is preserved as the job's evidence; the exit decision belongs to the caller.
`

const goldenSummaryReport = `=== go build -json stream evidence
    (events exist only for packages that produced output or failed;
     silent successful compiles emit no event - this is NOT a count
     of every compiled package)
  streamA.jsonl: 2 distinct packages produced build events
  streamB.jsonl: 1 distinct packages produced build events
`

// writeGoldenStreams recreates the two retired-tool input streams under
// dir with the SAME filenames the goldens reference.
func writeGoldenStreams(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "streamA.jsonl"), []byte(goldenStreamA), 0o644); err != nil {
		t.Fatalf("write streamA: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "streamB.jsonl"), []byte(goldenStreamB), 0o644); err != nil {
		t.Fatalf("write streamB: %v", err)
	}
}

func TestGoldenFailureReportParity(t *testing.T) {
	dir := t.TempDir()
	writeGoldenStreams(t, dir)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	var out bytes.Buffer
	code := run([]string{"streamA.jsonl", "streamB.jsonl"}, &out)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (report paths always exit 0)", code)
	}
	if got := out.String(); got != goldenFailureReport {
		t.Fatalf("failure report parity broken\n--- got ---\n%s\n--- want (retired diagnostic tool stdout) ---\n%s", got, goldenFailureReport)
	}
}

func TestGoldenSummaryReportParity(t *testing.T) {
	dir := t.TempDir()
	writeGoldenStreams(t, dir)
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	var out bytes.Buffer
	code := run([]string{"--summary", "streamA.jsonl", "streamB.jsonl"}, &out)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (summary mode always exits 0)", code)
	}
	if got := out.String(); got != goldenSummaryReport {
		t.Fatalf("summary report parity broken\n--- got ---\n%s\n--- want (retired diagnostic tool stdout) ---\n%s", got, goldenSummaryReport)
	}
}

func TestExitCodeContract(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ok.jsonl"), []byte(goldenStreamA), 0o644); err != nil {
		t.Fatalf("write ok.jsonl: %v", err)
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	if code := run([]string{}, &bytes.Buffer{}); code != 2 {
		t.Errorf("no files: exit = %d, want 2 (argparse parity)", code)
	}
	var out bytes.Buffer
	if code := run([]string{"missing-file.jsonl"}, &out); code != 1 {
		t.Errorf("unreadable file: exit = %d, want 1 (external-interpreter IO parity)", code)
	}
	if !strings.Contains(out.String(), "unreadable stream") {
		t.Errorf("unreadable file: reason must still reach the log, got:\n%s", out.String())
	}
	if code := run([]string{"ok.jsonl"}, &bytes.Buffer{}); code != 0 {
		t.Errorf("valid report path: exit = %d, want 0", code)
	}
	if code := run([]string{"--summary", "ok.jsonl"}, &bytes.Buffer{}); code != 0 {
		t.Errorf("valid summary path: exit = %d, want 0", code)
	}
}

func TestFirstDiagnosticClasses(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "compiler diagnostic wins",
			text: "# pkg\nsome/pkg/file.go:12:3: undefined: X\nmore\n",
			want: "some/pkg/file.go:12:3: undefined: X",
		},
		{
			name: "header-only output falls through to non-# line",
			text: "# pkg\nlinker noise without location\n",
			want: "linker noise without location",
		},
		{
			name: "only # lines means no diagnostic captured",
			text: "# example.com/app/pkgtwo\n",
			want: "(no compiler output captured)",
		},
		{
			name: "empty output",
			text: "",
			want: "(no compiler output captured)",
		},
		{
			name: "cgo header chain still skips # lines",
			text: "# cgo header\n/host/include/foo.h:1:1: note: somewhere\n",
			want: "/host/include/foo.h:1:1: note: somewhere",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := firstDiagnostic(tc.text); got != tc.want {
				t.Errorf("firstDiagnostic(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

func TestMalformedSnippetsTruncatedAndReplaced(t *testing.T) {
	long := strings.Repeat("x", 500)
	dir := t.TempDir()
	content := strings.Join([]string{
		`{"ImportPath":"a","Action":"build-fail"}`,
		long,
		"bad \xff\xfe bytes",
		"",
	}, "\n") + "\n"
	path := filepath.Join(dir, "stream.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	entries, err := readStream(path)
	if err != nil {
		t.Fatalf("readStream: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("entry count = %d, want 3 (empty line skipped)", len(entries))
	}
	if !entries[0].parsed {
		t.Errorf("valid build-fail JSON line (line 1) must parse")
	}
	if entries[1].parsed || entries[2].parsed {
		t.Errorf("the 500-x line and the bad-bytes line are invalid JSON and must NOT parse")
	}
	_, _, malformed, err := collect(path)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(malformed) != 2 {
		t.Fatalf("malformed count = %d, want 2 (500-x line + bad-bytes line)", len(malformed))
	}
	if !strings.Contains(malformed[1].snippet, "\uFFFD") {
		t.Errorf("invalid UTF-8 must be replaced with U+FFFD (errors=replace parity), got %q", malformed[1].snippet)
	}
	if malformed[0].lineno != 2 {
		t.Errorf("first malformed lineno = %d, want 2 (physical line number)", malformed[0].lineno)
	}
	if len(malformed[0].snippet) != 200 {
		t.Errorf("snippet length = %d, want 200 (bounded)", len(malformed[0].snippet))
	}
}

func TestPySplitLinesBoundaries(t *testing.T) {
	got := pySplitLines("a\nb\r\nc\rd\u0085e\u2028f")
	want := []string{"a", "b", "c", "d", "e", "f"}
	if len(got) != len(want) {
		t.Fatalf("pySplitLines = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, got[i], want[i])
		}
	}
	if lines := pySplitLines("a\n"); len(lines) != 1 || lines[0] != "a" {
		t.Errorf("trailing terminator must not yield an empty final line, got %q", lines)
	}
}
