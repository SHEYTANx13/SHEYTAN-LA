// llama_engineupdate.go — managed engine updates: UpdateEngineNow and
// the staged-install variant transaction (download, verify, swap,
// rollback). Split verbatim from llama.go (same package, zero API
// changes).

package llm

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/downloader"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/englease"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/updater"
)

// UpdateEngineNow is the ENGINE-OWNED exclusive update operation
// (v1.3.6, spec §1/§2). It is the only way the updater touches engine
// files while this LlamaServer is alive: it holds switchMu for the WHOLE
// transaction so Start/Restart/prewarm can never interleave, stops the
// engine itself, installs the staged candidate through the ONE
// provisioning authority (updater), restarts the EXACT installed binary
// and verifies readiness before committing.
//
// UpdateEngineNow transaction (spec §7 — COMMIT and CLEANUP happen only
// after the installed binary is started and verified):
//
//	take lifecycle lock → STOP current engine →
//	stage+validate+swap (updater, deferred commit) → on failure:
//	restart last-known-good → on swap success: START exact installed
//	binary → verify ready → COMMIT tag + manifest + remove previous
//	package — or on startup failure: ROLLBACK (previous package
//	restored byte-for-byte) → restart last-known-good → RETURN ERROR
//	(never nil after an unverified engine, spec §13/§14).
//
// A download/install failure NEVER destroys the working installation:
// the previous binary stays on disk and is restarted.
func (s *LlamaServer) UpdateEngineNow(
	ctx context.Context,
	tag string,
	onProgress func(downloader.Progress),
) (string, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()

	// v1.3.6 (spec §16): hold the cross-process ownership lease for the
	// whole maintenance window — another SHEYTAN instance (or the CLI
	// updater) must never manage this installation concurrently. The
	// lease is re-entrant for this process.
	cfg := s.src.Load()

	lease, leaseErr := englease.Acquire(engineLeaseDir(cfg), englease.OwnerLease, "engine-owner")
	if leaseErr != nil {
		return "", fmt.Errorf("engine update refused: %w", leaseErr)
	}

	defer lease.Release()

	// v1.10.0 RUN-COORDINATION — EARLY advisory refusal (no claim
	// taken), the SAME semantics the variant transaction has had since
	// v1.9.4/v1.9.6: a run registered right now refuses the update
	// before ANYTHING happens — before the lifecycle stop, before the
	// install window, before any state transition. The registry read
	// is read-only here so this fast path can never leak a claim.
	if s.runActiveNow() {
		logging.Default().Warn("updater",
			"engine update refused: a run is active — the serving engine is never stopped under a live generation")

		return "", ErrEngineBusyWithRun
	}

	// v1.10.0 ADMISSION CLAIM — AT THE DESTRUCTIVE BOUNDARY. This
	// closes the standing v1.9.6 admission-seam gap: UpdateEngineNow
	// (the same-tag/scheduled update transaction) stopped the engine
	// WITHOUT the run-admission claim the variant transaction takes,
	// so a run could be admitted onto an engine that was about to be
	// stopped (or was down for the install window) instead of being
	// refused deterministically (HTTP 503, errEngineMutationInProgress).
	// The SAME claim primitives, the SAME balance-on-every-exit
	// discipline and the SAME live-verdict refusal semantics as
	// updateEngineVariantTx: the claim is taken atomically with the
	// live-run verdict here — immediately before the first destructive
	// step (the stop) — and released exactly once on every exit path.
	// Unlike the variant transaction there is NO claim-free download
	// window to protect: this transaction's install phase runs with
	// the engine already stopped, so the claim correctly spans the
	// whole window in which the product cannot serve. Callers treat
	// the refusal as a deferral (the AUTO probe pattern): a temporary
	// condition, never persisted as a bounded failure.
	s.mu.Lock()
	admission := s.admission
	s.mu.Unlock()

	if admission != nil {
		if live := admission.BeginEngineMutation(); live {
			logging.Default().Warn("updater",
				"engine update refused at its destructive boundary: a run is active — the serving engine is never stopped under a live generation")

			return "", ErrEngineBusyWithRun
		}

		s.mu.Lock()
		s.mutationClaimed = true
		s.mu.Unlock()

		defer func() {
			s.mu.Lock()
			s.mutationClaimed = false
			s.mu.Unlock()

			admission.EndEngineMutation()
		}()
	} else if s.runActiveNow() {
		// Historical seam (no admission authority — some tests,
		// headless): the destructive-boundary re-check alone closes
		// the between-checks registration race, exactly as the
		// variant transaction's nil-seam path does.
		logging.Default().Warn("updater",
			"engine update refused at its destructive boundary: a run is active — the serving engine is never stopped under a live generation")

		return "", ErrEngineBusyWithRun
	}

	wasRunning := s.IsRunning()

	s.mu.Lock()
	s.stopping = true // suppress the exit watcher's auto-restart during the swap
	s.mu.Unlock()

	if wasRunning {
		s.setState(StateUpdating)

		logging.Default().Info("updater", "stopping engine for transactional update to %s", tag)

		if err := s.Stop(); err != nil {
			s.mu.Lock()
			s.stopping = false
			s.mu.Unlock()

			return "", fmt.Errorf("stop engine before update: %w", err)
		}
	} else {
		s.setState(StateUpdating)
	}

	s.mu.Lock()
	s.stopping = false
	s.mu.Unlock()

	staged, err := s.runEngineInstall(ctx, cfg, tag, onProgress)

	if err != nil {
		// Rollback: the staged installer leaves the last-known-good
		// binary on disk untouched — restart it so the engine stays
		// usable (best effort; the error carries the real cause).
		logging.Default().Warn("updater",
			"engine update to %s failed (%v) — restarting last-known-good engine",
			tag, err)

		// NOTE: no setState(StateStarting) here — startLocked owns its
		// state transitions and its idempotence gate refuses to boot
		// when the state already says "starting".

		if startErr := s.startLocked(); startErr != nil {
			logging.Default().Warn("updater",
				"last-known-good restart also failed: %v", startErr)
		}

		return "", fmt.Errorf("install engine %s: %w", tag, err)
	}

	// NOTE: no setState(StateStarting) — startLocked performs the full
	// transition chain itself (starting → ready) and its entry gate
	// rejects a boot when the state already claims one is in flight.

	// START EXACT INSTALLED BINARY: startLocked resolves to the path
	// the staged installer just verified (cfg.LlamaBinPath is either
	// explicitly configured or defaults into the managed bin dir).
	if startErr := s.startLocked(); startErr != nil {
		// v1.3.6 (spec §13/§14): an installed-but-unverifiable engine is
		// NEVER reported as success. The transaction is not committed:
		// the previous package is restored byte-for-byte and restarted,
		// and the update returns an ERROR.
		logging.Default().Warn("updater",
			"engine %s installed but startup verification failed (%v) — rolling back to the previous package",
			tag, startErr)

		// v1.7.0: stop/reap any candidate remnant BEFORE the rollback
		// touches the bin tree (a no-op when startLocked's own failure
		// path already killed the child — but it also cancels an armed
		// watchdog, so a delayed auto-restart can never race the
		// rollback rename with a fresh process holding Windows locks).
		s.stopCandidateForRollback("startup-verification rollback")

		if probe := variantRollbackProbe; probe != nil {
			probe()
		}

		if rbErr := staged.Rollback(); rbErr != nil {
			logging.Default().Warn("updater",
				"rollback to previous engine package failed: %v", rbErr)

			if startErr2 := s.startLocked(); startErr2 != nil {
				logging.Default().Warn("updater",
					"last-known-good restart after failed rollback also failed: %v", startErr2)
			}

			s.setState(StateFailed)

			return "", fmt.Errorf(
				"engine %s installed but startup verification failed: %v; rollback also failed: %w",
				tag, startErr, rbErr,
			)
		}

		restartErr2 := s.startLocked()
		if restartErr2 != nil {
			logging.Default().Warn("updater",
				"last-known-good restart after rollback also failed: %v", restartErr2)

			// v1.7.0: failed is honest ONLY when nothing serves — a
			// successful restart stays ready (the LKG engine owns the
			// port again and /health verified it).
			s.setState(StateFailed)
		}

		if restartErr2 != nil {
			return "", fmt.Errorf(
				"engine %s installed but startup verification failed: %v (previous package restored; last-known-good restart failed: %v)",
				tag, startErr, restartErr2,
			)
		}

		return "", fmt.Errorf(
			"engine %s installed but startup verification failed: %w (previous package restored)",
			tag, startErr,
		)
	}

	// Verified ready → only now does the transaction commit (spec §7:
	// START → HEALTH → COMMIT → CLEANUP).
	staged.Commit()

	return staged.Result().Outcome, nil
}

