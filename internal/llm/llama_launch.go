// llama_launch.go — binary acquisition and the Start/startLocked
// launch path (engine discovery import, argument construction and the
// supervised boot sequence). Split verbatim from llama.go (same package,
// zero API changes).

package llm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/downloader"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/engcheck"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/engdiscovery"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/englease"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/netcheck"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/updater"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/vision"
)

// ensureBinary makes sure the llama.cpp server binary exists and returns
// its effective path. An empty configured LlamaBinPath is resolved to the
// default location and persisted through the config source (v1.1.4: the
// old code mutated the shared Config in place).
//
// v1.3.6 (spec §14): this is NO LONGER a competing download
// implementation. Provisioning is tiered through the ONE authority:
//
//  1. a valid managed binary already in place → use it (no re-download);
//  2. a validated discovered candidate (System Engine Discovery,
//     Tier 0/1) → import it into the managed directory;
//  3. otherwise → download through updater.InstallStaged — the same
//     transactional installer the scheduled updater uses.
func (s *LlamaServer) ensureBinary(cfg *config.Config) (string, error) {
	binPath := expectedEngineBinPath(cfg)

	if cfg.LlamaBinPath != binPath {
		next := s.src.Update(func(c *config.Config) {
			c.LlamaBinPath = binPath
		})

		if err := config.Save(next.ConfigPath(), next); err != nil {
			return "", fmt.Errorf("persist default engine path: %w", err)
		}
	}

	// recordMissingEngineTag performs the v1.7.4 (P0 #3, H2) identity
	// bookkeeping when a binary is present: the blind re-stamp recorded
	// the BUNDLED default tag whenever the state file carried none — even
	// when the binary beside this very manifest was a NEWER committed
	// build — poisoning the identity every "update required" decision
	// reads. The install manifest next to the binary is the honest
	// identity; the bundled default is the last resort for a binary with
	// no manifest at all.
	recordMissingEngineTag := func() {
		if updater.InstalledEngineTag(cfg) != "" {
			return
		}
		tag := updater.ManifestEngineTag(cfg)

		if tag == "" {
			tag = updater.DefaultEngineTag

			logging.Default().Warn("engine",
				"no engine tag recorded and no install manifest beside %s — recording the bundled default tag %s",
				binPath, tag)
		} else {
			logging.Default().Info("engine",
				"no engine tag recorded — recording tag %s from the install manifest beside the engine",
				tag)
		}

		updater.RecordEngineTag(cfg, tag)
	}

	if _, err := os.Stat(binPath); err == nil {
		recordMissingEngineTag()
		return binPath, nil
	}

	// v1.11.4 (2026-12-05 operator session, the silent engine
	// downgrade): the unlocked stat above can land inside a concurrent
	// transactional package swap (the startup gate's files-only install,
	// a user-triggered engine update, a variant candidate) — the swap
	// renames the bin directory aside and moves the staged tree in UNDER
	// THE PROCESS-WIDE INSTALL LOCK, so the binary legitimately
	// disappears for that window. A missing-binary conclusion taken
	// outside the lock re-provisions through the PINNED DefaultEngineTag
	// and silently downgraded the freshly committed b13007 back to
	// b10642 (then a manual update was needed to restore it). Re-check
	// under the install lock: a swap still in flight holds the lock, and
	// the binary it commits is the one this boot must use — the download
	// below stays the genuine-cold-start path only.
	{
		present := false
		updater.WithInstallLock(func() {
			_, statErr := os.Stat(binPath)
			present = statErr == nil
		})
		if present {
			logging.Default().Info("engine",
				"engine binary re-verified under the install lock after a transient missing stat (a concurrent package swap committed it) — no re-download: %s",
				binPath)
			recordMissingEngineTag()
			return binPath, nil
		}
	}

	// 2) System Engine Discovery (Tier 0/1 quick pass) — BEFORE the
	// offline gate and BEFORE any download (v1.3.7 ordering fix).
	//
	// The v1.3.6 order put netcheck.IsOffline() first, which REJECTED a
	// usable local engine merely because the network was unavailable —
	// the exact case the discovery tier exists for ("reuse an
	// already-installed compatible engine instead of downloading").
	// Discovery and import are entirely local (PATH / exe dir / known
	// dirs / the persisted discovery cache + a validated copy); they
	// need zero network. The effective order is now the documented one:
	//
	//      valid managed engine
	//      → valid locally discovered/importable engine
	//      → network download
	//      → genuine failure
	if imported := s.tryImportDiscoveredEngine(cfg); imported {
		if _, err := os.Stat(binPath); err == nil {
			return binPath, nil
		}
	}

	if netcheck.IsOffline() {
		return "", fmt.Errorf(
			"no llama.cpp server binary is installed and no usable local engine was discovered; "+
				"the network appears to be OFFLINE, so the engine cannot be downloaded automatically. "+
				"Reconnect once so the server can be fetched, or place a prebuilt llama-server(.exe) into %s and retry",
			filepath.Dir(binPath),
		)
	}

	if err := os.MkdirAll(filepath.Dir(binPath), 0o755); err != nil {
		return "", err
	}

	s.setState(StateDownloading)

	// 3) Download through the single transactional installer.
	ctx, cancel := context.WithTimeout(context.Background(), engineDownloadTimeout)
	defer cancel()

	s.mu.Lock()
	s.updateCancel = cancel
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.updateCancel = nil
		s.mu.Unlock()
	}()

	// v1.11.4 anti-downgrade floor: the effectively installed build tags
	// the resolution. The pinned default is a cold-start bootstrap only —
	// a boot that re-provisions after a transient missing stat must get
	// the recorded build back (or newer), never the pinned older one.
	url, tag, err := updater.ResolveDownloadURLAtLeast(ctx, updater.EffectiveInstalledEngineTag(cfg))
	if err != nil {
		return "", err
	}

	s.logf("Downloading llama.cpp engine %s from %s through the unified installer", tag, url)

	if _, err := updater.InstallStaged(ctx, cfg, tag, s.publishDownloadProgress); err != nil {
		if errors.Is(err, downloader.ErrCancelled) || errors.Is(ctx.Err(), context.Canceled) {
			return "", fmt.Errorf("engine download cancelled")
		}

		return "", fmt.Errorf("provision llama.cpp engine: %w", err)
	}

	if _, err := os.Stat(binPath); err != nil {
		return "", fmt.Errorf(
			"llama.cpp binary not found at %s after provisioning",
			binPath,
		)
	}

	return binPath, nil
}

