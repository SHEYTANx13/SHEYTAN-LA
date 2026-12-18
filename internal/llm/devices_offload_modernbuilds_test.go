package llm

// devices_offload_b13408_test.go — the 2026-12-18 Vulkan false-rollback
// regression class: llama.cpp b13408-class builds report GPU execution
// with DEVICE-attributed lines ("... to Vulkan0"), the fit-planner line
// ("llama_params_fit_impl: ... n_gpu_layers = 25") and aggregate tensor
// layer assignments ("load_tensors: 25 layers assigned to device
// Vulkan0") instead of only the historical literal "GPU" wording. The
// parser must accept every real non-zero GPU attribution and keep
// rejecting every CPU attribution and 0-count line (never fake proof).
import (
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
)

func TestParseOffloadLineB13408DeviceAttribution(t *testing.T) {
	cases := map[string]struct {
		line string
		want string
		ok   bool
	}{
		// The exact defect shape: real offload on a Vulkan device, no
		// literal "gpu" token — the pre-fix parser rejected this line and
		// the AUTO probe rolled back a VERIFIED GPU execution.
		"vulkan offload": {"offloaded 25/25 layers to Vulkan0", "offloaded 25/25 layers to Vulkan0", true},
		"prefixed vulkan": {
			"load_tensors: offloaded 25/25 layers to Vulkan0",
			"offloaded 25/25 layers to Vulkan0", true,
		},
		"cuda offload":  {"llm_load_tensors: offloaded 33/33 layers to CUDA0", "offloaded 33/33 layers to CUDA0", true},
		"metal offload": {"load_tensors: offloaded 28/28 layers to Metal", "offloaded 28/28 layers to Metal", true},

		// The fit-planner vocabulary.
		"fit plan vulkan": {
			"llama_params_fit_impl: n_gpu_layers = 25 (device Vulkan0)",
			"llama_params_fit_impl: n_gpu_layers = 25 (device Vulkan0)", true,
		},
		"fit plan zero": {"llama_params_fit_impl: n_gpu_layers = 0 (device Vulkan0)", "", false},
		"fit plan no count": {
			"llama_params_fit_impl: device Vulkan0 selected", "", false,
		},

		// The aggregate tensor layer-assignment vocabulary.
		"assigned layers vulkan": {
			"load_tensors: 25 layers assigned to device Vulkan0",
			"load_tensors: 25 layers assigned to device Vulkan0", true,
		},
		"assigned layers cuda": {
			"load_tensors: 12 layers assigned to device CUDA0",
			"load_tensors: 12 layers assigned to device CUDA0", true,
		},
		"assigned zero layers": {
			"load_tensors: 0 layers assigned to device Vulkan0", "", false,
		},
		"per-tensor line (no aggregate count)": {
			"load_tensors: tensor blk.0.attn_q.weight buffered to Vulkan0", "", false,
		},
		"per-index layer mention (no volume)": {
			"load_tensors: layer 5 assigned to device Vulkan0", "", false,
		},

		// Honesty invariants that must survive the vocabulary extension.
		"zero count vulkan": {"offloaded 0/25 layers to Vulkan0", "", false},
		"cpu only vulkan-adjacent": {
			"offloaded 33/33 layers to CPU", "", false,
		},
		"cpu with device word": {
			"load_tensors: 33 layers assigned to device CPU", "", false,
		},
		"no backend token": {"offloaded 25/25 layers", "", false},
	}

	for name, tc := range cases {
		got, ok := ParseOffloadLine(tc.line)

		if ok != tc.ok {
			t.Fatalf("%s: ok = %t, want %t (line %q)", name, ok, tc.ok, tc.line)
		}

		if ok && got != tc.want {
			t.Fatalf("%s: evidence = %q, want %q", name, got, tc.want)
		}
	}
}

// The 2026-12-18 false rollback ran the FULL probe: a real generation
// succeeded on the Vulkan candidate, then the evidence check read an
// empty OffloadEvidence. The end-to-end collector path (ObserveEngineLine
// → OffloadEvidence) must now carry the device-attributed line.
func TestObserveEngineLineRecordsB13408VulkanEvidence(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()

	s := NewLlamaServer(config.NewSource(cfg))

	s.ObserveEngineLine("load_tensors: Vulkan0: Intel(R) Arc(TM) Graphics — device enumerated")
	s.ObserveEngineLine("load_tensors: offloaded 25/25 layers to Vulkan0")

	ev := s.OffloadEvidence()
	if !strings.Contains(ev, "offloaded 25/25 layers to Vulkan0") {
		t.Fatalf("b13408 Vulkan offload evidence not captured: %q", ev)
	}

	// The strongest-evidence sticky rule still holds: a later weaker line
	// (0-count or CPU) must never clobber the captured proof.
	s.ObserveEngineLine("offloaded 0/25 layers to Vulkan0")

	if ev := s.OffloadEvidence(); !strings.Contains(ev, "offloaded 25/25") {
		t.Fatalf("evidence clobbered by a 0-count line: %q", ev)
	}
}