// StateUpdating is the explicit maintenance state (v1.3.6, spec §1):
// the engine directory is owned by the updater; no other lifecycle
// operation may touch it.
const StateUpdating = "updating"

// runEngineInstall drives the unified installer's DEFERRED-COMMIT path
// — from the test-seamed archive when set (deterministic tests),
// otherwise the real staged download. The caller decides Commit vs
// Rollback after startup verification (spec §7/§13/§14).
func (s *LlamaServer) runEngineInstall(
	ctx context.Context,
	cfg *config.Config,
	tag string,
	onProgress func(downloader.Progress),
) (*updater.StagedInstall, error) {
	return s.runEngineInstallVariant(ctx, cfg, tag, updater.VariantCPU, onProgress)
}

// runEngineInstallVariant is the backend-variant-aware install seam
// (v1.6.1: the Windows Vulkan engine package). Same deferred-commit
// contract; the manifest records the variant.
func (s *LlamaServer) runEngineInstallVariant(
	ctx context.Context,
	cfg *config.Config,
	tag string,
	variant updater.AssetVariant,
	onProgress func(downloader.Progress),
) (*updater.StagedInstall, error) {
	s.mu.Lock()
	archive := s.testStagedArchive
	s.mu.Unlock()

	if archive != "" {
		return updater.InstallStagedFromArchiveDeferredWithVariant(cfg, tag, variant, archive)
	}

	return updater.InstallStagedDeferredWithVariant(ctx, cfg, tag, variant, onProgress)
}

