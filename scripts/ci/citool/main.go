// Command citool is the pure-Go (stdlib-only) helper that removed the
// last Python invocations from scripts/ci/diagnostics-index.sh.
//
// Subcommands:
//
//	citool json-escape
//	    Read stdin as a UTF-8 string and write the JSON string literal
//	    (with the surrounding quotes) to stdout — byte parity with the
//	    retired `Python -c 'import sys,json;
//	    sys.stdout.write(json.dumps(sys.stdin.read()))'` helper:
//	    ensure_ascii=True escapes (short forms for \b \f \n \r \t \"
//	    \\\\, \\u00xx lowercase for other control chars, \\u007f for DEL,
//	    \\uxxxx/surrogate pairs for every non-ASCII rune).
//
//	citool check-diagnostics-index FILE --job NAME --cache-hit VALUE
//	    [--expect-gate 'COMMAND=STATUS']... [--expect-log NAME]...
//	    Validate a generated diagnostics-index.json the way the retired
//	    Python self-test heredoc did (schema id, job name, cache-hit
//	    marker, gate command->status map, log inventory with non-zero
//	    byte counts and a 64-char sha256) and print the same success
//	    line. Any violation fails CLOSED with ::error:: annotations and
//	    exit 1 — the self-test is a gate, never a best-effort check.
//
// Both subcommands are deterministic, dependency-free and safe to run on
// every CI runner (go run with host env cleared — see
// diagnostics-index.sh run_citool).
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: citool json-escape | citool check-diagnostics-index FILE [flags]")
		os.Exit(64)
	}
	switch os.Args[1] {
	case "json-escape":
		os.Exit(runJSONEscape(os.Stdin, os.Stdout))
	case "check-diagnostics-index":
		os.Exit(runCheckDiagnosticsIndex(os.Args[2:], os.Stdout))
	default:
		fmt.Fprintf(os.Stderr, "citool: unknown subcommand %q\n", os.Args[1])
		os.Exit(64)
	}
}

// writePythonEscape emits one \\uXXXX escape (lowercase hex, Python
// json.dumps ensure_ascii=True style); astral runes become the UTF-16
// surrogate pair.
func writePythonEscape(b *strings.Builder, r rune) {
	if r > 0xFFFF {
		hi, lo := utf16.EncodeRune(r)
		fmt.Fprintf(b, "\\u%04x\\u%04x", hi, lo)
		return
	}
	fmt.Fprintf(b, "\\u%04x", r)
}

// jsonDumpString formats s exactly like Python json.dumps(s) with the
// default ensure_ascii=True (verified golden-by-golden against the
// retired helper before its deletion).
func jsonDumpString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString("\\\"")
		case '\\':
			b.WriteString("\\\\")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		case '\b':
			b.WriteString("\\b")
		case '\f':
			b.WriteString("\\f")
		default:
			// Python escapes every control char, DEL (0x7f) and all
			// non-ASCII; printable ASCII stays literal.
			if r < 0x20 || r >= 0x7f {
				writePythonEscape(&b, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func runJSONEscape(stdin io.Reader, stdout io.Writer) int {
	data, err := io.ReadAll(stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "citool json-escape: read stdin: %v\n", err)
		return 1
	}
	fmt.Fprint(stdout, jsonDumpString(replaceInvalidUTF8(data)))
	return 0
}

// replaceInvalidUTF8 keeps hostile bytes from corrupting the JSON
// output: undecodable bytes become U+FFFD (the retired Python helper
// implicitly failed on them with a traceback; replacing is the honest
// fail-loud-but-usable behavior for a diagnostics surface).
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
