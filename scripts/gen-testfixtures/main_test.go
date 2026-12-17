package main

import (
	"bytes"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// fixtureFiles are the five deterministic artifacts the retired
// native/engine/tests/reference/make_fixture.py generated (and whose
// committed copies are the migration oracle for this Go replacement).
var fixtureFiles = []string{
	"tiny-llama-f32.gguf",
	"tiny-llama-slow.gguf",
	"tiny-llama-app.gguf",
	"tiny-llama-ref.json",
	"tiny-llama-ref.txt",
}

// TestByteParityWithCommittedFixtures regenerates every fixture into a
// temp directory and compares it BYTE FOR BYTE against the committed
// native/engine/tests/fixtures copy. The retired Python generator
// produced those committed files (verified byte-identical across two
// machines), so byte identity here is the strongest possible proof that
// the pure-Go replacement preserved the exact GGUF layout, float32
// storage, fp16 K/V semantics, float64 reference math, JSON repr
// formatting and %.9g flat-text formatting.
func TestByteParityWithCommittedFixtures(t *testing.T) {
	committed := filepath.Join("..", "..", "native", "engine", "tests", "fixtures")
	for _, f := range fixtureFiles {
		if _, err := os.Stat(filepath.Join(committed, f)); err != nil {
			t.Skipf("committed fixture %s missing (%v) — regenerate it and re-run", f, err)
		}
	}

	out := t.TempDir()
	cmd := exec.Command("go", "run", ".", "-out", out)
	cmd.Dir = "."
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("generation failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}

	for _, f := range fixtureFiles {
		got, err := os.ReadFile(filepath.Join(out, f))
		if err != nil {
			t.Fatalf("generated %s missing: %v", f, err)
		}
		want, err := os.ReadFile(filepath.Join(committed, f))
		if err != nil {
			t.Fatalf("committed %s missing: %v", f, err)
		}
		if !bytes.Equal(got, want) {
			// Locate the first divergence for an actionable message.
			i := 0
			for i < len(got) && i < len(want) && got[i] == want[i] {
				i++
			}
			t.Errorf("%s: BYTE PARITY BROKEN at offset %d (generated %d bytes, committed %d bytes)", f, i, len(got), len(want))
		}
	}
}

// TestArgmaxMatchesReference pins the greedy-sampling target the C++
// forward tests assert on.
func TestArgmaxMatchesReference(t *testing.T) {
	_, argmax, text := computeStages()
	if argmax != 26 || text != "w" {
		t.Errorf("argmax = %d (%q), want 26 (\"w\") — the committed reference fixtures pin token 26", argmax, text)
	}
}

// TestFP16RoundTrip pins the bit-exact float16 semantics the engine's
// KV cache relies on.
func TestFP16RoundTrip(t *testing.T) {
	cases := []struct {
		in   float32
		want float32
	}{
		{0.0, 0.0},
		{1.0, 1.0},
		{-1.0, -1.0},
		{0.5, 0.5},
		{65504.0, 65504.0},              // max normal f16
		{65520.0, float32(math.Inf(1))}, // overflow -> +inf
		{-65520.0, float32(math.Inf(-1))},
		{5.9604644775390625e-08, 5.9604644775390625e-08}, // min subnormal (2^-24)
		{1.0009765625, 1.0009765625},                     // 1.0 + 2^-10 (representable)
		{1.00048828125, 1.0},                             // exact midpoint 1.0 + 2^-11 -> ties to even -> 1.0
		{1.000732421875, 1.0009765625},                   // above midpoint -> rounds up
	}
	for _, tc := range cases {
		got := fp16RoundTrip(tc.in)
		if math.IsNaN(float64(tc.want)) {
			if !math.IsNaN(float64(got)) {
				t.Errorf("fp16RoundTrip(%v) = %v, want NaN", tc.in, got)
			}
			continue
		}
		if got != tc.want {
			t.Errorf("fp16RoundTrip(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	// The 2^-25 case: exactly half of the minimal subnormal — ties to
	// even collapses to 0 (2^-24's mantissa is even=0... 0 is even).
	if got := fp16RoundTrip(2.9802322e-08); got != 0 {
		// numpy rounds 2^-25 to 0 (ties-to-even with k=0 even); accept
		// only the two legitimate grid outcomes and pin the exact one.
		t.Errorf("fp16RoundTrip(2^-25-ish) = %v, want 0 (ties-to-even on the subnormal grid)", got)
	}
	if got := fp16RoundTrip(float32(math.NaN())); !math.IsNaN(float64(got)) {
		t.Errorf("NaN must stay NaN, got %v", got)
	}
	if got := fp16RoundTrip(float32(math.Inf(1))); !math.IsInf(float64(got), 1) {
		t.Errorf("+Inf must stay +Inf, got %v", got)
	}
}

// TestPyFloatRepr pins the CPython repr() formatting the reference JSON
// depends on (the committed tiny-llama-ref.json was written by
// json.dump, whose floats go through repr()).
func TestPyFloatRepr(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{1e-5, "1e-05"},
		{0.0001, "0.0001"},
		{10000.0, "10000.0"},
		{0.5, "0.5"},
		{-0.2606644034385681, "-0.2606644034385681"},
		{1e16, "1e+16"},
		{1e15, "1000000000000000.0"},
		{1234567.0, "1234567.0"},
		{0.0, "0.0"},
		{math.Copysign(0, -1), "-0.0"},
		{3.141592653589793, "3.141592653589793"},
	}
	for _, tc := range cases {
		if got := pyFloatRepr(tc.in); got != tc.want {
			t.Errorf("pyFloatRepr(%v) = %q, want %q (CPython repr parity)", tc.in, got, tc.want)
		}
	}
}

// TestPyFormatG9 pins the "%.9g" flat-text formatting.
func TestPyFormatG9(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{10000.0, "10000"},
		{1e-5, "1e-05"},
		{0.00451660156, "0.00451660156"},
		{32.0, "32"},
		{-0.0233154297, "-0.0233154297"},
	}
	for _, tc := range cases {
		if got := pyFormatG9(tc.in); got != tc.want {
			t.Errorf("pyFormatG9(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
