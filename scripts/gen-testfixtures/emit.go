package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// --- Python-compatible float repr -------------------------------------------------

// pyFloatRepr formats a float like CPython repr() (shortest round-trip
// digits; fixed notation for decimal exponents -4..15; exponential with
// a 2-digit minimum exponent otherwise; integral fixed values carry
// ".0"). The retired json.dump emitted floats through this repr.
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

// pyFormatG9 mirrors Python's "%.9g" (9 significant digits, shortest
// form, exponent when exp < -4 or >= 9).
func pyFormatG9(v float64) string {
	s := strconv.FormatFloat(v, 'g', 9, 64)
	return s
}

// --- JSON emitter (json.dump(ref, f, indent=1) parity) ----------------------------

func jsonQuote(s string) string {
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
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, "\\u%04x", r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// jsonScalar renders one scalar the way json.dump would (ints plain,
// floats via repr, strings quoted with ensure_ascii=True).
func jsonScalar(v interface{}) string {
	switch x := v.(type) {
	case int:
		return strconv.Itoa(x)
	case float64:
		return pyFloatRepr(x)
	case string:
		return jsonQuote(x)
	default:
		panic(fmt.Sprintf("unsupported scalar %T", v))
	}
}

func writeJSONList(sb *strings.Builder, indent int, vals []interface{}) {
	if len(vals) == 0 {
		sb.WriteString("[]")
		return
	}
	pad := strings.Repeat(" ", indent)
	inner := strings.Repeat(" ", indent+1)
	sb.WriteString("[\n")
	for i, v := range vals {
		sb.WriteString(inner)
		sb.WriteString(jsonScalar(v))
		if i < len(vals)-1 {
			sb.WriteString(",")
		}
		sb.WriteString("\n")
	}
	sb.WriteString(pad)
	sb.WriteString("]")
}

func writeJSONObj(sb *strings.Builder, indent int, keys []string, vals map[string]interface{}, orderedLists map[string][]interface{}) {
	pad := strings.Repeat(" ", indent)
	inner := strings.Repeat(" ", indent+1)
	sb.WriteString("{\n")
	for i, k := range keys {
		sb.WriteString(inner)
		sb.WriteString(jsonQuote(k))
		sb.WriteString(": ")
		if list, ok := orderedLists[k]; ok {
			writeJSONList(sb, indent+1, list)
		} else {
			sb.WriteString(jsonScalar(vals[k]))
		}
		if i < len(keys)-1 {
			sb.WriteString(",")
		}
		sb.WriteString("\n")
	}
	sb.WriteString(pad)
	sb.WriteString("}")
}

// --- flat TXT emitter ---------------------------------------------------------------

func txtRow(sb *strings.Builder, name string, vals []float64) {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = pyFormatG9(v)
	}
	sb.WriteString(name + " " + strings.Join(parts, " ") + "\n")
}

// --- main ---------------------------------------------------------------------------

