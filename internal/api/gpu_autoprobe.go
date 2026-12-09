package api

// gpu_autoprobe.go — v1.7.2 (P0, §4/§9): the AUTO GPU candidate
// bootstrap — the ELIGIBILITY side.
//
// The llm side (internal/llm/variant_auto.go) owns the bounded transaction
// state; THIS side owns the "may AUTO consider a Vulkan candidate at all
// right now?" decision. Every gate is evidence-based and every skip is
// recorded with its exact reason (deferrals are NOT persisted — only the
// llm side persists terminal outcomes, keyed by hardware+engine identity).
//
// The eligibility chain (all must hold):
//
//      AUTO requested (not CPU/GPU/NPU explicit, not remote)
//      → platform serves a Vulkan package (Windows x64)
//      → a host GPU is DETECTED (hardware probe — OS GPU detection only;
//        it is NOT Vulkan capability, NOT a device, NOT offload proof)
//      → GPU offload is not disabled by config
//      → a model is selected (the candidate must load a REAL GGUF)
//      → the installed engine is not already a verified-usable Vulkan engine
//      → no persisted failed probe for the current identity (bounded)
//      → no active run / no calibration in flight
//      → online
//      → FINAL PREFLIGHT passes (hard incompatibility or severe transient
//        pressure refuses the candidate)
//      → ONE bounded transaction through the existing variant authority
//
// The trigger runs strictly AFTER the startup maintenance gate completes
// (never racing the maintenance transaction or the prewarm release), in
// the background — app startup never blocks on it.

import (
	"context"
	"runtime"
	"strings"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/accelerator"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/hardware"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/llm"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/netcheck"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/preflight"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/updater"
)

// autoProbeTimeout bounds the whole AUTO candidate attempt (download,
// swap, start, verification, rollback included).
const autoProbeTimeout = 20 * time.Minute

// autoProbeMaxAttempts bounds how many candidate transactions one boot
// may run (v1.11.4). The 2026-12-05 session proved the starvation: the
// one-shot probe was deferred on EVERY boot because the engine
// auto-starts (prewarm) and a run becomes active before the candidate
// is ever tested, so the AUTO Vulkan candidate could never be proven.
const autoProbeMaxAttempts = 3

// autoProbeIdlePoll is how often the bounded retry waits re-check the
// transient blockers (a live run, a calibration in flight).
const autoProbeIdlePoll = 15 * time.Second

// autoProbeRetryWindow bounds the total WAITING for an idle maintenance
// window within one boot (the candidate transactions themselves are
// separately bounded by autoProbeTimeout).
const autoProbeRetryWindow = 30 * time.Minute