// tryImportDiscoveredEngine runs the quick (Tier 0/1) discovery pass and
// imports a validated candidate when one exists. Returns whether an
// import produced a usable managed binary. Full-system discovery
// (Tier 2) never runs on the boot path — it is background-only (spec
// §11: no startup full-disk scan).
func (s *LlamaServer) tryImportDiscoveredEngine(cfg *config.Config) bool {
	cand, err := engdiscovery.QuickFind(cfg, llamaBinaryName())
	if err != nil || cand == nil {
		return false
	}

	s.logf("discovered existing engine candidate: %s — importing into the managed directory", cand.Path)

	result, ierr := updater.ImportCandidate(cfg, filepath.Dir(cand.Path), filepath.Base(cand.Path))
	if ierr != nil {
		s.logf("discovered candidate rejected: %v", ierr)

		return false
	}

	if cand.Tag != "" {
		updater.RecordEngineTag(cfg, cand.Tag)
	}

	logging.Default().Info("engine", "imported discovered engine: %s", result.Outcome)

	return true
}

const engineDownloadTimeout = 10 * time.Minute

const modelLoadTimeout = 180 * time.Second
const engineCompatMax = 3

func compatLevelName(level int) string {
	switch level {
	case 1:
		return "template compat (--jinja)"
	case 2:
		return "no speed flags"
	case 3:
		return "safe mode (CPU)"
	default:
		return "full speed"
	}
}

// Start boots the llama.cpp server as a subprocess if not already running.
// Serialized on switchMu so a prewarm and a first-send can never race.
func (s *LlamaServer) Start() error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()

	return s.startLocked()
}

