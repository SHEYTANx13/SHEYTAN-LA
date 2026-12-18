// Command codeqlalertreport is the pure-Go (stdlib-only) replacement for
// the retired inline Python heredoc in .github/workflows/codeql.yml
// ("Fetch all CodeQL alert pages and generate plain-text report").
//
// It consumes the `gh api --paginate --slurp` JSON array of alert pages
// and writes the SHEYTAN-LA CodeQL alert report exactly as the retired
// Python generator did:
//
//   - pages may contain null entries (skipped); every page must be an
//     array of alert objects, each carrying a numeric alert number;
//   - a byte-identical repeat of an alert across pages is a pagination
//     artifact — counted and collapsed; a repeated number with
//     CONFLICTING data fails closed (no ambiguous report);
//   - the ALERT INVENTORY lists OPEN alerts only (owner directive
//     2026-11-29) while SUMMARY BY STATE accounts for every fetched
//     record so completeness stays verifiable;
//   - output is byte-parity with the retired generator (goldens captured
//     from the extracted heredoc before its deletion pin this in
//     main_test.go, with the wall-clock Generated UTC line masked).
//
// Usage:
//
//	codeqlalertreport <pages.json> <report.txt>
//
// Environment (all optional, "(unknown)" defaults — same as the retired
// generator): GITHUB_REPOSITORY, CODEQL_REPORT_REF, GITHUB_SHA,
// GITHUB_SERVER_URL, GITHUB_RUN_ID.
//
// Exit codes: 0 on a generated report; 1 on every failure class with the
// reason on stderr (the retired SystemExit(str) contract — the workflow
// step fails closed when the report cannot be generated).
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// severityOrder is the retired generator's severity ranking.
var severityOrder = map[string]int{
	"critical": 0,
	"high":     1,
	"error":    2,
	"medium":   3,
	"warning":  4,
	"low":      5,
	"note":     6,
	"unknown":  7,
}

// stateOrder is the retired generator's state ranking.
var stateOrder = map[string]int{
	"open":      0,
	"fixed":     1,
	"dismissed": 2,
	"closed":    3,
}

// mapOr mirrors Python's `mapping.get(key, default)`.
func mapOr(m map[string]int, key string, def int) int {
	if v, ok := m[key]; ok {
		return v
	}
	return def
}

// asDict returns the value as a JSON object, or nil (Python's
// `value or {}` reading pattern collapses None/missing to an empty
// dict; a non-dict value is left to the caller's (not provided) path).
func asDict(v interface{}) map[string]interface{} {
	d, _ := v.(map[string]interface{})
	return d
}

// asList returns the value as a JSON array, or nil.
func asList(v interface{}) []interface{} {
	l, _ := v.([]interface{})
	return l
}

// asString returns the string value or "" for missing/None (Python's
// `value or ""` pattern).
func asString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// isIntNumber reports whether the UseNumber()-decoded value is a JSON
// integer literal (Python json.loads yields int for it).
func isIntNumber(v interface{}) bool {
	n, ok := v.(json.Number)
	if !ok {
		return false
	}
	return !strings.ContainsAny(n.String(), ".eE")
}

// jsonInt converts a JSON number to an int the way Python's int() does
// (floats truncate toward zero; integer literals parse exactly). It
// fails closed on garbage the Python generator would have crashed on.
//
// Integer literals are parsed at 64 bits and then narrowed to `int`
// under EXPLICIT CONSTANT bounds (math.MinInt / math.MaxInt): on a
// 64-bit host the bounds are the int64 limits the parse already
// enforces (behavior unchanged), and on a 32-bit host the constant
// check converts a silent wrap-around into a fail-closed error. The
// constants are compile-time, so static analysis can verify the
// conversion is guarded.
func jsonInt(v interface{}) (int, error) {
	switch x := v.(type) {
	case json.Number:
		s := x.String()
		if !strings.ContainsAny(s, ".eE") {
			i, err := strconv.ParseInt(s, 10, 64)
			if err != nil || i < math.MinInt || i > math.MaxInt {
				return 0, fmt.Errorf("cannot convert %q to int", s)
			}
			return int(i), nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, fmt.Errorf("cannot convert %q to int", s)
		}
		return int(f), nil // Python int(3.7) == 3 (truncation)
	default:
		return 0, fmt.Errorf("not a numeric value")
	}
}

