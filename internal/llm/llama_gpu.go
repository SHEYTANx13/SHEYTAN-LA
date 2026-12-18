// llama_gpu.go — device/GPU decisions: deterministic device selection,
// auto offload, provable GPU execution and Vulkan backend detection.
// Split verbatim from llama.go (same package, zero API changes).

package llm

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/accelerator"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/updater"
)

// deterministicDevice returns the ENGINE-ENUMERATED device the launcher
// should pass via --device for deterministic accelerator selection
// (v1.2.6 continuation). ok=false whenever the selection cannot be made
// from the engine's OWN enumeration — an inferred hardware name is never
// substituted (fail-closed: without enumeration evidence the engine keeps
// its default device choice, exactly like every release before this).
//
// Selection rule: the enumerated device with the MOST reported memory
// (multi-GPU machines: the discrete accelerator beats the integrated one).
// The device string is the engine's own backend name (e.g. "Vulkan0").
func (s *LlamaServer) deterministicDevice(cfg *config.Config) (string, bool) {
	bin := cfg.LlamaBinPath
	if bin == "" {
		bin = filepath.Join(cfg.DataDir, "bin", llamaBinaryName())
	}

	devices, supported, err := EnumerateEngineDevices(bin)
	if err != nil || !supported || len(devices) == 0 {
		return "", false
	}

	best := devices[0]
	for _, d := range devices[1:] {
		if d.TotalMB > best.TotalMB {
			best = d
		}
	}

	if best.Backend == "" {
		return "", false
	}

	logging.Default().Info("engine",
		"deterministic device selection: --device %s (%s, %d MB, %d enumerated)",
		best.Backend, best.Name, best.TotalMB, len(devices))

	return best.Backend, true
}

// autoGPUOffload decides whether AUTO may turn on GPU offload
// (--n-gpu-layers 99) for THIS launch. v1.8.6 TRUTH MODEL:
//
//	GPU detected ≠ GPU available ≠ GPU selected ≠ GPU executed ≠ GPU verified
//
// Two very different modes:
//
//   - CANDIDATE PROVING (s.gpuCandidateProving, set only inside the
//     bounded variant transaction while the verification hook runs):
//     enumeration/selection evidence MAY enable offload — the
//     transaction's autoProbeVerify hook then REQUIRES real generation
//     AND the measured offload line, so an enumeration-only candidate
//     still cannot commit. This is exactly "a candidate transaction may
//     temporarily boot Vulkan to prove it".
//
//   - NORMAL SERVING: offload is enabled ONLY by PROVEN execution —
//     the CURRENT boot's measured offload line, or a still-valid
//     persisted GPU execution receipt (the committed bounded
//     transaction outcome, engine-tag+variant identity-checked).
//     Enumeration alone and DLL presence are NOT sufficient: AUTO stays
//     CPU-safe until the accelerator has actually been proven.
//
// Manual configuration is untouched by this function: an explicit
// cfg.LLM.NumGPU > 0 is applied verbatim in buildArgs (the user's own
// posture), and CPU-forced mode (accelerator profile CPU) never enables
// auto-offload because the CPU profile is checked by the launcher first.
func (s *LlamaServer) autoGPUOffload(cfg *config.Config) bool {
	if !cfg.GPUAutoOffload {
		return false
	}

	// v1.8.6: the CPU-forced profile stays CPU — exactly as before, and
	// now enforced at the launcher too (a CPU request with a stale
	// gpuAutoOffload=true must not silently serve GPU).
	if accelerator.NormalizeRequested(cfg.Accelerator) == accelerator.RequestCPU {
		logging.Default().Info("engine",
			"GPU offload OFF: the requested accelerator profile is CPU (forced) — AUTO honors it")
		return false
	}

	if s.gpuProvingActive() {
		ok := s.provisionableGPUPresent(cfg)
		logging.Default().Info("engine",
			"GPU offload ON (candidate proving): selection evidence present — the transaction's verification hook requires the measured offload line before commit")
		return ok
	}

	if proven, why := s.gpuExecutionProven(cfg); proven {
		logging.Default().Info("engine",
			"GPU offload ON: proven GPU execution (%s)", why)
		return true
	}

	// Enumeration or DLL presence alone: AUTO stays CPU-safe — the
	// honest posture until real execution evidence exists.
	logging.Default().Info("engine",
		"GPU offload OFF: no proven GPU execution for this engine identity (enumeration/DLL presence is selection evidence, not execution proof) — AUTO stays CPU-safe")
	return false
}

