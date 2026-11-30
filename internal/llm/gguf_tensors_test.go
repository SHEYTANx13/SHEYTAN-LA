package llm

// gguf_tensors_test.go — parity and hostile-input coverage for the GGUF
// tensor-table layer rewritten from the C++ native engine
// (native/engine/src/gguf.cpp) into Go.
//
// The parity vectors are computed BY HAND from the C++ formulas:
//
//      ggml_nbytes: d0 padded up to block_size × rest ÷ block_size × type_size
//      data section: header end aligned up to general.alignment (default 32)
//      derived parameters: Σ Π(dims) over the tensor table
//
// plus the C++ parser's fail-closed verdicts (zero dim, dim-count bound,
// offset outside the data section, size past the data end, invalid
// alignment).

import (
	"os"
	"path/filepath"
	"testing"
)

// putGGUFSynth builds a minimal structurally complete GGUF image:
// version 3, the given tensors, the given extra metadata kv pairs, and
// `dataBytes` bytes of (zero) tensor payload after the aligned header.
func putGGUFSynth(t *testing.T, kvs [][2]string, tensors []ggufTensorFacts, dataBytes int64) []byte {
	t.Helper()

	var b []byte
	putU32 := func(v uint32) {
		b = append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	}
	putU64 := func(v uint64) {
		for i := 0; i < 8; i++ {
			b = append(b, byte(v>>(8*i)))
		}
	}
	putStr := func(s string) {
		putU64(uint64(len(s)))
		b = append(b, s...)
	}

	b = append(b, ggufMagic...)
	putU32(3)                    // version
	putU64(uint64(len(tensors))) // tensor count
	putU64(uint64(len(kvs)))     // kv count

	for _, kv := range kvs {
		putStr(kv[0])
		putU32(8) // type string
		putStr(kv[1])
	}

	for _, t := range tensors {
		putStr(t.name)
		putU32(t.nDims)
		// A hostile dim count can exceed the fixed array — write only the
		// stored dims; the parser rejects the count before reading them.
		nWrite := t.nDims
		if nWrite > uint32(len(t.dims)) {
			nWrite = uint32(len(t.dims))
		}
		for d := uint32(0); d < nWrite; d++ {
			putU64(t.dims[d])
		}
		putU32(t.ggmlTyp)
		putU64(t.offset)
	}

	// Pad to the default 32-byte alignment, then the data section.
	for int64(len(b))%ggufDefaultAlign != 0 {
		b = append(b, 0)
	}
	b = append(b, make([]byte, dataBytes)...)
	return b
}

// TestTensorBytesEstimateParity pins the ggml_nbytes formula against
// hand-computed vectors from the C++ table.
func TestTensorBytesEstimateParity(t *testing.T) {
	cases := []struct {
		name string
		typ  uint32
		dims []uint64
		want uint64
	}{
		// F32 (block 1, size 4): 4×4 → 16 × 4 = 64 bytes.
		{"f32 4x4", 0, []uint64{4, 4}, 64},
		// F16 (block 1, size 2): 4096 → 4096 × 2 = 8192 bytes.
		{"f16 4096", 1, []uint64{4096}, 8192},
		// Q4_0 (block 32, size 18): 4096×4096 → 4096/32=128 blocks/row,
		// 128×4096=524288 blocks × 18 = 9437184 bytes.
		{"q4_0 4096x4096", 2, []uint64{4096, 4096}, 9437184},
		// Q8_0 (block 32, size 34): 4096 → 128 blocks × 34 = 4352 bytes.
		{"q8_0 4096", 8, []uint64{4096}, 4352},
		// Q4_K (block 256, size 144): 512×512 → (512/256)×512 = 1024
		// blocks × 144 = 147456 bytes.
		{"q4_k 512x512", 12, []uint64{512, 512}, 147456},
		// d0 padding: Q4_0 with d0=33 → padded to 64; 64×2 dims=2 rows →
		// 2 rows... dims {33, 2}: d0→64, elements=64×2=128, blocks=4,
		// bytes=4×18=72.
		{"q4_0 d0 padded", 2, []uint64{33, 2}, 72},
		// Unknown GGML type (31) → 0 = unknown, never a guess.
		{"unknown type", 31, []uint64{64}, 0},
		// Overflowing element count → 0.
		{"overflow", 0, []uint64{^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0)}, 0},
	}
	for _, tc := range cases {
		if got := TensorBytesEstimate(tc.typ, tc.dims); got != tc.want {
			t.Errorf("%s: TensorBytesEstimate = %d, want %d", tc.name, got, tc.want)
		}
	}
	// Dim-count bound: 9 dims exceeds kMaxTensorDims (8).
	dims := make([]uint64, 9)
	if got := TensorBytesEstimate(0, dims); got != 0 {
		t.Errorf("9 dims: got %d, want 0", got)
	}
}

