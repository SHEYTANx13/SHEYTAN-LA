// Command gen-testfixtures is the pure-Go (stdlib-only) replacement for
// the retired native/engine/tests/reference/make_fixture.py:
// deterministic tiny llama GGUF + reference forward values.
//
// Generates (into native/engine/tests/fixtures/ by default):
//
//	tiny-llama-f32.gguf   a complete, valid, llama.cpp-loadable GGUF v3
//	                      model (llama architecture, F32 tensors, real
//	                      BPE tokenizer)
//	tiny-llama-slow.gguf  bigger-dims slow variant for the
//	                      cancellation/latency tests (no reference values)
//	tiny-llama-app.gguf   F32 dims with a 2048-token context for the
//	                      real-application-prompt regression test
//	tiny-llama-ref.json   reference values computed by THIS independent
//	                      Go implementation: per-stage tensors and final
//	                      logits for a fixed prompt
//	tiny-llama-ref.txt    flat-text variant for the C++ tests
//
// The reference implementation does NOT call the C++ engine — it mirrors
// the retired numpy generator exactly, including the EXACT fp16 K/V
// storage semantics of the native engine (values are cast to float16 and
// back before use; the round trip is implemented bit-exactly with
// round-to-nearest-even, subnormals and overflow-to-inf).
//
// Deterministic: fixed weight functions, no RNG. Re-run to regenerate;
// the C++ forward tests and the Go integration tests consume the
// outputs, and main_test.go pins BYTE PARITY with the committed fixtures
// (the retired Python generator produced those byte-identically on
// multiple machines, so the committed files are the migration oracle).
//
// Model: emb=32, layers=2, heads=4, kv_heads=2 (GQA 2:1), head_dim=8,
// ffn=64, ctx=64, vocab=32, rms_eps=1e-5, rope_base=10000, untied output.
//
// Usage: go run ./scripts/gen-testfixtures [-out DIR]
package main

import (
	"fmt"
	"math"
)

// --- model definition ---------------------------------------------------------

const (
	embDim   = 32
	layers   = 2
	heads    = 4
	kvHeads  = 2
	headDim  = 8
	ffnDim   = 64
	ctxLen   = 64
	vocab    = 32
	rmsEps   = 1e-5
	ropeBase = 10000.0
	attnOut  = heads * headDim   // 32
	kvDim    = kvHeads * headDim // 16
	bosID    = 1
	eosID    = 2
)

var tokens = []string{
	"<unk>", "<s>", "</s>", "▁", // ▁ (llama-style space marker)
	"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m",
	"n", "o", "p", "q", "r", "s", "t", "u", "v", "w", "x", "y", "z",
	"he", "ll",
}

var tokenTypes = func() []int {
	t := []int{2, 3, 3, 1}
	for i := 0; i < 28; i++ {
		t = append(t, 1)
	}
	return t
}()

var merges = []string{"h e", "l l"}

var promptTokens = []int{bosID, 3, 30, 31, 18} // <s>, ▁, he, ll, o (TOKENS.index("o") == 18)

const promptText = "hello"

func init() {
	if len(tokens) != vocab {
		panic(fmt.Sprintf("vocab mismatch: %d tokens vs VOCAB=%d", len(tokens), vocab))
	}
	if len(tokenTypes) != vocab {
		panic("token type count mismatch")
	}
}

func wEmb(i, j int) float64 {
	return 0.5 * math.Sin(float64(i)*0.9+float64(j)*0.31)
}

func wNorm(i int) float64 {
	return 1.0 + 0.05*math.Sin(float64(i)*0.77)
}

func wMatrix(row, col int, seed float64) float64 {
	return 0.08*math.Sin(float64(row)*0.9+float64(col)*0.5+seed) +
		0.04*math.Cos(float64(row)*0.31+float64(col)*1.1+seed*2.0)
}

// matrix builds a (rows x cols) float32 table exactly like the retired
// numpy generator (row-major).
func matrix(rows, cols int, seed float64) [][]float32 {
	m := make([][]float32, rows)
	for r := range m {
		m[r] = make([]float32, cols)
		for c := range m[r] {
			m[r][c] = float32(wMatrix(r, c, seed))
		}
	}
	return m
}

func vecNorm(n int) []float32 {
	v := make([]float32, n)
	for i := range v {
		v[i] = float32(wNorm(i))
	}
	return v
}

