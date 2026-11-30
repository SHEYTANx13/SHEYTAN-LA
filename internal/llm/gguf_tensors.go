package llm

// gguf_tensors.go — the GGUF tensor-table layer, rewritten from the C++
// native engine into Go (the "cpp into go" migration slice of this run).
//
// The C++ tree (native/engine/src/gguf.cpp + ggml type traits) is the
// reference implementation: a bounds-checked tensor-table walk, the
// ggml_nbytes per-tensor byte estimate for exactly the (block_size,
// type_size) pairs that build knows, a validated data-section boundary
// and the derived parameter count (Σ Π(dims)). This file ports that
// logic VERBATIM — same bounds, same overflow-checked arithmetic, same
// fail-closed verdicts — so the Go model card layer reports the REAL
// tensor facts (weights on disk, tensor count, derived parameters)
// without spawning the C++ host or mapping the file.
//
// Estimation only: nothing here allocates a tensor or dequantizes
// anything — the numbers are used for validation and honest card facts,
// never as an allocation plan.

// Hostile-input bounds — identical to native/engine/src/gguf.h.
const (
	ggufMaxTensorDims  = 8       // real models: 1..4
	ggufMaxTensorCount = 1 << 20 // 1M tensor infos
	ggufMaxAlignment   = 4096    // GGUF alignment cap
	ggufDefaultAlign   = 32      // GGUF default alignment
)

// ggmlTypeTraits mirrors the C++ (block_size, type_size) table from
// native/engine/src/gguf.cpp type_traits(): only types whose pairs are
// unambiguous are listed; anything else reports ok=false and the caller
// falls back to the offset-in-range check (never a guess).
func ggmlTypeTraits(t uint32) (blockSize, typeSize uint32, ok bool) {
	switch t {
	case 0:
		return 1, 4, true // F32
	case 1:
		return 1, 2, true // F16
	case 2:
		return 32, 18, true // Q4_0
	case 3:
		return 32, 20, true // Q4_1
	case 6:
		return 32, 22, true // Q5_0
	case 7:
		return 32, 24, true // Q5_1
	case 8:
		return 32, 34, true // Q8_0
	case 9:
		return 32, 36, true // Q8_1
	case 10:
		return 256, 84, true // Q2_K
	case 11:
		return 256, 110, true // Q3_K
	case 12:
		return 256, 144, true // Q4_K
	case 13:
		return 256, 176, true // Q5_K
	case 14:
		return 256, 210, true // Q6_K
	case 16:
		return 256, 66, true // IQ2_XXS
	case 17:
		return 256, 74, true // IQ2_XS
	case 18:
		return 256, 98, true // IQ3_XXS
	case 19:
		return 256, 50, true // IQ1_S
	case 20:
		return 32, 20, true // IQ4_NL
	case 21:
		return 256, 110, true // IQ3_S
	case 22:
		return 256, 98, true // IQ2_S
	case 23:
		return 256, 56, true // IQ4_XS
	case 24:
		return 1, 1, true // I8
	case 25:
		return 1, 2, true // I16
	case 26:
		return 1, 4, true // I32
	case 27:
		return 1, 8, true // I64
	case 28:
		return 1, 8, true // F64
	case 29:
		return 256, 56, true // IQ1_M
	case 30:
		return 1, 2, true // BF16
	default:
		return 0, 0, false
	}
}

// ggufMulU64Checked / ggufAddU64Checked are the overflow-checked 64-bit
// helpers (gguf::checked_mul_u64 / checked_add_u64 in C++): on overflow
// they report false and leave *out untouched.
func ggufMulU64Checked(a, b uint64, out *uint64) bool {
	if a != 0 && a > (^uint64(0))/b {
		return false
	}
	*out = a * b
	return true
}

func ggufAddU64Checked(a, b uint64, out *uint64) bool {
	sum := a + b
	if sum < a {
		return false
	}
	*out = sum
	return true
}

// ggufAlignUp rounds value up to alignment with overflow protection
// (gguf::align_up in C++).
func ggufAlignUp(value, alignment uint64) (uint64, bool) {
	if alignment == 0 {
		return 0, false
	}
	rem := value % alignment
	if rem == 0 {
		return value, true
	}
	var out uint64
	if !ggufAddU64Checked(value, alignment-rem, &out) {
		return 0, false
	}
	return out, true
}

// TensorBytesEstimate is the exact ggml_nbytes formula from
// tensor_bytes_estimate (native/engine/src/gguf.cpp): round the FIRST
// dim up to the block size, multiply the rest, divide by the block size,
// multiply the type size. Every step is overflow-checked; an unknown
// GGML type, zero dims or an overflow yield 0 = "unknown" — never a
// guess. dims[0] is the fastest-varying dimension, exactly as in GGUF.
func TensorBytesEstimate(ggmlType uint32, dims []uint64) uint64 {
	blockSize, typeSize, ok := ggmlTypeTraits(ggmlType)
	if !ok || len(dims) == 0 || len(dims) > ggufMaxTensorDims {
		return 0
	}

	// d0 padded up to the block size.
	d0 := dims[0]
	pad := uint64(blockSize) - 1
	if d0 > ^uint64(0)-pad {
		return 0
	}
	d0Padded := ((d0 + pad) / uint64(blockSize)) * uint64(blockSize)

	elements := d0Padded
	for _, d := range dims[1:] {
		if !ggufMulU64Checked(elements, d, &elements) {
			return 0
		}
	}

	if elements%uint64(blockSize) != 0 {
		return 0
	}
	blocks := elements / uint64(blockSize)

	var bytes uint64
	if !ggufMulU64Checked(blocks, uint64(typeSize), &bytes) {
		return 0
	}
	return bytes
}