// maybeAutoProvisionVulkan is the AUTO GPU candidate bootstrap with a
// bounded in-boot retry (v1.11.4). It waits for the startup maintenance
// gate, evaluates eligibility, and runs at most autoProbeMaxAttempts
// bounded candidate transactions per server lifetime — a TRANSIENT
// blocker (a live generation, an in-flight calibration) re-arms the
// probe after an idle maintenance window instead of starving it until
// the next boot. A live generation is still NEVER interrupted: the
// variant transaction's own run-admission claim refuses at its
// destructive boundary and records the bounded deferral.
func (s *Server) maybeAutoProvisionVulkan(gateDone <-chan struct{}) {
	// Bound the wait for the maintenance gate: if maintenance hangs, the
	// probe is simply not run this boot (it is an optimization, never a
	// dependency).
	select {
	case <-gateDone:
	case <-time.After(10 * time.Minute):
		logging.Default().Warn("gpu", "AUTO Vulkan bootstrap skipped: the startup maintenance gate did not complete in time")
		return
	case <-s.engineStop:
		return
	}

	select {
	case <-s.engineStop:
		return
	default:
	}

	deadline := time.Now().Add(autoProbeRetryWindow)

	for attempt := 1; attempt <= autoProbeMaxAttempts; attempt++ {
		identity, eligible, reason, transient := s.autoVulkanEligibility()
		if !eligible {
			// v1.11.5 (2026-12-09 work order §C): the
			// no-model-selected deferral is honest, but it must
			// not starve AUTO for the whole boot when the user
			// selects a model minutes later (the 2026-12-08
			// runtime log: the candidate deferred at 04:30:16,
			// models imported at 04:30:57, the probe never
			// re-ran). Record the hunger; the model-selection
			// authority consumes it exactly once via
			// rearmAutoProbeAfterModelSelection — the re-runs
			// stay bounded (same attempts, same identity-bounded
			// failure state, every gate re-evaluated).
			if !transient && strings.HasPrefix(reason, noModelSelectedReasonPrefix) {
				s.autoProbeStarvedNoModel.Store(true)
				logging.Default().Info("gpu",
					"AUTO Vulkan candidate deferred (no model selected) — re-armed: the probe re-runs when a model is selected")
			}
			if !transient || attempt == autoProbeMaxAttempts {
				logging.Default().Info("gpu", "AUTO Vulkan candidate not considered this boot: %s", reason)
				return
			}
			if !s.waitForAutoProbeIdle(deadline) {
				logging.Default().Info("gpu",
					"AUTO Vulkan candidate: no idle maintenance window opened within %s (a run or a calibration stayed active) — re-armed for the next boot",
					autoProbeRetryWindow)
				return
			}
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), autoProbeTimeout)

		select {
		case <-s.engineStop:
			cancel()
			return
		case <-ctx.Done():
			cancel()
			return
		default:
		}

		outcome := s.llama.AutoProvisionVulkanIfWorthy(ctx, identity)
		cancel()

		if outcome.Err != nil {
			// The transaction already rolled back, persisted the bounded
			// failure, and told the exact truth in the logs — this line is
			// the aggregated app-level record.
			logging.Default().Warn("gpu", "AUTO Vulkan candidate transaction failed — CPU posture remains the honest fallback (%v)", outcome.Err)
			return
		}
		if outcome.Skipped {
			if outcome.Deferred {
				if attempt == autoProbeMaxAttempts {
					logging.Default().Info("gpu",
						"AUTO Vulkan candidate skipped: %s (bounded: %d attempts this boot — re-armed for the next boot)",
						outcome.Note, autoProbeMaxAttempts)
					return
				}
				logging.Default().Info("gpu",
					"AUTO Vulkan candidate deferred by a live run — waiting for an idle maintenance window and retrying this boot (attempt %d of %d)",
					attempt, autoProbeMaxAttempts)
				if !s.waitForAutoProbeIdle(deadline) {
					logging.Default().Info("gpu",
						"AUTO Vulkan candidate: no idle maintenance window opened within %s (a run or a calibration stayed active) — re-armed for the next boot",
						autoProbeRetryWindow)
					return
				}
				continue
			}
			logging.Default().Info("gpu", "AUTO Vulkan candidate skipped: %s", outcome.Note)
			return
		}
		logging.Default().Info("gpu", "AUTO Vulkan candidate committed: %s", outcome.Note)
		return
	}
}

// noModelSelectedReasonPrefix is the exact eligibility-reason prefix the
// no-model gate reports (autoVulkanEligibility). The starvation marker
// matches THIS gate only — every other deferral is a decision about this
// boot's hardware/configuration and is not re-armed by a selection.
const noModelSelectedReasonPrefix = "no model selected"