// variantRollbackProbe, when non-nil, is invoked by the variant
// provisioning transaction at the moment the rollback path is about to
// restore the previous package — AFTER the candidate engine has been
// stopped and reaped, BEFORE the first filesystem mutation. Regression
// coverage uses it to prove the no-live-process invariant deterministically
// (the Windows "Access is denied" rollback class happens exactly when a
// running candidate still owns the managed bin tree).
var variantRollbackProbe func()

// stopCandidateForRollback stops the just-started candidate engine and
// reaps it BEFORE a rollback may touch the managed bin tree.
//
// v1.7.0 (Windows rollback hardening): on Windows a running llama-server
// holds its executable image and DLL closure locked inside the managed
// bin dir — a Rollback() attempted under those locks fails
// ("rename ...bin.update-old ...bin: Access is denied") and leaves the
// installation half-restored. Stop() is the lifecycle-owned stop
// (SIGTERM → bounded grace → Kill → deterministic reap on exitDone): when
// it returns, the child has been observed exiting and its file handles
// are released. No sleeps, no taskkill, no polling loops — and a process
// that already exited (startLocked's failure path killed it) makes this a
// no-op, so the same call is correct on every path and every platform.
func (s *LlamaServer) stopCandidateForRollback(phase string) {
	if stopErr := s.Stop(); stopErr != nil {
		logging.Default().Warn("updater",
			"candidate engine stop before %s: %v (proceeding — reap is best-effort)", phase, stopErr)
	}

	// The deliberate candidate stop is complete and the transaction owns
	// the lifecycle again: clear the deliberate-shutdown marker so the
	// last-known-good restart is a legitimate NEW episode — the same reset
	// the pre-install stop performs before the boot attempt.
	s.mu.Lock()
	s.stopping = false
	s.mu.Unlock()
}

// UpdateEngineVariantNow is the v1.6.1 backend-variant provisioning
// transaction: stop the engine (Windows file locks), provision the
// requested backend variant through the SAME staged installer and lease
// discipline as UpdateEngineNow, restart, verify, commit — or roll the
// previous package back byte-for-byte.
//
// An explicit VULKAN request that cannot be provisioned on this platform
// fails LOUDLY with an actionable error; it NEVER silently installs the
// CPU package instead (the caller decides whether CPU is an acceptable
// fallback — AUTO does, an explicit request does not).
func (s *LlamaServer) UpdateEngineVariantNow(
	ctx context.Context,
	variant updater.AssetVariant,
	onProgress func(downloader.Progress),
) (string, error) {
	return s.updateEngineVariantTx(ctx, variant, onProgress, nil)
}