// --- fp16 round trip (bit-exact, round-to-nearest-even) -----------------------

// fp16RoundTrip converts f32 -> f16 -> f32 exactly like the retired
// numpy `astype(np.float16).astype(np.float32)` chain: round-to-nearest-
// even on the 10-bit mantissa, subnormals preserved down to 2^-24,
// overflow to infinity.
func fp16RoundTrip(f float32) float32 {
	bits := math.Float32bits(f)
	sign := bits & 0x80000000
	exp32 := int32((bits >> 23) & 0xFF)
	mant := bits & 0x7FFFFF

	// Reconstruct-from-bits helper: build the f32 value of a f16 bit
	// pattern directly (exact in every case).
	fromBits := func(e16 int32, m16 uint32) float32 {
		var value float64
		if e16 >= 1 {
			value = float64(m16|0x400) * math.Pow(2, float64(e16-25))
		} else {
			value = float64(m16) * math.Pow(2, -24)
		}
		out := float32(value)
		if sign != 0 {
			out = -out
		}
		return out
	}

	if exp32 == 0xFF { // Inf / NaN
		if mant == 0 {
			return float32frombits(sign | 0x7F800000)
		}
		// NaN stays NaN.
		return float32frombits(sign | 0x7FC00000 | (mant & 0x3FE000))
	}

	e := exp32 - 127 + 15 // f16 biased exponent
	if e >= 31 {          // overflow -> inf
		return float32frombits(sign | 0x7F800000)
	}
	if e >= 1 { // normal f16
		m := mant >> 13       // top 10 bits of the 23-bit mantissa
		drop := mant & 0x1FFF // the 13 discarded bits
		if drop > 0x1000 || (drop == 0x1000 && m&1 == 1) {
			m++
			if m == 0x400 { // mantissa carry into the exponent
				m = 0
				e++
				if e >= 31 {
					return float32frombits(sign | 0x7F800000)
				}
			}
		}
		return fromBits(e, m)
	}

	// Subnormal f16 (e <= 0): value = mf * 2^(exp32-127-23) with the
	// implicit 1 restored; the f16 subnormal grid is k * 2^-24, so
	// k = round_half_even(mf >> (14 - e)).
	mf := 0x800000 | mant
	shift := uint32(14 - e)
	drop := uint32(0)
	if shift <= 24 {
		drop = mf & ((1 << shift) - 1)
	}
	k := mf >> shift
	if shift > 0 && shift <= 24 {
		half := uint32(1) << (shift - 1)
		if drop > half || (drop == half && k&1 == 1) {
			k++
		}
	} else if shift > 24 {
		k = 0 // value below half of the minimal subnormal
	}
	if k > 0x3FF { // rounds up into the normal range
		return fromBits(1, 0)
	}
	return fromBits(0, k)
}

func float32frombits(b uint32) float32 { return math.Float32frombits(b) }

// --- reference forward (float64 accumulation, float32 storage) -----------------

func rmsNorm(x, w []float32) []float32 {
	ss := 0.0
	for _, v := range x {
		ss += float64(v) * float64(v)
	}
	mean := ss / float64(len(x))
	scale := 1.0 / math.Sqrt(mean+rmsEps)
	out := make([]float32, len(x))
	for i := range out {
		out[i] = float32(float64(x[i]) * scale * float64(w[i]))
	}
	return out
}

func ropePair(x []float32, pos int) []float32 {
	half := headDim / 2
	out := make([]float32, len(x))
	for i := range x {
		out[i] = x[i]
	}
	for j := 0; j < half; j++ {
		f := math.Pow(ropeBase, -2.0*float64(j)/float64(headDim))
		theta := float64(pos) * f
		c, s := math.Cos(theta), math.Sin(theta)
		x0 := float64(out[j])
		x1 := float64(out[j+half])
		out[j] = float32(x0*c - x1*s)
		out[j+half] = float32(x0*s + x1*c)
	}
	return out
}

// matvec mirrors the retired numpy float64 matvec: out[i] = sum_j
// m[i,j]*x[j] accumulated in float64, stored back as float32.
func matvec(m [][]float32, x []float32) []float32 {
	out := make([]float32, len(m))
	for i, row := range m {
		acc := 0.0
		for j := range row {
			acc += float64(row[j]) * float64(x[j])
		}
		out[i] = float32(acc)
	}
	return out
}