// rearmAutoProbeAfterModelSelection re-runs the AUTO Vulkan bootstrap
// when — and ONLY when — this boot's probe deferred specifically because
// no model was selected at probe time. Called by the model-selection
// authority after a successful selection config apply; the re-runs ride
// the SAME bounded machinery as the boot-time probe (autoProbeMaxAttempts
// attempts, the idle-window wait, the identity-bounded failure state) and
// re-evaluate every eligibility gate, so an ineligible candidate refuses
// again with its exact reason instead of spinning.
func (s *Server) rearmAutoProbeAfterModelSelection() {
	if !s.autoProbeStarvedNoModel.CompareAndSwap(true, false) {
		return // never starved this boot, or already re-armed
	}

	gate := s.autoProbeGate
	if gate == nil {
		return // no boot-time gate recorded — nothing to re-arm
	}

	logging.Default().Info("gpu",
		"model selected — re-arming the deferred AUTO Vulkan candidate probe (same bounded eligibility gates)")

	go s.maybeAutoProvisionVulkan(gate)
}

// waitForAutoProbeIdle waits, bounded by `deadline`, for the TRANSIENT
// eligibility blockers to clear (no active run, no calibration in
// flight). Returns false when the window expired or the engine stopped —
// the caller gives up honestly and re-arms for the next boot.
func (s *Server) waitForAutoProbeIdle(deadline time.Time) bool {
	for {
		if !s.anyRunActive() && !s.calibrating.Load() {
			return true
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false
		}

		wait := autoProbeIdlePoll
		if remaining < wait {
			wait = remaining
		}

		select {
		case <-time.After(wait):
		case <-s.engineStop:
			return false
		}
	}
}