// startLocked is the real boot path; the caller holds switchMu.
//
// The compatibility ladder retries progressively safer launch profiles.
// When the engine reports an unsupported model architecture, the bundled
// llama.cpp engine may be updated once and the ladder retried.
//
// adoptExisting must never be called while s.mu is held. The previous
// implementation could deadlock by attempting to lock s.mu again after
// adopting an existing engine.
func (s *LlamaServer) startLocked() error {
	s.mu.Lock()

	if aliveStates[s.state] || s.state == StateStarting {
		s.mu.Unlock()
		return nil
	}

	s.mu.Unlock()

	// v1.1.4: one consistent snapshot for the whole boot. A concurrent
	// Settings PATCH can no longer produce a half-old, half-new launch.
	cfg := s.src.Load()

	// v1.6.1 (P0): the DETERMINISTIC CONFIGURATION GATE — the first
	// thing the boot does. A parser-invalid sampling value (the
	// in-the-wild repeatPenalty=0 that produced "error while handling
	// argument \"--repeat-penalty\": repeat-penalty must be finite and
	// greater than 0") is refused HERE: before the ownership lease,
	// before the engine download path, before the capability probe and
	// long before the compatibility ladder — none of which can ever
	// make an invalid value work. This is a configuration failure,
	// NEVER an accelerator/compatibility incompatibility: no ladder
	// descent, no option-repair loop, no compat-level persistence, no
	// retry storm. One classified, actionable error.
	if serr := validateSamplingForLaunch(cfg); serr != nil {
		s.mu.Lock()
		s.detail = serr.Error()
		s.mu.Unlock()

		s.setState(StateFailed)

		logging.Default().Error("engine", "%v", serr)

		return serr
	}

	// v1.3.6 (spec §16): claim the cross-process ownership lease BEFORE
	// any boot/adoption decision. One installation has exactly ONE
	// managing owner: a second app instance (live, verified through
	// pid+exe+start-time) is refused — never silently adopted, never
	// killed. The lease is re-entrant for this process; a stale file is
	// recovered only after the recorded holder fails verification.
	lease, leaseErr := englease.Acquire(engineLeaseDir(cfg), englease.OwnerLease, "engine-owner")
	if leaseErr != nil {
		s.setState(StateFailed)

		return fmt.Errorf("engine start refused: %w", leaseErr)
	}

	defer lease.Release()

	portInUse := PortInUse(
		cfg.LlamaHost,
		cfg.LlamaPort,
	)

	if portInUse {
		if s.adoptExisting(cfg) {
			s.setState(StateReady)
			return nil
		}

		s.setState(StateFailed)

		return fmt.Errorf(
			"port %d is already in use by another program — "+
				"change LlamaPort in config.json or close the other app",
			cfg.LlamaPort,
		)
	}

	s.setState(StateStarting)

	binPath, err := s.ensureBinary(cfg)
	if err != nil {
		s.setState(StateFailed)
		return err
	}

	// v1.3.6 (spec §6): ENGINE PRE-FLIGHT — validate the candidate
	// BEFORE any model launch: exists, architecture, dependency
	// closure, bounded --version probe. A loader-class failure here
	// (0xC0000139 and friends) is terminal for this boot: fast,
	// classified, actionable — never a compatibility-ladder storm.
	if _, pfail := s.preflightBinary(cfg, binPath); pfail != nil {
		s.mu.Lock()
		s.detail = pfail.Error()
		s.mu.Unlock()

		s.setState(StateFailed)

		logging.Default().Error("engine", "engine preflight failed: %v", pfail)

		return pfail
	}

	// Phase 7 startup state machine — before any launch attempt the
	// engine's own CLI contract is known: a persisted VERIFIED profile
	// wins, otherwise the binary is probed once via --help (tag
	// heuristic as last resort). Every launch profile below is built
	// from and validated against this profile.
	caps := s.detectCapsForBoot(cfg, binPath)

	s.mu.Lock()
	s.caps = caps
	s.verifiedModel = ""
	s.verifiedCtx = 0
	s.mu.Unlock()

	modelPath, err := ResolveModelPath(
		cfg.ModelsDir,
		cfg.Model,
	)
	if err != nil {
		s.setState(StateFailed)
		return err
	}

	mmproj := ""

	if cfg.VisionEnabled {
		if p := vision.FindProjector(
			cfg.ModelsDir,
			modelPath,
			cfg.VisionMMProj,
		); p != "" {
			mmproj = p
			s.logf(
				"vision projector paired: %s",
				filepath.Base(p),
			)
		}
	}

	s.mu.Lock()
	s.mmproj = mmproj
	s.mu.Unlock()

	// v1.2.0: seed the vision state machine from the pre-boot evidence
	// evaluation (architecture + projector discovery + override check)
	// BEFORE the engine starts, so the UI shows honest states at every
	// point of the boot instead of guessing from filenames.
	var modelArch string
	if capsModel := ResolveModelCapabilities(cfg, modelPath); capsModel != nil {
		modelArch = capsModel.Arch
	}
	eval := vision.EvaluateModel(cfg.ModelsDir, modelPath, cfg.VisionMMProj, modelArch)
	if !cfg.VisionEnabled {
		reason := eval.Reason
		if reason == "" {
			reason = "vision disabled in settings"
		} else {
			reason += " — vision disabled in settings"
		}
		s.setVision(eval.State, reason)
	} else {
		s.setVision(eval.State, eval.Reason)
	}
	if cfg.VisionEnabled && mmproj != "" {
		s.setVision(vision.StateLoading,
			"projector "+filepath.Base(mmproj)+" paired — verifying with engine boot")
	}

	visionRetryDone := false

	for {
		startLevel := cfg.EngineCompat

		if startLevel < 0 || startLevel > engineCompatMax {
			startLevel = 0
		}

		// v1.1.7: boot-start snapshot of the persisted compat level
		// so the success path can tell a fresh descent (stamp the
		// reason) from a routine re-boot at the same level (leave
		// the stamp alone — re-stamping every boot would keep
		// re-blocking the retry-up gate below forever).
		persistedLevel := cfg.EngineCompat

		var lastErr error
		var lastReason string
		retryAttempted := false

		// persistBootOutcome records the final active configuration:
		// the compatibility level, WHY it is above full speed (when
		// it is), and the verified capability profile. The reason
		// stamp is refreshed only when the level actually changed or
		// a full-speed retry was attempted this boot.
		persistBootOutcome := func(level int, reason string) {
			stamp := level != persistedLevel || retryAttempted

			if cur := s.src.Load(); cur.EngineCompat != level || stamp {
				next := s.src.Update(func(c *config.Config) {
					c.EngineCompat = level

					if level > 0 {
						c.EngineCompatReason = reason
						c.EngineCompatAt = time.Now().UTC().Format(time.RFC3339)
					} else {
						c.EngineCompatReason = ""
						c.EngineCompatAt = ""
					}
				})

				if err := config.Save(
					next.ConfigPath(),
					next,
				); err != nil {
					s.logf("persist engine compat: %v", err)
				}
			}

			// Phase 7: persist the capability profile ONLY
			// after a verified successful startup, including any
			// surgical repairs applied along the way.
			s.mu.Lock()
			effective := s.caps
			s.mu.Unlock()
			s.persistVerifiedCaps(cfg, effective)
		}

		// v1.1.7 bounded full-speed retry-up: when the ONLY recorded
		// reason for the persisted compatibility level is an option
		// rejection, and the now-verified capability profile
		// postdates that record and validates the level-0 profile,
		// give full speed ONE chance before resuming the ladder.
		// See shouldRetryFullSpeed for the exact gate.
		if startLevel > 0 {
			level0Args := s.buildArgsWithCaps(cfg, modelPath, 0, caps)

			if retry, why := shouldRetryFullSpeed(cfg, caps, level0Args); retry {
				retryAttempted = true

				s.logf(
					"capability profile changed since the compatibility downgrade (%s) — retrying the full-speed profile once",
					why,
				)
				logging.Default().Info("engine",
					"retrying full-speed launch (compat 0) before the persisted level %d — recorded reason %q no longer applies to the verified capability profile",
					startLevel, why)

				launchErr := s.launchWithRepair(cfg, binPath, modelPath, 0, caps)

				if launchErr == nil {
					// v1.11.1 boot-commit honesty gate: the death record,
					// the episode begin and the ready transition are ONE
					// mutex-serialized decision (commitBootOutcome) — a
					// death in the commit window can no longer be silently
					// swallowed behind a ready label.
					commit := s.commitBootOutcome()

					if commit == bootCommitted {
						persistBootOutcome(0, "")

						s.logf("full-speed profile restored — compatibility mode no longer required")

						logging.Default().Info("engine",
							"engine restored to the full-speed profile (compat 0) for %s",
							filepath.Base(modelPath))

						// v1.2.0: the projector survived a VERIFIED
						// boot — the only honest path to ready.
						if mmproj != "" {
							s.setVision(vision.StateReady,
								"mmproj verified: engine serving with the paired projector "+filepath.Base(mmproj))
						}

						// v1.3.7: the ladder VERIFIED the engine — a pending
						// model-architecture update commits exactly here.
						s.commitPendingEngineUpdate()

						return nil
					}

					if commit == bootStopWon {
						// A deliberate Stop() raced the boot: the shutdown
						// owns the lifecycle — kill the fresh child.
						s.abortFreshBoot()

						return fmt.Errorf(
							"engine start aborted: shutdown in progress",
						)
					}

					// bootExitObserved: the child that answered /health
					// died before the boot could commit. Refuse the ready
					// label and fall through to the failed-retry handling
					// below — the compatibility ladder owns the retry with
					// a fresh child.
					launchErr = &exitFailure{
						err: fmt.Errorf(
							"llama.cpp died as it became ready (exit observed before the boot committed)",
						),
						tail: s.errRing.lines(),
					}

					s.logf("engine died as it became ready — ready commit refused, resuming the compatibility ladder")
				}

				// Remember WHY the retry failed so a successful
				// boot further down the ladder records an honest
				// reason instead of an empty one.
				lastReason = compatReasonFromError(launchErr)

				logging.Default().Warn("engine",
					"full-speed retry failed (%v) — resuming the compatibility ladder at level %d",
					launchErr, startLevel)
				s.logf("full-speed retry failed — resuming at compatibility level %d", startLevel)
			}
		}

		for pass := 0; pass < 2; pass++ {
			for level := startLevel; level <= engineCompatMax; level++ {
				err := s.launchWithRepair(cfg, binPath, modelPath, level, caps)

				if err == nil {
					// v1.11.1 boot-commit honesty gate: the death record,
					// the episode begin and the ready transition are ONE
					// mutex-serialized decision (commitBootOutcome) — a
					// death in the commit window can no longer be silently
					// swallowed behind a ready label.
					commit := s.commitBootOutcome()

					if commit == bootCommitted {
						// Never overwrite a recorded reason with an
						// empty one (a boot that succeeds at the
						// persisted level without any new failure
						// has no fresh reason of its own).
						reasonForPersist := lastReason
						if reasonForPersist == "" {
							reasonForPersist = cfg.EngineCompatReason
						}

						persistBootOutcome(level, reasonForPersist)

						if level > 0 {
							// v1.6.0 (honest diagnostics): an empty
							// reason is reported as the EXPLICIT
							// value "unknown" — never the fake
							// diagnosis "reason unrecorded", which
							// stated the absence of a record as
							// though it were a diagnosis itself.
							why := lastReason
							if why == "" {
								why = "unknown"
							}

							s.logf(
								"engine started in compatibility mode %d (%s) — some speed flags disabled (recorded reason: %s)",
								level,
								compatLevelName(level),
								why,
							)

							logging.Default().Warn(
								"engine",
								"started in compatibility mode %d (%s) for %s — recorded reason: %s",
								level,
								compatLevelName(level),
								filepath.Base(modelPath),
								why,
							)
						}

						// v1.2.0: verified boot WITH the projector
						// — vision is genuinely ready.
						if mmproj != "" {
							s.setVision(vision.StateReady,
								"mmproj verified: engine serving with the paired projector "+filepath.Base(mmproj))
						}

						// v1.3.7: the ladder VERIFIED the engine — a pending
						// model-architecture update commits exactly here.
						s.commitPendingEngineUpdate()

						return nil
					}

					if commit == bootStopWon {
						// A deliberate Stop() raced the boot: the shutdown
						// owns the lifecycle — kill the fresh child.
						s.abortFreshBoot()

						return fmt.Errorf(
							"engine start aborted: shutdown in progress",
						)
					}

					// bootExitObserved: the child that answered /health
					// died before the boot could commit. Refuse the ready
					// label and treat the launch as failed — the ladder
					// retries with a fresh child instead of stranding a
					// dead process behind an alive state.
					err = &exitFailure{
						err: fmt.Errorf(
							"llama.cpp died as it became ready (exit observed before the boot committed)",
						),
						tail: s.errRing.lines(),
					}

					s.logf("engine died as it became ready — ready commit refused, descending the compatibility ladder")
				}

				lastErr = err
				lastReason = compatReasonFromError(err)

				logging.Default().Error(
					"engine",
					"startup attempt failed (compat %d, %s): %v",
					level,
					compatLevelName(level),
					err,
				)

				if _, died := err.(*exitFailure); !died {
					s.setState(StateFailed)
					return err
				}

				// v1.3.6 (spec §5): CLASSIFY → STOP RETRIES.
				// A loader-class exit (0xC0000139, missing
				// DLL, bad image, ...) is deterministic: every
				// remaining compat level would execute the
				// SAME broken binary before argument parsing
				// is even reached. Break the ladder and the
				// pass loop; the diagnostic carries the class.
				if isLoaderFailure(err) {
					s.logf("loader-class startup failure — stopping compatibility retries (deterministic binary failure)")

					lf, classMatched := loaderFailure{}, false

					rep := &EngineFailureReport{
						Phase:       "launch",
						AttemptID:   nextAttemptID(),
						Context:     AttemptFirstLaunch,
						OS:          goOS,
						Arch:        goArch,
						ExePath:     binPath,
						ModelPath:   modelPath,
						CompatLevel: level,
						ClassSummary: compactLines(
							strings.Split(err.Error(), "\n"), 4,
						),
						At: time.Now().UTC(),
					}

					// v1.3.6 (spec §19): first-class evidence — the
					// launch-phase report carries the same identity
					// fields the preflight report does. The failure
					// class is only named when exit code or output
					// actually identifies it (never guessed).
					if efd, ok := err.(*exitFailure); ok {
						rep.ExitCode = efd.code
						rep.ExitCodeHex = exitCodeHex(efd.code)

						if classified, ok2 := classifyLoaderExit(efd.code); ok2 {
							lf, classMatched = classified, true
						}
					}

					if !classMatched {
						if classified, ok2 := loaderClassFromText(err.Error()); ok2 {
							lf = classified
						}
					}

					if ident, ierr := engcheck.IdentityOf(binPath); ierr == nil {
						rep.ExeSHA256 = ident.SHA256
						rep.ExeSize = ident.Size
						rep.ExeMtime = ident.ModTime
					}

					if classMatched || lf.Kind != "" {
						rep.FailureClass = string(lf.Kind)
					}

					s.mu.Lock()
					s.recordFailureReportLocked(rep)
					s.mu.Unlock()

					s.setState(StateFailed)
					return err
				}

				time.Sleep(250 * time.Millisecond)
			}

			if pass == 0 &&
				needsNewerEngine(lastErr) &&
				s.updateEngineForModel(cfg) {
				// v1.3.7: the deferred package swap is verified by the NEXT
				// ladder pass (this very loop). Commit happens on the ready
				// exits above; ANY other startLocked exit — launch failure,
				// loader-class failure, vision-retry exhaustion — restores
				// the previous package through this deferred rollback (a
				// no-op once the update committed).
				defer s.rollbackPendingEngineUpdate()

				startLevel = 0
				s.setState(StateStarting)
				continue
			}

			break
		}

		if mmproj != "" && !visionRetryDone {
			visionRetryDone = true

			projectName := filepath.Base(mmproj)
			mmproj = ""

			s.mu.Lock()
			s.mmproj = ""
			s.mu.Unlock()

			// v1.2.0: the projector is REAL but the engine
			// rejected it with every launch profile — a degraded,
			// honestly-reported state, never a silent failure.
			s.setVision(vision.StateDegraded,
				"projector "+projectName+" failed with every launch profile; running text-only")

			s.logf(
				"all profiles failed with the vision projector — retrying text-only",
			)

			logging.Default().Warn(
				"engine",
				"vision projector %s failed with every profile; restarting without vision",
				projectName,
			)

			s.setState(StateStarting)
			continue
		}

		// v1.2.0: terminal boot failure — keep the vision story
		// honest about what died.
		if state, _ := s.visionSnapshot(); state == vision.StateLoading {
			s.setVision(vision.StateFailed,
				"engine boot failed while loading the vision projector")
		}

		s.setState(StateFailed)
		return lastErr
	}
}