// replaceInvalidUTF8 keeps hostile bytes from crashing the report.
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

// pyTruthy mirrors Python truthiness for JSON values (None, "", 0,
// 0.0, false are falsy).
func pyTruthy(v interface{}) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case json.Number:
		return x.String() != "0"
	default:
		return true
	}
}

// orChain returns the first truthy value (Python's `a or b or c` chain),
// else nil.
func orChain(vals ...interface{}) interface{} {
	for _, v := range vals {
		if pyTruthy(v) {
			return v
		}
	}
	return nil
}

// pyFloatRepr formats a float like CPython repr(): shortest round-trip
// digits, fixed notation for decimal exponents -4..15, exponential
// otherwise, with a guaranteed ".0" for integral fixed values.
func pyFloatRepr(v float64) string {
	if math.IsInf(v, 1) {
		return "inf"
	}
	if math.IsInf(v, -1) {
		return "-inf"
	}
	if math.IsNaN(v) {
		return "nan"
	}
	neg := false
	if v < 0 || math.Signbit(v) {
		neg = true
		v = -v
	}
	e := strconv.FormatFloat(v, 'e', -1, 64)
	idx := strings.IndexByte(e, 'e')
	mant := strings.Replace(e[:idx], ".", "", 1) // shortest digits, dot removed
	exp, _ := strconv.Atoi(e[idx+1:])
	var sb strings.Builder
	if neg {
		sb.WriteByte('-')
	}
	if exp >= -4 && exp <= 15 {
		// Fixed notation.
		if exp >= len(mant)-1 {
			sb.WriteString(mant)
			sb.WriteString(strings.Repeat("0", exp-(len(mant)-1)))
			sb.WriteString(".0")
		} else if exp >= 0 {
			sb.WriteString(mant[:exp+1])
			sb.WriteByte('.')
			sb.WriteString(mant[exp+1:])
		} else {
			sb.WriteString("0.")
			sb.WriteString(strings.Repeat("0", -exp-1))
			sb.WriteString(mant)
		}
	} else {
		// Exponential notation: d[.ddd]e[+-]dd (2-digit minimum exponent).
		sb.WriteString(mant[:1])
		if len(mant) > 1 {
			sb.WriteByte('.')
			sb.WriteString(mant[1:])
		}
		sb.WriteString("e")
		if exp < 0 {
			sb.WriteByte('-')
		} else {
			sb.WriteByte('+')
		}
		digits := strconv.Itoa(exp)
		digits = strings.TrimPrefix(digits, "-")
		if len(digits) < 2 {
			sb.WriteByte('0')
		}
		sb.WriteString(digits)
	}
	return sb.String()
}

// pyStr scalar str() parity: Python str(True) == "True", str(3) == "3",
// str(3.5) == "3.5".
func pyStr(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case json.Number:
		if isIntNumber(x) {
			return x.String()
		}
		f, err := strconv.ParseFloat(x.String(), 64)
		if err != nil {
			return x.String()
		}
		return pyFloatRepr(f)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// pyJSONString escapes one string the way json.dumps does (with the
// given ensure_ascii behavior).
func pyJSONString(s string, ensureASCII bool) string {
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
			if r < 0x20 || (ensureASCII && r >= 0x7f) {
				if r > 0xFFFF {
					hi, lo := utf16.EncodeRune(r)
					fmt.Fprintf(&b, "\\u%04x\\u%04x", hi, lo)
				} else {
					fmt.Fprintf(&b, "\\u%04x", r)
				}
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// pyJSONDumpCompact formats a JSON value like Python
// json.dumps(value, ensure_ascii=False, sort_keys=True): object keys
// sorted, ", " item separators, ": " key separators.
func pyJSONDumpCompact(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		return pyJSONString(x, false)
	case json.Number:
		return x.String()
	case []interface{}:
		if len(x) == 0 {
			return "[]"
		}
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = pyJSONDumpCompact(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]interface{}:
		if len(x) == 0 {
			return "{}"
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, pyJSONString(k, false)+": "+pyJSONDumpCompact(x[k]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	default:
		return pyJSONString(fmt.Sprintf("%v", x), false)
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}