// autoVulkanEligibility evaluates every gate and returns the probe
// identity with a distinct skip reason per failed gate. The fourth value
// reports whether the blocker is TRANSIENT (a live run, an in-flight
// calibration) — the only reasons the bounded in-boot retry re-arms on
// (v1.11.4); every other reason is a decision about this hardware,
// configuration or identity and retrying it inside one boot would only
// spin.
func (s *Server) autoVulkanEligibility() (identity string, eligible bool, reason string, transient bool) {
	cfg := s.src.Load()

	// Requested profile must be AUTO (the explicit GPU profile goes
	// through the user-facing provisioning surface; CPU/NPU never
	// bootstraps a Vulkan candidate).
	if accelerator.NormalizeRequested(cfg.Accelerator) != accelerator.RequestAuto {
		return "", false, "requested accelerator profile is not AUTO", false
	}

	if cfg.IsRemote() {
		return "", false, "a remote inference provider is active", false
	}

	// Platform support matrix (Windows x64 serves the Vulkan prebuilt).
	if !updater.VariantSupported(updater.VariantVulkan) {
		return "", false, "no prebuilt Vulkan engine package for " + runtime.GOOS + "/" + runtime.GOARCH, false
	}

	// A REAL model must be loadable by the candidate.
	if strings.TrimSpace(cfg.Model) == "" {
		return "", false, "no model selected — the candidate verification needs a real GGUF to load", false
	}
	if _, err := llm.ResolveModelPath(cfg.ModelsDir, cfg.Model); err != nil {
		return "", false, "the selected model cannot be resolved: " + err.Error(), false
	}

	// GPU offload must not be disabled by configuration — a candidate
	// launched with zero offload can never produce offload evidence.
	//
	// v1.8.4 (P0-B): this gate now sees only an EXPLICIT OFF. The
	// pre-1.8.4 recommendation pipeline wrote gpuAutoOffload=false as a
	// derived posture ("CPU-only until a Vulkan engine build is
	// provisioned") that then landed here indistinguishable from a
	// user decision — the circularity that kept AUTO CPU-only forever.
	// config.Load repairs that derived state once (repairDerivedGPUPosture)
	// and every recommendation path stopped writing it, so a remaining
	// false posture under AUTO is a genuine user OFF and is respected
	// exactly as the explicit-OFF contract requires.
	if !cfg.GPUAutoOffload && cfg.LLM.NumGPU <= 0 {
		return "", false, "GPU offload is explicitly disabled in settings (numGPU=0, auto-offload off) — AUTO respects the user's explicit OFF and does not provision a GPU candidate", false
	}

	// No run may be interrupted by the package swap.
	if s.anyRunActive() {
		return "", false, "a run is active", true
	}
	if s.calibrating.Load() {
		return "", false, "an automatic calibration is in flight", true
	}

	if netcheck.IsOffline() {
		return "", false, "offline", false
	}

	// Host GPU detection — the hardware probe (deep facts when needed).
	// NOTE: a detected OS GPU is ONLY the entry ticket; it is not Vulkan
	// capability, not an enumerated device, and not offload proof.
	hw := hardware.Snapshot(cfg)
	if !hw.DeepReady {
		hw = hardware.Collect(cfg)
	}
	if !hw.HasGPU() {
		return "", false, "no host GPU detected by the hardware probe", false
	}

	// Identity fingerprint for the bounded state (OS/arch + GPU identity
	// + driver + engine tag + variant).
	identity = llm.GPUProbeIdentity(
		runtime.GOOS, runtime.GOARCH,
		updater.InstalledEngineTag(cfg),
		string(updater.VariantVulkan),
		hardwareGPUFingerprint(hw),
	)

	// Already a verified-usable Vulkan engine? Reuse, never re-probe:
	// the installed variant IS vulkan and the engine's own enumeration
	// still reports a usable Vulkan device.
	if updater.InstalledEngineVariant(cfg) == updater.VariantVulkan {
		bin := updater.EngineBinaryPath(cfg)
		devices, supported, err := llm.EnumerateEngineDevices(bin)
		if err == nil && supported && hasVulkanDevice(devices) {
			return identity, false,
				"the installed Vulkan engine still enumerates a usable Vulkan device — verified state reused, no candidate needed", false
		}
		// Vulcan variant installed but no usable device: the CPU posture
		// continues to serve (the Vulkan package is additive); a probe
		// cannot improve on it and is not repeated for this identity.
		if st := s.llama.AutoGPUProbeSnapshot(); st != nil && st.Identity == identity {
			return identity, false, "bounded: " + st.Status + " probe already recorded for this identity (" + st.Reason + ")", false
		}
		return identity, false,
			"the installed Vulkan engine currently enumerates no usable Vulkan device (driver/device state) — CPU fallback continues", false
	}

	// Persisted failed probe for the CURRENT identity → bounded skip
	// (the llm side re-checks too; this avoids even logging a request).
	if st := s.llama.AutoGPUProbeSnapshot(); st != nil &&
		st.Status == llm.GPUProbeStatusFailed && st.Identity == identity {
		return identity, false, "previous AUTO Vulkan candidate failed for the current hardware+engine identity — bounded, not retried: " + st.Reason, false
	}

	// FINAL PREFLIGHT — the existing authority evaluates the CURRENT
	// model/backend/resource combination. Hard incompatibility or severe
	// transient pressure refuses the candidate before any download.
	if s.stack != nil {
		report := s.stack.PreflightReport(0)
		switch report.Severity {
		case preflight.SeverityIncompatible:
			return identity, false, "final preflight: hard incompatibility (" + strings.Join(report.Reasons, "; ") + ")", false
		case preflight.SeverityCriticalPressure:
			return identity, false, "final preflight: severe resource pressure (" + strings.Join(report.Reasons, "; ") + ") — candidate deferred", false
		}
	}

	return identity, true, "", false
}

// hasVulkanDevice reports whether the engine's enumeration carries a
// Vulkan device.
func hasVulkanDevice(devices []accelerator.Device) bool {
	for _, d := range devices {
		if strings.HasPrefix(d.Backend, "Vulkan") {
			return true
		}
	}
	return false
}

// hardwareGPUFingerprint renders the GPU identity (name + driver when
// measurable) for the probe state key.
func hardwareGPUFingerprint(hw hardware.Profile) string {
	parts := make([]string, 0, len(hw.GPUs))
	for _, g := range hw.GPUs {
		p := g.Name
		if g.DriverVer != "" {
			p += " (driver " + g.DriverVer + ")"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, "; ")
}