func main() {
	outDir := flag.String("out", filepath.Join("native", "engine", "tests", "fixtures"), "output directory for the generated fixtures")
	flag.Parse()

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "gen-testfixtures: %v\n", err)
		os.Exit(1)
	}
	fail := func(err error) {
		fmt.Fprintf(os.Stderr, "gen-testfixtures: %v\n", err)
		os.Exit(1)
	}

	ggufPath := filepath.Join(*outDir, "tiny-llama-f32.gguf")
	size, err := writeGguf(ggufPath, defaultGGUFOpts())
	if err != nil {
		fail(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", ggufPath, size)

	// Slow fixture: bigger dims so one token takes ~milliseconds — used
	// by the cancellation / mid-flight tests (no reference values needed).
	slowTokens := []string{
		"<unk>", "<s>", "</s>", "▁",
		"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m",
		"n", "o", "p", "q", "r", "s", "t", "u", "v", "w", "x", "y", "z",
		"he", "ll", "oo", "ab", "lo", "el", "or", "th", "in", "an",
		"er", "es", "re", "st", "ar", "ur", "en", "at",
	}
	slowTypes := []int{2, 3, 3, 1}
	for i := 0; i < len(slowTokens)-4; i++ {
		slowTypes = append(slowTypes, 1)
	}
	slowMerges := []string{"h e", "l l", "o o"}
	slowOpts := defaultGGUFOpts()
	slowOpts.tokens = slowTokens
	slowOpts.tokenTypes = slowTypes
	slowOpts.merges = slowMerges
	slowOpts.emb = 128
	slowOpts.layersCount = 6
	slowOpts.heads = 8
	slowOpts.kvHeads = 4
	slowOpts.headDim = 16
	slowOpts.ffn = 512
	slowOpts.ctx = 256
	slowPath := filepath.Join(*outDir, "tiny-llama-slow.gguf")
	size, err = writeGguf(slowPath, slowOpts)
	if err != nil {
		fail(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", slowPath, size)

	stages, argmax, argmaxText := computeStages()

	// Reference JSON (json.dump(ref, f, indent=1) parity).
	promptVals := make([]interface{}, len(promptTokens))
	for i, t := range promptTokens {
		promptVals[i] = t
	}
	hyperVals := map[string]interface{}{
		"emb": embDim, "layers": layers, "heads": heads, "kv_heads": kvHeads,
		"head_dim": headDim, "ffn": ffnDim, "ctx": ctxLen, "vocab": vocab,
		"rms_eps": rmsEps, "rope_base": ropeBase,
	}
	hyperKeys := []string{"emb", "layers", "heads", "kv_heads", "head_dim", "ffn", "ctx", "vocab", "rms_eps", "rope_base"}
	stageLists := make(map[string][]interface{}, len(stages))
	stageKeys := make([]string, 0, len(stages))
	for _, st := range stages {
		vals := make([]interface{}, len(st.values))
		for i, v := range st.values {
			vals[i] = float64(v)
		}
		stageLists[st.name] = vals
		stageKeys = append(stageKeys, st.name)
	}

	var sb strings.Builder
	sb.WriteString("{\n")
	sb.WriteString(" \"prompt\": ")
	writeJSONList(&sb, 1, promptVals)
	sb.WriteString(",\n")
	sb.WriteString(" \"prompt_text\": " + jsonQuote(promptText) + ",\n")
	sb.WriteString(" \"hyper\": ")
	writeJSONObj(&sb, 1, hyperKeys, hyperVals, nil)
	sb.WriteString(",\n")
	sb.WriteString(" \"stages\": {\n")
	for i, k := range stageKeys {
		sb.WriteString("  " + jsonQuote(k) + ": ")
		writeJSONList(&sb, 2, stageLists[k])
		if i < len(stageKeys)-1 {
			sb.WriteString(",")
		}
		sb.WriteString("\n")
	}
	sb.WriteString(" },\n")
	sb.WriteString(" \"argmax_token\": " + strconv.Itoa(argmax) + ",\n")
	sb.WriteString(" \"argmax_token_text\": " + jsonQuote(argmaxText) + "\n")
	sb.WriteString("}")

	refPath := filepath.Join(*outDir, "tiny-llama-ref.json")
	if err := os.WriteFile(refPath, []byte(sb.String()), 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("wrote %s\n", refPath)

	// Flat-text variant for the C++ tests (trivial to parse).
	var txt strings.Builder
	txtRow(&txt, "hyper", []float64{embDim, layers, heads, kvHeads, headDim, ffnDim, ctxLen, vocab, rmsEps, ropeBase})
	promptRow := make([]float64, len(promptTokens))
	for i, t := range promptTokens {
		promptRow[i] = float64(t)
	}
	txtRow(&txt, "prompt", promptRow)
	for _, st := range stages {
		vals := make([]float64, len(st.values))
		for i, v := range st.values {
			vals[i] = float64(v)
		}
		txtRow(&txt, st.name, vals)
	}
	txtRow(&txt, "argmax_token", []float64{float64(argmax)})
	txtPath := filepath.Join(*outDir, "tiny-llama-ref.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("wrote %s\n", txtPath)
	fmt.Printf("argmax token: %d ('%s')\n", argmax, argmaxText)

	// App fixture: the F32 fixture dims with a 2048-token context so a
	// REAL application prompt fits the native engine's honest
	// context-reject bound (HTTP-level native end-to-end regression).
	appOpts := defaultGGUFOpts()
	appOpts.ctx = 2048
	appPath := filepath.Join(*outDir, "tiny-llama-app.gguf")
	size, err = writeGguf(appPath, appOpts)
	if err != nil {
		fail(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", appPath, size)
}
