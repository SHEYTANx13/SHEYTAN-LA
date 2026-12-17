package main

import (
	"math"
	"os"
	"strconv"
)

// --- GGUF writer ----------------------------------------------------------------

type ggufOpts struct {
	tokens      []string
	tokenTypes  []int
	merges      []string
	emb         int
	layersCount int
	heads       int
	kvHeads     int
	headDim     int
	ffn         int
	ctx         int
	rmsEps      float64
	ropeBase    float64
	eosTokenID  int
}

func defaultGGUFOpts() ggufOpts {
	return ggufOpts{
		tokens: tokens, tokenTypes: tokenTypes, merges: merges,
		emb: embDim, layersCount: layers, heads: heads, kvHeads: kvHeads,
		headDim: headDim, ffn: ffnDim, ctx: ctxLen, rmsEps: rmsEps,
		ropeBase: ropeBase, eosTokenID: eosID,
	}
}

type tensorSpec struct {
	name string
	ne   []int64 // ne[0] = row length, ne[1] = row count (GGUF convention)
	rows [][]float32
}

func putU32(b *[]byte, v uint32) {
	*b = append(*b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

func putU64(b *[]byte, v uint64) {
	for i := 0; i < 8; i++ {
		*b = append(*b, byte(v>>(8*i)))
	}
}

func putF32(b *[]byte, v float32) {
	putU32(b, math.Float32bits(v))
}

func putStr(b *[]byte, s string) {
	putU64(b, uint64(len(s)))
	*b = append(*b, s...)
}

func putI32(b *[]byte, v int32) { putU32(b, uint32(v)) }

// writeGguf writes one llama GGUF exactly like the retired writer: kv
// entries in the retired dict-literal order, tensor table in file order
// with data-section-relative offsets, 32-byte alignment before the data
// section, F32 little-endian payloads.
func writeGguf(path string, o ggufOpts) (int, error) {
	aout := o.heads * o.headDim
	kvd := o.kvHeads * o.headDim
	vsize := len(o.tokens)

	// Weight tables for THIS model variant (fresh, like the retired code).
	tokenEmbdV := make([][]float32, vsize)
	for t := range tokenEmbdV {
		tokenEmbdV[t] = make([]float32, o.emb)
		for j := range tokenEmbdV[t] {
			tokenEmbdV[t][j] = float32(wEmb(t, j))
		}
	}
	outputV := matrix(vsize, o.emb, 7.7)
	outNormV := vecNorm(o.emb)

	type normPair struct{ attn, ffn []float32 }
	norms := make([]normPair, o.layersCount)
	type matSet struct{ wq, wk, wv, wo, wg, wu, wd [][]float32 }
	mats := make([]matSet, o.layersCount)
	for l := 0; l < o.layersCount; l++ {
		norms[l] = normPair{vecNorm(o.emb), vecNorm(o.emb)}
		mats[l] = matSet{
			wq: matrix(aout, o.emb, 0.1+float64(l)),
			wk: matrix(kvd, o.emb, 0.2+float64(l)),
			wv: matrix(kvd, o.emb, 0.3+float64(l)),
			wo: matrix(o.emb, aout, 0.4+float64(l)),
			wg: matrix(o.ffn, o.emb, 0.5+float64(l)),
			wu: matrix(o.ffn, o.emb, 0.6+float64(l)),
			wd: matrix(o.emb, o.ffn, 0.8+float64(l)),
		}
	}

	var tensors []tensorSpec
	tensors = append(tensors,
		tensorSpec{"token_embd.weight", []int64{int64(o.emb), int64(vsize)}, tokenEmbdV},
		tensorSpec{"output.weight", []int64{int64(o.emb), int64(vsize)}, outputV},
		tensorSpec{"output_norm.weight", []int64{int64(o.emb)}, [][]float32{outNormV}},
	)
	for l := 0; l < o.layersCount; l++ {
		ln := strconv.Itoa(l)
		tensors = append(tensors,
			tensorSpec{"blk." + ln + ".attn_norm.weight", []int64{int64(o.emb)}, [][]float32{norms[l].attn}},
			tensorSpec{"blk." + ln + ".attn_q.weight", []int64{int64(o.emb), int64(aout)}, mats[l].wq},
			tensorSpec{"blk." + ln + ".attn_k.weight", []int64{int64(o.emb), int64(kvd)}, mats[l].wk},
			tensorSpec{"blk." + ln + ".attn_v.weight", []int64{int64(o.emb), int64(kvd)}, mats[l].wv},
			tensorSpec{"blk." + ln + ".attn_output.weight", []int64{int64(aout), int64(o.emb)}, mats[l].wo},
			tensorSpec{"blk." + ln + ".ffn_norm.weight", []int64{int64(o.emb)}, [][]float32{norms[l].ffn}},
			tensorSpec{"blk." + ln + ".ffn_gate.weight", []int64{int64(o.emb), int64(o.ffn)}, mats[l].wg},
			tensorSpec{"blk." + ln + ".ffn_up.weight", []int64{int64(o.emb), int64(o.ffn)}, mats[l].wu},
			tensorSpec{"blk." + ln + ".ffn_down.weight", []int64{int64(o.ffn), int64(o.emb)}, mats[l].wd},
		)
	}

	var b []byte
	b = append(b, 'G', 'G', 'U', 'F')
	putU32(&b, 3) // version
	putU64(&b, uint64(len(tensors)))
	putU64(&b, 21) // kv count

	kvKey := func(k string) { putStr(&b, k) }
	// kv entries in the retired dict-literal order.
	kvKey("general.architecture")
	putU32(&b, 8)
	putStr(&b, "llama")
	kvKey("general.name")
	putU32(&b, 8)
	putStr(&b, "tiny-llama-fixture")
	kvKey("general.file_type")
	putU32(&b, 4)
	putU32(&b, 0) // F32
	kvKey("llama.context_length")
	putU32(&b, 4)
	putU32(&b, uint32(o.ctx))
	kvKey("llama.embedding_length")
	putU32(&b, 4)
	putU32(&b, uint32(o.emb))
	kvKey("llama.block_count")
	putU32(&b, 4)
	putU32(&b, uint32(o.layersCount))
	kvKey("llama.feed_forward_length")
	putU32(&b, 4)
	putU32(&b, uint32(o.ffn))
	kvKey("llama.attention.head_count")
	putU32(&b, 4)
	putU32(&b, uint32(o.heads))
	kvKey("llama.attention.head_count_kv")
	putU32(&b, 4)
	putU32(&b, uint32(o.kvHeads))
	kvKey("llama.attention.key_length")
	putU32(&b, 4)
	putU32(&b, uint32(o.headDim))
	kvKey("llama.attention.layer_norm_rms_epsilon")
	putU32(&b, 6)
	putF32(&b, float32(o.rmsEps))
	kvKey("llama.rope.freq_base")
	putU32(&b, 6)
	putF32(&b, float32(o.ropeBase))
	kvKey("llama.vocab_size")
	putU32(&b, 4)
	putU32(&b, uint32(vsize))
	kvKey("tokenizer.ggml.model")
	putU32(&b, 8)
	putStr(&b, "llama")
	kvKey("tokenizer.ggml.tokens")
	putU32(&b, 9)
	putU32(&b, 8)
	putU64(&b, uint64(len(o.tokens)))
	for _, t := range o.tokens {
		putStr(&b, t)
	}
	kvKey("tokenizer.ggml.token_type")
	putU32(&b, 9)
	putU32(&b, 5)
	putU64(&b, uint64(len(o.tokenTypes)))
	for _, t := range o.tokenTypes {
		putI32(&b, int32(t))
	}
	kvKey("tokenizer.ggml.scores")
	putU32(&b, 9)
	putU32(&b, 6)
	putU64(&b, uint64(vsize))
	for i := 0; i < vsize; i++ {
		putF32(&b, 0.0)
	}
	kvKey("tokenizer.ggml.merges")
	putU32(&b, 9)
	putU32(&b, 8)
	putU64(&b, uint64(len(o.merges)))
	for _, m := range o.merges {
		putStr(&b, m)
	}
	kvKey("tokenizer.ggml.bos_token_id")
	putU32(&b, 4)
	putU32(&b, bosID)
	kvKey("tokenizer.ggml.eos_token_id")
	putU32(&b, 4)
	putU32(&b, uint32(o.eosTokenID))
	kvKey("tokenizer.ggml.unknown_token_id")
	putU32(&b, 4)
	putU32(&b, 0)

	// Tensor table (offsets relative to the data section, file order).
	offset := uint64(0)
	for _, t := range tensors {
		putStr(&b, t.name)
		putU32(&b, uint32(len(t.ne)))
		for _, d := range t.ne {
			putU64(&b, uint64(d))
		}
		putU32(&b, 0) // F32
		putU64(&b, offset)
		for _, r := range t.rows {
			offset += uint64(len(r)) * 4
		}
	}

	for len(b)%32 != 0 {
		b = append(b, 0)
	}

	for _, t := range tensors {
		for _, r := range t.rows {
			for _, v := range r {
				putF32(&b, v)
			}
		}
	}

	if err := os.WriteFile(path, b, 0o644); err != nil {
		return 0, err
	}
	return len(b), nil
}