// matvecF64 is matvec with a float64 input vector — the retired numpy
// code passes the float64 attention accumulator straight into the wo
// matvec WITHOUT an intermediate float32 round trip, and the reference
// values pin that exact accumulation.
func matvecF64(m [][]float32, x []float64) []float32 {
	out := make([]float32, len(m))
	for i, row := range m {
		acc := 0.0
		for j := range row {
			acc += float64(row[j]) * x[j]
		}
		out[i] = float32(acc)
	}
	return out
}

func softmax(v []float64) []float64 {
	max := v[0]
	for _, x := range v[1:] {
		if x > max {
			max = x
		}
	}
	e := make([]float64, len(v))
	sum := 0.0
	for i, x := range v {
		e[i] = math.Exp(x - max)
		sum += e[i]
	}
	for i := range e {
		e[i] /= sum
	}
	return e
}

func silu(z []float64) []float64 {
	out := make([]float64, len(z))
	for i, x := range z {
		out[i] = x / (1.0 + math.Exp(-x))
	}
	return out
}

// runLayer mirrors the retired run_layer(): one layer for one position,
// recomputing K/V for THIS position and reusing the fp16-round-tripped
// cache of EARLIER positions.
func runLayer(l, pos int, x []float32, cacheK, cacheV [][][]float32) []float32 {
	xb := rmsNorm(x, layerNorms[l]["attn_norm"])
	q := matvec(layerMats[l]["wq"], xb)
	k := matvec(layerMats[l]["wk"], xb)
	v := matvec(layerMats[l]["wv"], xb)
	for h := 0; h < heads; h++ {
		seg := ropePair(q[h*headDim:(h+1)*headDim], pos)
		copy(q[h*headDim:(h+1)*headDim], seg)
	}
	for hv := 0; hv < kvHeads; hv++ {
		seg := ropePair(k[hv*headDim:(hv+1)*headDim], pos)
		copy(k[hv*headDim:(hv+1)*headDim], seg)
	}
	kv16 := make([]float32, kvDim)
	for i := range k {
		kv16[i] = fp16RoundTrip(k[i])
	}
	cacheK[pos][l] = kv16
	vv16 := make([]float32, kvDim)
	for i := range v {
		vv16[i] = fp16RoundTrip(v[i])
	}
	cacheV[pos][l] = vv16

	attn := make([]float64, attnOut)
	for h := 0; h < heads; h++ {
		kvH := h / (heads / kvHeads)
		qh := make([]float64, headDim)
		for d := 0; d < headDim; d++ {
			qh[d] = float64(q[h*headDim+d])
		}
		scores := make([]float64, pos+1)
		for j := 0; j <= pos; j++ {
			kj := cacheK[j][l][kvH*headDim : (kvH+1)*headDim]
			acc := 0.0
			for d := 0; d < headDim; d++ {
				acc += qh[d] * float64(kj[d])
			}
			scores[j] = acc / math.Sqrt(float64(headDim))
		}
		p := softmax(scores)
		for j := 0; j <= pos; j++ {
			vj := cacheV[j][l][kvH*headDim : (kvH+1)*headDim]
			for d := 0; d < headDim; d++ {
				attn[h*headDim+d] += p[j] * float64(vj[d])
			}
		}
	}

	o := matvecF64(layerMats[l]["wo"], attn)
	sum := make([]float32, len(x))
	for i := range x {
		sum[i] = float32(float64(x[i]) + float64(o[i]))
	}
	xb3 := rmsNorm(sum, layerNorms[l]["ffn_norm"])
	g := matvec(layerMats[l]["wg"], xb3)
	u := matvec(layerMats[l]["wu"], xb3)
	g64 := make([]float64, len(g))
	u64 := make([]float64, len(u))
	for i := range g {
		g64[i] = float64(g[i])
		u64[i] = float64(u[i])
	}
	act := silu(g64)
	prod := make([]float32, len(act))
	for i := range act {
		prod[i] = float32(act[i] * u64[i])
	}
	d := matvec(layerMats[l]["wd"], prod)
	out := make([]float32, len(sum))
	for i := range sum {
		out[i] = float32(float64(sum[i]) + float64(d[i]))
	}
	return out
}

func toF32(v []float64) []float32 {
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(x)
	}
	return out
}