// gpuProvingActive reports whether the current launch happens inside a
// bounded GPU candidate verification transaction.
func (s *LlamaServer) gpuProvingActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gpuCandidateProving
}

// provisionableGPUPresent reports SELECTION-level evidence: the engine
// enumerated at least one device, or the current boot already measured
// offload, or the documented enumeration-unsupported DLL fallback. Valid
// for candidate proving ONLY — never for a verified serving claim.
func (s *LlamaServer) provisionableGPUPresent(cfg *config.Config) bool {
	bin := cfg.LlamaBinPath
	if bin == "" {
		bin = filepath.Join(cfg.DataDir, "bin", llamaBinaryName())
	}

	devices, supported, err := EnumerateEngineDevices(bin)

	switch {
	case err == nil && supported && len(devices) > 0:
		return true
	case s.OffloadEvidence() != "":
		return true
	case err == nil && !supported && s.hasVulkanBackend(cfg):
		return true
	default:
		if err != nil {
			logging.Default().Warn("engine", "device enumeration failed: %v", err)
		}
		return false
	}
}

// gpuExecutionProven reports whether GPU execution is PROVEN for the
// CURRENT engine identity — the only basis a normal AUTO serving launch
// may enable GPU offload:
//
//  1. the CURRENT boot printed a measured offload line (the strongest
//     per-boot proof — refreshed on every model load); or
//  2. a persisted, still-valid GPU execution receipt exists: the
//     committed bounded transaction outcome whose engine tag and variant
//     still match the installed engine (stale receipts are rejected —
//     never verify one binary and serve another).
//
// Enumeration and DLL presence are deliberately absent: they are
// selection evidence, not execution proof.
func (s *LlamaServer) gpuExecutionProven(cfg *config.Config) (bool, string) {
	if evidence := s.OffloadEvidence(); evidence != "" {
		return true, "current-boot measured offload line: " + evidence
	}

	st, ok := LoadGPUProbeState(cfg)
	if ok && st.Status == GPUProbeStatusVerified {
		tag := updater.InstalledEngineTag(cfg)
		variant := string(updater.InstalledEngineVariant(cfg))

		receipt := accelerator.ExecutionReceipt{
			Kind:      accelerator.ReceiptKindVerifiedProbe,
			Line:      st.Evidence,
			EngineTag: st.EngineTag,
			Variant:   st.Variant,
			Device:    st.Device,
			Model:     st.Model,
			Status:    st.Status,
		}

		if receipt.ValidFor(tag, variant) {
			return true, fmt.Sprintf(
				"committed GPU execution receipt for engine %s/%s (device %q, evidence %q)",
				st.EngineTag, st.Variant, st.Device, st.Evidence)
		}

		logging.Default().Info("engine",
			"persisted GPU probe receipt is stale for the current engine identity (%s/%s vs receipt %s/%s) — GPU execution unproven until re-proven",
			tag, variant, st.EngineTag, st.Variant)
	}

	return false, ""
}

func (s *LlamaServer) hasVulkanBackend(cfg *config.Config) bool {
	return VulkanAvailable(cfg)
}

// VulkanAvailable reports whether a Vulkan backend sits beside the engine
// binary named by cfg (v1.2.0: shared with the hardware intelligence layer
// so GPU-posture recommendations rest on the same evidence as launch).
func VulkanAvailable(cfg *config.Config) bool {
	bin := cfg.LlamaBinPath

	if bin == "" {
		bin = filepath.Join(
			cfg.DataDir,
			"bin",
			llamaBinaryName(),
		)
	}

	if _, err := os.Stat(
		filepath.Join(
			filepath.Dir(bin),
			"ggml-vulkan.dll",
		),
	); err == nil {
		return true
	}

	if runtime.GOOS != "windows" {
		if _, err := os.Stat(
			filepath.Join(
				filepath.Dir(bin),
				"libggml-vulkan.so",
			),
		); err == nil {
			return true
		}
	}

	return false
}