// variantVerifyFunc extends the runtime backend verification of the
// variant transaction (v1.7.2). It runs AFTER the serving health check and
// the engine's own device enumeration, and BEFORE the commit decision: an
// error rolls the transaction back through the exact same stop/reap/
// rollback/restart choreography as any other verification failure. The
// AUTO GPU candidate probe installs one to enforce the stricter
// execution-evidence contract (§4/§8).
type variantVerifyFunc func(cfg *config.Config, variant updater.AssetVariant, note string) (string, error)

// updateEngineVariantTx is the ONE transactional variant authority (the
// body of the former UpdateEngineVariantNow, v1.7.2 parameterized with an
// optional verification extension).
//
// v1.11.0 (R2/R3, run-#48, Task ID 43): THE DOWNLOAD-WINDOW RELEASE. The
// transaction previously held switchMu across its ENTIRE body — including
// the non-destructive network phases (release resolution + the archive
// download, minutes on a real network). Every user-facing engine path
// serializes on the SAME mutex — Start() (the first-send boot, the
// model-select boot) and Restart() — so the operator's shipped app sat
// with a broken model selection and dead chat for the whole probe
// download while the log showed gpuAssetResolved and no completion line
// (the run-#47 physical evidence). The v1.9.6 claim placement fixed the
// run-ADMISSION outage but not the mutex one: this repair finishes that
// contract — the lock now covers ONLY the validation and the destructive
// boundary, the download window holds NOTHING, and the destructive
// boundary re-validates what the window may have changed. The v1.9.6
// admission-claim placement, the run-active refusals and the rollback
// choreography are unchanged.
func (s *LlamaServer) updateEngineVariantTx(
	ctx context.Context,
	variant updater.AssetVariant,
	onProgress func(downloader.Progress),
	extraVerify variantVerifyFunc,
) (string, error) {
	s.switchMu.Lock()

	cfg := s.src.Load()

	lease, leaseErr := englease.Acquire(engineLeaseDir(cfg), englease.OwnerLease, "engine-owner")
	if leaseErr != nil {
		s.switchMu.Unlock()
		return "", fmt.Errorf("engine variant provisioning refused: %w", leaseErr)
	}

	defer lease.Release()

	// v1.9.4 RUN-COORDINATION — EARLY advisory refusal (no claim taken):
	// a run registered RIGHT NOW refuses the transaction before ANYTHING
	// happens — no variant validation walk, no asset resolution, no
	// download, no stop. The registry read is the same authority the
	// admission claim's live verdict uses (the API layer's run registry);
	// it is consulted read-only here so this fast path can never leak a
	// claim. v1.9.6: evaluated unconditionally (a registered run whose
	// engine has not finished booting is exactly the tearing hazard too).
	if s.runActiveNow() {
		s.switchMu.Unlock()
		logging.Default().Warn("updater",
			"engine variant transaction refused: a run is active — the serving engine is never stopped under a live generation")

		return "", ErrEngineBusyWithRun
	}

	// The gate: refuse impossible variants BEFORE stopping anything —
	// an explicit VULKAN request on an unserved platform must not
	// bounce the running engine for nothing. v1.6.2: the typed value
	// itself is validated STRICTLY first — an unknown variant string
	// that reached this layer is a caller bug, never a CPU request.
	if err := updater.ValidateAssetVariant(variant); err != nil {
		s.switchMu.Unlock()
		return "", err
	}

	if !updater.VariantSupported(variant) {
		s.switchMu.Unlock()
		return "", fmt.Errorf(
			"engine variant %q cannot be provisioned on %s — upstream llama.cpp publishes no prebuilt package for this platform; keep the CPU engine or point llamaBinPath at a self-built %s llama-server",
			variant, runtimeOS(), variant,
		)
	}

	// Already there: report the no-op honestly.
	if updater.InstalledEngineVariant(cfg) == variant {
		s.switchMu.Unlock()
		return fmt.Sprintf("engine already carries the %s backend variant", variant), nil
	}

	// v1.11.0 (R2/R3, run-#48): the NON-DESTRUCTIVE WINDOW — switchMu is
	// RELEASED across the release resolution and the archive download.
	// The engine keeps serving and every user-facing Start()/Restart()
	// proceeds while the candidate downloads; the destructive boundary
	// below re-validates under the re-acquired lock (another transaction
	// may have committed the same variant — an honest no-op — and a run
	// may have become active — the advisory refusal applies again).
	s.switchMu.Unlock()

	tag, stagedSwap, dlFail := func() (string, func() (*updater.StagedInstall, error), error) {
		// Prefer the CURRENT engine tag (same release, different backend
		// build) — the variant swap must not silently downgrade the
		// release. Resolve a fresh tag only when the current one does not
		// carry the variant asset — with the effectively installed build
		// as the anti-downgrade floor (v1.11.4: the pinned default must
		// never win over a newer recorded build).
		tag := updater.InstalledEngineTag(cfg)
		if tag == "" || !updater.VariantExists(ctx, tag, variant) {
			_, resolved, rerr := updater.ResolveDownloadURLForVariantAtLeast(ctx, variant, updater.EffectiveInstalledEngineTag(cfg))
			if rerr != nil {
				return "", nil, fmt.Errorf("resolve %s engine release: %w", variant, rerr)
			}
			tag = resolved
		}

		// v1.9.6 NON-DESTRUCTIVE DOWNLOAD PHASE — claim-free by design. The
		// archive transfer (which can run for minutes on a real network)
		// never stops the engine and never touches the live bin tree, so it
		// must never hold the run-admission claim either: a user chat typed
		// during the download is ADMITTED and served by the current engine,
		// and the transaction below refuses itself at its destructive
		// boundary (the AUTO probe records that as a DEFERRAL, never a
		// bounded failure) instead of holding the product hostage with
		// "engine maintenance in progress". The v1.9.5 regression class —
		// every local-chat E2E on windows/amd64 503-ing behind the
		// background AUTO Vulkan probe's claim — was exactly this window.
		// The archive seam (tests) skips the transfer entirely.
		s.mu.Lock()
		seamArchive := s.testStagedArchive
		s.mu.Unlock()

		var stagedSwap func() (*updater.StagedInstall, error)

		if seamArchive == "" {
			archivePath, dlErr := updater.DownloadEngineArchiveStaged(ctx, cfg, tag, variant, onProgress)
			if dlErr != nil {
				// Nothing was stopped and no live tree was touched —
				// the engine keeps serving; no last-known-good restart
				// is needed (the pre-v1.9.6 order bounced a running
				// engine for a pure download failure).
				return "", nil, fmt.Errorf("install %s engine: %w", variant, dlErr)
			}

			// v1.11.1 (run 41933333132) FIX — the staged swap OWNS the
			// archive's lifetime now. The previous code removed the
			// archive in a defer bound to THIS download closure, so the
			// file was deleted the moment the closure returned — BEFORE
			// the destructive window ever ran the swap — and the
			// extraction failed with "open ...zip: The system cannot
			// find the file specified" (the observed Windows Vulkan
			// provisioning failure). The archive is consumed exactly
			// once, by the extraction below; it is scratch, not a
			// cache, and is removed on BOTH outcomes of the swap.
			stagedSwap = func() (*updater.StagedInstall, error) {
				staged, swapErr := updater.InstallStagedFromArchiveDeferredWithVariant(cfg, tag, variant, archivePath)

				_ = os.Remove(archivePath)

				return staged, swapErr
			}
		} else {
			stagedSwap = func() (*updater.StagedInstall, error) {
				return updater.InstallStagedFromArchiveDeferredWithVariant(cfg, tag, variant, seamArchive)
			}
		}

		return tag, stagedSwap, nil
	}()
	if dlFail != nil {
		// switchMu is NOT held on this path (the release above) — the
		// engine kept serving the whole window.
		return "", dlFail
	}

	// RE-ACQUIRE for the destructive boundary (stop → swap → start →
	// verify → rollback/commit). Everything below holds the SAME
	// serialization contract the pre-v1.11.0 body had.
	s.switchMu.Lock()
	defer s.switchMu.Unlock()

	// Re-validation after the download window (see the release comment):
	// the committed-elsewhere no-op and the run-active advisory.
	if updater.InstalledEngineVariant(s.src.Load()) == variant {
		return fmt.Sprintf("engine already carries the %s backend variant (installed during the download window)", variant), nil
	}
	if s.runActiveNow() {
		logging.Default().Warn("updater",
			"engine variant transaction refused: a run is active — the serving engine is never stopped under a live generation")

		return "", ErrEngineBusyWithRun
	}

	// v1.9.5/v1.9.6 ADMISSION CLAIM — AT THE DESTRUCTIVE BOUNDARY. The
	// claim is taken HERE — atomically with the live-run verdict, in the
	// same critical section the API registers runs under — and held for
	// the actually-destructive window ONLY (stop → swap → start →
	// verify → rollback/commit). The v1.9.5 placement (transaction
	// start) made the claim span the non-destructive network phases and
	// turned every background AUTO probe into a minutes-long
	// run-admission outage on Windows; the TOCTOU it closes lives
	// entirely inside the destructive window, so the narrower claim
	// closes it identically: a run either registers before the boundary
	// (the live verdict sees it; the transaction refuses — the download
	// was the only cost) or its admission observes the claim and is
	// refused deterministically (HTTP 503,
	// errEngineMutationInProgress) for the seconds the swap needs.
	// Without the seam (nil — tests, headless), the v1.9.4
	// destructive-boundary run gate alone applies.
	s.mu.Lock()
	admission := s.admission
	s.mu.Unlock()

	if admission != nil {
		if live := admission.BeginEngineMutation(); live {
			logging.Default().Warn("updater",
				"engine variant transaction refused at its destructive boundary: a run is active — the serving engine is never stopped under a live generation")

			return "", ErrEngineBusyWithRun
		}

		s.mu.Lock()
		s.mutationClaimed = true
		s.mu.Unlock()

		defer func() {
			s.mu.Lock()
			s.mutationClaimed = false
			s.mu.Unlock()

			admission.EndEngineMutation()
		}()
	} else if s.runActiveNow() {
		logging.Default().Warn("updater",
			"engine variant transaction refused at its destructive boundary: a run is active — the serving engine is never stopped under a live generation")

		return "", ErrEngineBusyWithRun
	}

	// Destructive phase — the engine may be touched only now, under the
	// claim. wasRunning is re-read HERE: the download window may have
	// booted (or stopped) the engine since the transaction began.
	wasRunning := s.IsRunning()

	s.mu.Lock()
	s.stopping = true
	s.mu.Unlock()

	if wasRunning {
		s.setState(StateUpdating)

		logging.Default().Info("updater", "stopping engine for transactional %s variant provisioning (%s)", variant, tag)

		if err := s.Stop(); err != nil {
			s.mu.Lock()
			s.stopping = false
			s.mu.Unlock()

			return "", fmt.Errorf("stop engine before variant provisioning: %w", err)
		}
	} else {
		s.setState(StateUpdating)
	}

	s.mu.Lock()
	s.stopping = false
	s.mu.Unlock()

	staged, err := stagedSwap()
	if err != nil {
		logging.Default().Warn("updater",
			"%s engine provisioning failed (%v) — restarting last-known-good engine", variant, err)

		if startErr := s.startLocked(); startErr != nil {
			logging.Default().Warn("updater",
				"last-known-good restart also failed: %v", startErr)
		}

		return "", fmt.Errorf("install %s engine: %w", variant, err)
	}

	// v1.8.6 CANDIDATE-PROVING MODE: while the verification extension
	// (the AUTO GPU candidate's execution-evidence contract) runs, the
	// candidate launch may enable GPU offload from SELECTION evidence
	// (enumeration) — autoProbeVerify then REQUIRES the measured offload
	// line + a real generation before commit, so enumeration alone can
	// never produce a verified serving posture. The flag is strictly
	// transaction-scoped: the deferred reset covers EVERY exit path
	// (rollback, restart, error, commit) so a later normal launch can
	// never inherit proving semantics.
	if extraVerify != nil {
		s.mu.Lock()
		s.gpuCandidateProving = true
		s.mu.Unlock()

		defer func() {
			s.mu.Lock()
			s.gpuCandidateProving = false
			s.mu.Unlock()
		}()
	}

	if startErr := s.startLocked(); startErr != nil {
		logging.Default().Warn("updater",
			"%s engine installed but startup verification failed (%v) — rolling back to the previous package",
			variant, startErr)

		// v1.7.0: stop/reap any candidate remnant BEFORE the rollback
		// touches the bin tree (same Windows-lock discipline as the
		// verification-failure path; also cancels an armed watchdog).
		s.stopCandidateForRollback("startup-verification rollback")

		if probe := variantRollbackProbe; probe != nil {
			probe()
		}

		if rbErr := staged.Rollback(); rbErr != nil {
			s.setState(StateFailed)

			return "", fmt.Errorf(
				"%s engine installed but startup verification failed: %v; rollback also failed: %w",
				variant, startErr, rbErr,
			)
		}

		restartErr2 := s.startLocked()
		if restartErr2 != nil {
			logging.Default().Warn("updater",
				"last-known-good restart after rollback also failed: %v", restartErr2)

			// v1.7.0: failed only when nothing serves (see above).
			s.setState(StateFailed)
		}

		if restartErr2 != nil {
			return "", fmt.Errorf(
				"%s engine installed but startup verification failed: %v (previous package restored; last-known-good restart failed: %v)",
				variant, startErr, restartErr2,
			)
		}

		return "", fmt.Errorf(
			"%s engine installed but startup verification failed: %w (previous package restored)",
			variant, startErr,
		)
	}

	// v1.6.2 — RUNTIME BACKEND VERIFICATION before commit: the health
	// endpoint proves the process serves; it does NOT prove which
	// backend family the package really carries. A filename, a
	// manifest field or an on-disk ggml-vulkan.dll is not runtime
	// evidence either. The engine's OWN --list-devices enumeration
	// (devices.go) is the authoritative signal — the same authority
	// the accelerator surface uses for GPU claims.
	verifyNote, verifyErr := s.verifyRuntimeBackendForVariant(cfg, variant)

	// v1.7.2: the optional verification EXTENSION (the AUTO GPU
	// candidate's execution-evidence contract) runs inside the same
	// transaction boundary — its failure takes the identical rollback
	// path, and its note is appended to the committed outcome.
	if verifyErr == nil && extraVerify != nil {
		note2, err2 := extraVerify(cfg, variant, verifyNote)
		if err2 != nil {
			verifyErr = err2
		} else if strings.TrimSpace(note2) != "" {
			verifyNote = strings.TrimSpace(verifyNote)
			if verifyNote == "" {
				verifyNote = note2
			} else {
				verifyNote = verifyNote + " — " + note2
			}
		}
	}

	if verifyErr != nil {
		logging.Default().Warn("updater",
			"%s engine installed and started but runtime backend verification failed (%v) — rolling back to the previous package",
			variant, verifyErr)

		// v1.7.0 — STOP THE CANDIDATE BEFORE THE ROLLBACK. The
		// verification ran against a RUNNING candidate engine; on
		// Windows that process owns locked executables/DLLs inside the
		// managed bin tree, and a rollback attempted under those locks
		// fails with "rename ...bin.update-old ...bin: Access is
		// denied". Lifecycle-owned stop (SIGTERM → bounded grace →
		// Kill → deterministic reap), then — and only then — the
		// byte-for-byte restore. It also cancels any watchdog the
		// candidate's death may have armed, so no delayed auto-restart
		// can race the rollback.
		s.stopCandidateForRollback("runtime-verification rollback")

		if probe := variantRollbackProbe; probe != nil {
			probe()
		}

		if rbErr := staged.Rollback(); rbErr != nil {
			// Rollback failed even with no live process: surface the
			// original verification failure PLUS the rollback
			// evidence, and still try to bring the engine back up.
			if startErr2 := s.startLocked(); startErr2 != nil {
				logging.Default().Warn("updater",
					"last-known-good restart after failed verification rollback also failed: %v", startErr2)
			}

			s.setState(StateFailed)

			return "", fmt.Errorf(
				"%s engine installed but runtime backend verification failed: %v; rollback also failed: %w",
				variant, verifyErr, rbErr,
			)
		}

		// Restore → restart last-known-good → health: startLocked owns
		// the full boot (preflight → launch → /health ready), so a nil
		// return here IS the restart-health evidence.
		restartErr := s.startLocked()
		if restartErr != nil {
			logging.Default().Warn("updater",
				"last-known-good restart after verification rollback also failed: %v", restartErr)

			// v1.7.0: failed only when nothing serves (see above).
			s.setState(StateFailed)
		}

		if restartErr != nil {
			return "", fmt.Errorf(
				"%s engine installed and started but runtime backend verification failed: %v (previous package restored; last-known-good restart failed: %v)",
				variant, verifyErr, restartErr,
			)
		}

		return "", fmt.Errorf(
			"%s engine installed and started but runtime backend verification failed: %w (previous package restored)",
			variant, verifyErr,
		)
	}

	staged.Commit()

	logging.Default().Info("updater",
		"engine %s (%s backend) verified and committed — runtime backend verification: %s",
		tag, variant, verifyNote)

	outcome := staged.Result().Outcome
	if verifyNote != "" {
		outcome = outcome + " — " + verifyNote
	}

	return outcome, nil
}