// TestReadModelCardTensorFacts pins the full card walk: two real tensor
// entries, the data-section boundary, the derived parameter count and
// the explicit-scalar precedence.
func TestReadModelCardTensorFacts(t *testing.T) {
	dir := t.TempDir()

	// tok.weight: F32 8×4 → 32 elements × 4 = 128 bytes at offset 0.
	// out.weight: Q8_0 32 → 1 block × 34 = 34 bytes at offset 128.
	tensors := []ggufTensorFacts{
		{name: "tok.weight", nDims: 2, dims: [8]uint64{8, 4}, ggmlTyp: 0, offset: 0},
		{name: "out.weight", nDims: 1, dims: [8]uint64{32}, ggmlTyp: 8, offset: 128},
	}
	img := putGGUFSynth(t, [][2]string{{"general.architecture", "llama"}}, tensors, 512)

	path := filepath.Join(dir, "synth.gguf")
	if err := os.WriteFile(path, img, 0o644); err != nil {
		t.Fatal(err)
	}

	card, err := ReadModelCard(path)
	if err != nil {
		t.Fatalf("ReadModelCard: %v", err)
	}
	if card.TensorCount != 2 {
		t.Fatalf("TensorCount = %d, want 2", card.TensorCount)
	}
	// Weights = the whole data section on disk (512 bytes), NOT the sum
	// of the estimates — the honest on-disk payload size.
	if card.WeightsBytes != 512 {
		t.Fatalf("WeightsBytes = %d, want 512", card.WeightsBytes)
	}
	// Derived parameters: 8×4 + 32 = 64. No explicit parameter_count key.
	if card.ParamsCount != 64 {
		t.Fatalf("ParamsCount = %d, want 64 (derived)", card.ParamsCount)
	}
	if card.Arch != "llama" {
		t.Fatalf("Arch = %q, want llama", card.Arch)
	}
}

// TestReadModelCardHostileTensorTable pins the C++ parser's fail-closed
// verdicts against hostile tensor tables: every case must be REFUSED.
func TestReadModelCardHostileTensorTable(t *testing.T) {
	cases := []struct {
		name    string
		kvs     [][2]string
		tensors []ggufTensorFacts
		data    int64
	}{
		{
			name:    "zero dim",
			tensors: []ggufTensorFacts{{name: "t", nDims: 1, dims: [8]uint64{0}, ggmlTyp: 0, offset: 0}},
			data:    512,
		},
		{
			name:    "dim count over bound (9 > 8)",
			tensors: []ggufTensorFacts{{name: "t", nDims: 9}},
			data:    512,
		},
		{
			name:    "dims overflow",
			tensors: []ggufTensorFacts{{name: "t", nDims: 3, dims: [8]uint64{^uint64(0), ^uint64(0), ^uint64(0)}, ggmlTyp: 0, offset: 0}},
			data:    512,
		},
		{
			name:    "offset outside data section",
			tensors: []ggufTensorFacts{{name: "t", nDims: 1, dims: [8]uint64{64}, ggmlTyp: 0, offset: 600}},
			data:    512,
		},
		{
			name:    "size past data end",
			tensors: []ggufTensorFacts{{name: "t", nDims: 1, dims: [8]uint64{64}, ggmlTyp: 0, offset: 500}},
			data:    512,
		},
		{
			name: "invalid alignment (not a power of two)",
			kvs:  [][2]string{{"general.alignment", "xxxx"}}, // replaced below
			data: 512,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kvs := tc.kvs
			if tc.name == "invalid alignment (not a power of two)" {
				// general.alignment is a uint32 kv — build it explicitly.
				var b []byte
				putU32 := func(v uint32) { b = append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24)) }
				putU64 := func(v uint64) {
					for i := 0; i < 8; i++ {
						b = append(b, byte(v>>(8*i)))
					}
				}
				b = append(b, ggufMagic...)
				putU32(3)
				putU64(0)
				putU64(1)
				putU64(uint64(len("general.alignment")))
				b = append(b, "general.alignment"...)
				putU32(4) // uint32
				putU32(3) // 3 is not a power of two
				for int64(len(b))%32 != 0 {
					b = append(b, 0)
				}
				b = append(b, make([]byte, 512)...)
				path := filepath.Join(t.TempDir(), "bad-align.gguf")
				if err := os.WriteFile(path, b, 0o644); err != nil {
					t.Fatal(err)
				}
				if _, err := ReadModelCard(path); err == nil {
					t.Fatal("invalid alignment must be refused")
				}
				return
			}

			img := putGGUFSynth(t, kvs, tc.tensors, tc.data)
			path := filepath.Join(t.TempDir(), "hostile.gguf")
			if err := os.WriteFile(path, img, 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadModelCard(path); err == nil {
				t.Fatalf("hostile tensor table (%s) must be refused", tc.name)
			}
		})
	}
}

// TestReadModelCardEmptyTensorName pins the empty-name refusal (C++:
// "empty tensor name at entry i").
func TestReadModelCardEmptyTensorName(t *testing.T) {
	img := putGGUFSynth(t, nil, []ggufTensorFacts{{name: "", nDims: 1, dims: [8]uint64{64}, ggmlTyp: 0, offset: 0}}, 512)
	path := filepath.Join(t.TempDir(), "empty-name.gguf")
	if err := os.WriteFile(path, img, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadModelCard(path); err == nil {
		t.Fatal("empty tensor name must be refused")
	}
}