// --- weight tables (float32 — exactly what the file stores) --------------------

var (
	tokenEmbd  = buildTokenEmbd()
	output     = matrix(vocab, embDim, 7.7) // row v = logits weights
	outputNorm = vecNorm(embDim)

	layerNorms = buildLayerNorms()
	layerMats  = buildLayerMats()
)

func buildTokenEmbd() [][]float32 {
	m := make([][]float32, vocab)
	for t := range m {
		m[t] = make([]float32, embDim)
		for j := range m[t] {
			m[t][j] = float32(wEmb(t, j))
		}
	}
	return m
}

func buildLayerNorms() []map[string][]float32 {
	n := make([]map[string][]float32, layers)
	for l := range n {
		n[l] = map[string][]float32{
			"attn_norm": vecNorm(embDim),
			"ffn_norm":  vecNorm(embDim),
		}
	}
	return n
}

func buildLayerMats() []map[string][][]float32 {
	m := make([]map[string][][]float32, layers)
	for l := range m {
		m[l] = map[string][][]float32{
			"wq": matrix(attnOut, embDim, 0.1+float64(l)), // rows = output elements
			"wk": matrix(kvDim, embDim, 0.2+float64(l)),
			"wv": matrix(kvDim, embDim, 0.3+float64(l)),
			"wo": matrix(embDim, attnOut, 0.4+float64(l)),
			"wg": matrix(ffnDim, embDim, 0.5+float64(l)),
			"wu": matrix(ffnDim, embDim, 0.6+float64(l)),
			"wd": matrix(embDim, ffnDim, 0.8+float64(l)),
		}
	}
	return m
}

// --- reference forward ------------------------------------------------------------

type stage struct {
	name   string
	values []float32
}

// referenceForward captures the staged values at position 0, layer 0
// exactly like the retired function.
func referenceForward() []stage {
	var stages []stage
	cur := tokenEmbd[promptTokens[0]]
	stages = append(stages, stage{"embedding_t0", cur})

	xb0 := rmsNorm(cur, layerNorms[0]["attn_norm"])
	stages = append(stages, stage{"rmsnorm_after_emb", xb0})
	q0 := matvec(layerMats[0]["wq"], xb0)
	k0 := matvec(layerMats[0]["wk"], xb0)
	v0 := matvec(layerMats[0]["wv"], xb0)
	stages = append(stages,
		stage{"q_proj_l0_p0", q0},
		stage{"k_proj_l0_p0", k0},
		stage{"v_proj_l0_p0", v0},
	)

	// head 0, single position: attention output = V (softmax of one
	// score); the engine reads the fp16-round-tripped V from its cache.
	attn := make([]float32, headDim)
	for i := 0; i < headDim; i++ {
		attn[i] = fp16RoundTrip(v0[i])
	}
	stages = append(stages, stage{"attn_l0_h0_p0", attn})
	return stages
}

// computeStages mirrors the retired main(): reference_forward for the
// early stages, then the clean layer-by-layer full-sequence pass for the
// hidden states and final logits.
func computeStages() ([]stage, int, string) {
	stages := referenceForward()

	n := len(promptTokens)
	cacheK := make([][][]float32, n)
	cacheV := make([][][]float32, n)
	for i := range cacheK {
		cacheK[i] = make([][]float32, layers)
		cacheV[i] = make([][]float32, layers)
	}
	states := make([][]float32, layers*n) // states[l*n+pos]
	for l := 0; l < layers; l++ {
		for pos := 0; pos < n; pos++ {
			var x []float32
			if l == 0 {
				x = tokenEmbd[promptTokens[pos]]
			} else {
				x = states[(l-1)*n+pos]
			}
			states[l*n+pos] = runLayer(l, pos, x, cacheK, cacheV)
		}
	}
	final := states[(layers-1)*n+n-1]
	stages = append(stages,
		stage{"hidden_after_l0_last", states[0*n+n-1]},
		stage{"hidden_after_l1_last", final},
	)

	xbFinal := rmsNorm(final, outputNorm)
	logits := matvec(output, xbFinal)
	stages = append(stages, stage{"logits_final", logits})

	argmax := 0
	for i, v := range logits {
		if v > logits[argmax] {
			argmax = i
		}
	}
	return stages, argmax, tokens[argmax]
}