// verifyRuntimeBackendForVariant produces the RUNTIME backend evidence
// for a freshly installed engine package, from the engine itself — never
// from the asset filename, the install manifest or a backend DLL's
// presence on disk.
//
//	CPU:    the serving health check already proves the base runtime;
//	        there is no additional CPU-specific runtime signal to collect
//	        ("--list-devices" enumerates accelerators, not the CPU).
//
//	Vulkan: the engine's own device enumeration (EnumerateEngineDevices →
//	        llama-server --list-devices) is the authority. Three honest
//	        outcomes:
//	          - Vulkan device(s) enumerated → CONFIRMED runtime backend;
//	          - enumeration supported but no Vulkan device on this
//	            machine → the package is committed (it still runs on CPU;
//	            that is exactly what was requested) with an explicit
//	            note that GPU offload stays unavailable here;
//	          - enumeration not implemented by this build → committed
//	            with the backend identity honestly attributed to the
//	            install manifest (the accelerator surface keeps
//	            executionVerified evidence-gated regardless).
//
//	A verification that cannot EXECUTE (the enumeration invocation
//	itself errors) is a package-integrity failure: the caller rolls
//	back to the last-known-good package.
func (s *LlamaServer) verifyRuntimeBackendForVariant(cfg *config.Config, variant updater.AssetVariant) (string, error) {
	if variant != updater.VariantVulkan {
		return "cpu runtime verified by the serving health check", nil
	}

	bin := updater.EngineBinaryPath(cfg)

	devices, supported, err := enumerateEngineDevices(bin)
	if err != nil {
		return "", fmt.Errorf("engine backend enumeration failed: %w", err)
	}

	if !supported {
		return "this engine build does not support device enumeration — the Vulkan backend identity is recorded from the install manifest only; GPU_VULKAN execution claims stay evidence-gated", nil
	}

	vulkan := 0
	example := ""
	for _, d := range devices {
		if strings.HasPrefix(d.Backend, "Vulkan") {
			vulkan++
			if example == "" {
				example = d.Backend + ": " + d.Name
			}
		}
	}

	if vulkan == 0 {
		return "the Vulkan engine package is installed and healthy, but the engine enumerated no Vulkan device on this machine — GPU offload stays unavailable until a Vulkan-capable device/driver is present (CPU fallback continues to serve)", nil
	}

	return fmt.Sprintf("the engine enumerated %d Vulkan device(s) (e.g. %s) — the Vulkan backend is real at runtime", vulkan, example), nil
}

// runtimeOS is a tiny seam so the unsupported-variant error text stays
// testable on every platform.
func runtimeOS() string { return goOS }

// SetStagedArchiveForTest points UpdateEngineNow at a local archive
// (test-only seam; production always downloads through InstallStaged).
func (s *LlamaServer) SetStagedArchiveForTest(path string) {
	s.mu.Lock()
	s.testStagedArchive = path
	s.mu.Unlock()
}
