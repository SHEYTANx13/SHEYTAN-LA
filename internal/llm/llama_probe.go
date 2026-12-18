// llama_probe.go — process introspection and launch verification: pid/
// uptime/restarts, health probes, llama-server argument construction,
// the launch-with-repair path, startup-state verification and exit
// failure explanation. Split verbatim from llama.go (same package, zero
// API changes).

package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/netcheck"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/proc"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/updater"
)

// Pid returns the engine subprocess pid.
func (s *LlamaServer) Pid() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cmd != nil && s.cmd.Process != nil {
		return s.cmd.Process.Pid
	}

	return 0
}

// StartedAt returns the time of the last successful boot (zero before the
// first boot). v1.1.5: measured uptime base for backend metrics.
func (s *LlamaServer) StartedAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.startedAt
}

// Restarts returns the auto-restart count of the current alive episode.
// v1.1.5: measured value surfaced through backend metrics.
func (s *LlamaServer) Restarts() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.restarts
}

// ProbeHealth performs a REAL active health check against the managed
// llama.cpp /health endpoint (one bounded HTTP GET), unlike State()/
// IsAlive() which only read the cached state machine. v1.1.5: extracted
// behind the backend contract so Health() is an honest probe for both
// engines (the same endpoint waitReadySignaled polls during startup).
func (s *LlamaServer) ProbeHealth(ctx context.Context) error {
	if s.IsRunning() {
		return s.probeHealthEndpoint(ctx)
	}

	// Not alive per the authoritative state machine: a probe would
	// answer from some OTHER process that grabbed the port.
	state := s.State()

	return fmt.Errorf(
		"engine is not running (state %s)",
		state,
	)
}

// probeHealthEndpoint GETs http://{host}:{port}/health with a bounded
// client and treats HTTP 200 as healthy.
func (s *LlamaServer) probeHealthEndpoint(ctx context.Context) error {
	cfg := s.src.Load()

	url := fmt.Sprintf(
		"http://%s:%d/health",
		cfg.LlamaHost,
		cfg.LlamaPort,
	)

	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(
		probeCtx,
		http.MethodGet,
		url,
		nil,
	)

	if err != nil {
		return err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("health probe: %w", err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf(
			"health probe: unexpected status %s",
			resp.Status,
		)
	}

	return nil
}

// buildArgs assembles the launch command line using the server's current
// capability profile (see buildArgsWithCaps).
func (s *LlamaServer) buildArgs(
	cfg *config.Config,
	modelPath string,
	level int,
) []string {
	s.mu.Lock()
	caps := s.caps
	s.mu.Unlock()

	return s.buildArgsWithCaps(cfg, modelPath, level, caps)
}

// buildArgsWithCaps assembles the llama.cpp server command line for a
// compatibility level, honoring the engine capability profile: Speed Pack
// options are emitted only when the engine build supports them, in the
// exact layout that build supports (Phase 7 --flash-attn fix).
//
//	0 — everything: Speed Pack flags, GPU offload, user extra args
//	1 — everything + --jinja
//	2 — --jinja + GPU, but no speed flags
//	3 — bare: model, host/port, context, threads
//
// v1.1.4: the optional sampling knobs (min-p, repeat-last-n, presence and
// frequency penalty, mirostat tau/eta) are only emitted when the user set a
// non-zero value, so default installs keep the exact launch contract the
// stress suite pins while Settings sampling edits actually reach the engine.
func (s *LlamaServer) buildArgsWithCaps(
	cfg *config.Config,
	modelPath string,
	level int,
	caps *EngineCaps,
) []string {
	base := []string{
		"--model",
		modelPath,
		"--host",
		cfg.LlamaHost,
		"--port",
		fmt.Sprintf("%d", cfg.LlamaPort),
		// Phase 7 model-aware context: the launch context is the minimum
		// of the configured limit and the loaded GGUF model's own context
		// training limit (see modelcaps.go) — a small model can no longer
		// be handed a window bigger than it actually has.
		"--ctx-size",
		fmt.Sprintf("%d", launchContextSize(cfg, modelPath)),
		"--batch-size",
		fmt.Sprintf("%d", cfg.LLM.NumBatch),
		"--threads",
		fmt.Sprintf("%d", threadsFor(cfg)),
		"--temp",
		fmt.Sprintf("%v", cfg.LLM.Temperature),
		"--top-p",
		fmt.Sprintf("%v", cfg.LLM.TopP),
		"--top-k",
		fmt.Sprintf("%d", cfg.LLM.TopK),
		"--repeat-penalty",
		fmt.Sprintf("%v", cfg.LLM.RepeatPenalty),
	}

	if cfg.LLM.MinP > 0 {
		base = append(base, "--min-p", fmt.Sprintf("%v", cfg.LLM.MinP))
	}

	if cfg.LLM.RepeatLastN > 0 {
		base = append(
			base,
			"--repeat-last-n",
			fmt.Sprintf("%d", cfg.LLM.RepeatLastN),
		)
	}

	if cfg.LLM.PresencePenalty != 0 {
		base = append(
			base,
			"--presence-penalty",
			fmt.Sprintf("%v", cfg.LLM.PresencePenalty),
		)
	}

	if cfg.LLM.FrequencyPenalty != 0 {
		base = append(
			base,
			"--frequency-penalty",
			fmt.Sprintf("%v", cfg.LLM.FrequencyPenalty),
		)
	}

	s.mu.Lock()
	mmproj := s.mmproj
	s.mu.Unlock()

	if mmproj != "" {
		base = append(base, "--mmproj", mmproj)

		// v1.2.0: explicit projector offload posture. "off" appends
		// --no-mmproj-offload (recent llama.cpp builds); "auto" and
		// "on" add nothing — the engine default is to offload the
		// projector when VRAM allows. An unsupported flag is caught
		// by the capability adapter's verified repair path, so this
		// never hard-codes an assumption about the engine build.
		if cfg.VisionMMProjOffload == "off" {
			base = append(base, "--no-mmproj-offload")
		}
	}

	if cfg.LLM.Mirostat > 0 {
		base = append(
			base,
			"--mirostat",
			fmt.Sprintf("%d", cfg.LLM.Mirostat),
		)

		if cfg.LLM.MirostatTau > 0 {
			base = append(
				base,
				"--mirostat-tau",
				fmt.Sprintf("%v", cfg.LLM.MirostatTau),
			)
		}

		if cfg.LLM.MirostatEta > 0 {
			base = append(
				base,
				"--mirostat-eta",
				fmt.Sprintf("%v", cfg.LLM.MirostatEta),
			)
		}
	}

	if cfg.LLM.Seed != 0 {
		base = append(
			base,
			"--seed",
			fmt.Sprintf("%d", cfg.LLM.Seed),
		)
	}

	if level == engineCompatMax {
		return base
	}

	gpuLayers := cfg.LLM.NumGPU

	if gpuLayers <= 0 && s.autoGPUOffload(cfg) {
		gpuLayers = 99
	}

	if gpuLayers > 0 {
		base = append(
			base,
			"--n-gpu-layers",
			fmt.Sprintf("%d", gpuLayers),
		)

		// v1.2.6 continuation: DETERMINISTIC DEVICE SELECTION. When
		// GPU offload is on, the engine's OWN enumeration named the
		// devices it can drive — pass the best one explicitly
		// (e.g. --device Vulkan0) instead of letting the engine
		// guess a default (the multi-GPU laptop case: an Intel iGPU
		// and a discrete Arc must not be chosen by accident).
		// Fail-closed on every condition: no caps, no --device
		// support, no enumeration, no device → nothing appended
		// (the pre-v1.2.6 behavior).
		if caps != nil && caps.DeviceFlag {
			if dev, ok := s.deterministicDevice(cfg); ok {
				base = append(base, "--device", dev)
			}
		}
	}

	if level <= 1 {
		base = append(base, SpeedArgsWithCaps(cfg, caps)...)
	} else if caps == nil || caps.NoWebUI {
		base = append(base, "--no-webui")
	}

	if level >= 1 && (caps == nil || caps.Jinja) {
		base = append(base, "--jinja")
	}

	if level <= 2 &&
		strings.TrimSpace(cfg.LlamaExtraArgs) != "" {
		base = append(
			base,
			strings.Fields(cfg.LlamaExtraArgs)...,
		)
	}

	return base
}

type procExit struct {
	done chan struct{}
	err  error
}

// launchWithRepair launches ONE compatibility level with Phase 7 surgical
// option repair: validate the profile → spawn → on a classified option
// failure repair ONLY the offending option and retry at the same level
// (bounded). Failures that are not option problems (model load, host
// environment, unknown architecture) are returned untouched so the outer
// compatibility ladder / engine-update logic handles them.
func (s *LlamaServer) launchWithRepair(
	cfg *config.Config,
	binPath string,
	modelPath string,
	level int,
	caps *EngineCaps,
) error {
	if caps == nil {
		caps = defaultCapsForTag(currentEngineTag(cfg))
	}

	effective := caps.Clone()

	for attempt := 0; ; attempt++ {
		args := s.buildArgsWithCaps(cfg, modelPath, level, effective)

		// Phase 7: validate option/value pairs BEFORE spawning. The
		// historical regression (--flash-attn --cache-reuse) fails
		// validation here and can therefore never reach the engine.
		if problems := argProblems(args, effective); len(problems) > 0 {
			logging.Default().Error("engine",
				"launch profile rejected by pre-launch validation (compat %d): %s",
				level, strings.Join(problems, "; "))
			s.logf("launch profile validation failed: %s",
				strings.Join(problems, "; "))
			return fmt.Errorf(
				"launch profile failed pre-launch validation: %s",
				strings.Join(problems, "; "))
		}

		err := s.launchArgs(cfg, binPath, modelPath, args)
		if err == nil {
			s.mu.Lock()
			s.caps = effective
			s.mu.Unlock()
			return nil
		}

		// Non-exit failures (spawn problems, readiness timeouts)
		// are not option-layout problems — no surgical repair.
		if _, died := err.(*exitFailure); !died {
			return err
		}

		if attempt >= maxOptionRepairs {
			return err
		}

		sf := ClassifyStartupFailure(err.Error())
		if sf == nil || sf.Kind != FailOptionLayout && sf.Kind != FailUnknownOption {
			return err
		}

		repaired := repairCapsFor(effective, sf, args)
		if repaired == nil {
			return err
		}

		logRepair(level, effective, repaired, sf)
		s.logf("repairing option layout and retrying (compat %d, attempt %d/%d)",
			level, attempt+1, maxOptionRepairs)

		effective = repaired
	}
}

// launchArgs spawns the server with one explicit argument vector and waits
// until it is healthy, the model is verified and the context capability is
// recorded (Phase 7 verified startup state machine).
func (s *LlamaServer) launchArgs(
	cfg *config.Config,
	binPath string,
	modelPath string,
	args []string,
) error {
	// v1.8.6 PER-BOOT EVIDENCE RESET: the offload line belongs to the
	// process boot that prints it. A restart or model swap must never
	// inherit the previous boot's GPU execution evidence — each boot
	// re-proves (ObserveEngineLine re-fills it when the new process
	// actually offloads). This is the stale-evidence guard for the
	// strongest per-boot proof.
	s.mu.Lock()
	s.offloadEvidence = ""
	s.mu.Unlock()

	cmd := proc.Command(
		binPath,
		args...,
	)

	cmd.Dir = cfg.DataDir

	cmd.Stdout = newLineWriter(func(line string) {
		s.logf("[llama.cpp] %s", line)
		s.outRing.add(line)

		// v1.2.6: capture the runtime offload evidence (the real
		// "offloaded N/M layers to GPU" line) for the accelerator
		// posture + /api/perf.
		s.ObserveEngineLine(line)
	})

	s.errRing.reset()
	s.outRing.reset()

	cmd.Stderr = newLineWriter(func(line string) {
		s.logf("[llama.cpp!] %s", line)
		s.errRing.add(line)
		s.ObserveEngineLine(line)
	})

	proc.Hide(cmd)

	if err := cmd.Start(); err != nil {
		return &exitFailure{
			err: fmt.Errorf("start llama.cpp: %w", err),
		}
	}

	exit := &procExit{
		done: make(chan struct{}),
	}

	s.mu.Lock()
	s.cmd = cmd
	s.exitDone = exit.done
	s.exitSeen = false // per-boot death record: this child has not exited
	s.mu.Unlock()

	go func() {
		exit.err = cmd.Wait()

		// v1.2.5 exit classification: the watcher snapshots whether
		// the shutdown was DELIBERATE (Stop() armed s.stopping before
		// this classification ran) in the SAME critical section that
		// computes liveness. Intent is never inferred after the fact:
		// a deliberate stop must NEVER be logged as a crash, counted
		// as an unexpected restart, or reported as an error.
		s.mu.Lock()

		latest := s.cmd == cmd

		if latest {
			s.cmd = nil
			s.exitDone = nil

			// v1.11.1: record the death in the SAME critical section —
			// the boot's ready-commit reads it under the same mutex, so
			// a death landing in the commit window is never swallowed.
			s.exitSeen = true
		}

		deliberate := s.stopping
		wasAlive :=
			latest &&
				s.loaded == modelPath &&
				aliveStates[s.state]

		if wasAlive {
			s.loaded = ""
		}

		// v1.2.5 diagnostics snapshot: everything needed to diagnose
		// a REAL death, captured atomically with the classification.
		diag := exitDiagnostics{
			model:       filepath.Base(modelPath),
			state:       s.state,
			stopping:    deliberate,
			visionState: string(s.visionState),
			visionMsg:   s.visionReason,
		}

		if cmd.Process != nil {
			diag.pid = cmd.Process.Pid
		}

		if s.caps != nil {
			diag.tag = s.caps.Tag
		}

		diag.stderrTail = s.errRing.lines()

		s.mu.Unlock()

		diag.exit = exitDescription(exit.err)

		switch {
		case wasAlive && deliberate:
			// Deliberate shutdown: the normal stopped transition.
			// No ERROR, no restart, no restart-count increment.
			// Stop() drives the state machine to stopped; this
			// only makes the transition honest in the log.
			logging.Default().Info(
				"engine",
				"engine stopped (deliberate shutdown, %s)",
				diag.exit,
			)
		case wasAlive:
			// Unexpected process death: ERROR + bounded recovery.
			s.setState(StateStopped)

			// v1.2.5 honest detail for /api/engine and the UI.
			s.SetDetail("Unexpected exit: " + diag.exit)

			logging.Default().Error(
				"engine",
				"engine exited unexpectedly: %s\n%s",
				diag.exit,
				diag.render(s.logBuf.lines()),
			)

			// v1.1.3 bounded auto-recovery, v1.2.5 lifecycle-
			// owned: the watchdog restarts the engine a bounded
			// number of times with backoff so a crashed engine
			// recovers transparently, while a fundamentally
			// broken setup surfaces as `failed` instead of
			// looping forever.
			s.scheduleAutoRestart(modelPath)
		}

		close(exit.done)
	}()

	if err := s.waitReadySignaled(
		cfg,
		modelLoadTimeout,
		exit,
	); err != nil {
		s.mu.Lock()

		c := s.cmd

		if s.cmd == cmd {
			s.cmd = nil
			s.exitDone = nil
		}

		s.mu.Unlock()

		if c != nil && c.Process != nil {
			_ = c.Process.Kill()
		}

		select {
		case <-exit.done:
		case <-time.After(3 * time.Second):
		}

		return err
	}

	s.mu.Lock()

	if s.cmd != cmd {
		s.mu.Unlock()

		select {
		case <-exit.done:
		case <-time.After(time.Second):
		}

		return &exitFailure{
			err:  fmt.Errorf("llama.cpp died immediately after becoming ready"),
			tail: s.errRing.lines(),
		}
	}

	s.loaded = modelPath
	s.mu.Unlock()

	// Phase 7 verified startup state machine: /health 200 proves the
	// PROCESS serves; it does not prove the MODEL is loaded and the
	// CONTEXT capability is real. Both are verified here, best-effort
	// and honestly recorded — an unverifiable claim is never claimed.
	s.verifyStartupState(cfg, modelPath)

	return nil
}

// verifyStartupState probes the freshly-ready engine for model-loaded and
// context-capability evidence. Bounded and non-fatal: older builds may not
// expose the endpoints, in which case the verification fields stay empty
// and the UI sees exactly that.
func (s *LlamaServer) verifyStartupState(cfg *config.Config, modelPath string) {
	client := &http.Client{Timeout: 2 * time.Second}
	base := fmt.Sprintf("http://%s:%d", cfg.LlamaHost, cfg.LlamaPort)

	// 1. Verify the model is actually served: GET /v1/models.
	var verifiedModel string
	if resp, err := client.Get(base + "/v1/models"); err == nil {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusOK {
			var parsed struct {
				Data []struct {
					ID string `json:"id"`
				} `json:"data"`
			}
			if json.Unmarshal(body, &parsed) == nil && len(parsed.Data) > 0 {
				verifiedModel = parsed.Data[0].ID
			}
		}
	}

	// 2. Verify the context capability: GET /props (n_ctx when exposed).
	var verifiedCtx int
	if resp, err := client.Get(base + "/props"); err == nil {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusOK {
			verifiedCtx = parsePropsContext(body)
		}
	}

	// 3. Fall back to the model card when the engine does not report:
	// the GGUF training limit is evidence too (launchContextSize already
	// clamped --ctx-size to it).
	if verifiedCtx <= 0 {
		if caps := ResolveModelCapabilities(cfg, modelPath); caps != nil {
			verifiedCtx = launchContextSize(cfg, modelPath)
		}
	}

	s.mu.Lock()
	s.verifiedModel = verifiedModel
	s.verifiedCtx = verifiedCtx
	s.mu.Unlock()

	if verifiedModel != "" {
		s.logf("verified model loaded: %s", verifiedModel)
	}
	if verifiedCtx > 0 {
		s.logf("verified context capability: %d tokens", verifiedCtx)
	}
}

// parsePropsContext extracts n_ctx from llama.cpp /props JSON (several
// historical shapes are tolerated).
func parsePropsContext(body []byte) int {
	var shapes struct {
		DefaultGenerationSettings struct {
			NCtx int `json:"n_ctx"`
		} `json:"default_generation_settings"`
		NCtx int `json:"n_ctx"`
	}
	if json.Unmarshal(body, &shapes) != nil {
		return 0
	}
	if shapes.DefaultGenerationSettings.NCtx > 0 {
		return shapes.DefaultGenerationSettings.NCtx
	}
	return shapes.NCtx
}

// VerifiedModel returns the model id the engine actually serves (empty
// when the verification probe could not run).
func (s *LlamaServer) VerifiedModel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.verifiedModel
}

// VerifiedContext returns the engine-verified context window in tokens
// (0 when unverified).
func (s *LlamaServer) VerifiedContext() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.verifiedCtx
}

// EngineContextLimit returns the engine-verified context window ONLY when
// the subprocess is currently alive (starting/running/ready/busy). A dead
// engine reports 0 — a stale window from a previous boot must never clamp
// a plan for a boot that may use a different --ctx-size.
func (s *LlamaServer) EngineContextLimit() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !aliveStates[s.state] {
		return 0
	}
	return s.verifiedCtx
}

// VerifiedReady reports whether the current boot proved real readiness:
// process alive AND /health 200 AND the serving model verified via
// /v1/models. "Ready" in the UI must mean this, not merely a spawned
// subprocess.
func (s *LlamaServer) VerifiedReady() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return aliveStates[s.state] && s.verifiedModel != ""
}

// Caps returns the capability profile in force for the current/last boot.
func (s *LlamaServer) Caps() *EngineCaps {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.caps.Clone()
}

// waitReadySignaled polls /health until 200, but aborts immediately when
// the subprocess exits or the timeout passes.
func (s *LlamaServer) waitReadySignaled(
	cfg *config.Config,
	timeout time.Duration,
	exit *procExit,
) error {
	deadline := time.Now().Add(timeout)

	url := fmt.Sprintf(
		"http://%s:%d/health",
		cfg.LlamaHost,
		cfg.LlamaPort,
	)

	client := &http.Client{
		Timeout: 2 * time.Second,
	}

	for time.Now().Before(deadline) {
		if resp, err := client.Get(url); err == nil {
			_ = resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}

		select {
		case <-exit.done:
			return s.exitError(exit.err)

		case <-time.After(400 * time.Millisecond):
		}
	}

	select {
	case <-exit.done:
		return s.exitError(exit.err)

	default:
	}

	tail := s.tailLines(6)

	msg := fmt.Sprintf(
		"llama.cpp did not become ready within %v "+
			"(the model may be too large for this machine)",
		timeout,
	)

	if tail != "" {
		msg += "\n\nEngine output (last lines):\n" + tail
	}

	return fmt.Errorf("%s", msg)
}

func (s *LlamaServer) exitError(err error) error {
	code := 0
	if c := exitCodeOf(err); c != nil {
		code = *c
	}

	return &exitFailure{
		err:  explainExit(err),
		tail: s.errRing.lines(),
		code: code,
	}
}

type exitFailure struct {
	err  error
	tail []string

	// code is the raw process exit code when the child actually ran and
	// exited (0 = unknown/not a process exit). v1.3.6: loader-class
	// detection and diagnostics decode from this field.
	code int
}

func explainExit(err error) error {
	if err == nil {
		return fmt.Errorf("llama.cpp exited during startup")
	}

	// v1.3.6 (spec §4): decode Windows loader/runtime failures into
	// first-class diagnostics with advice instead of the weak
	// "exit status 0xc0000139".
	if code := exitCodeOf(err); code != nil {
		if lf, ok := classifyLoaderExit(*code); ok {
			return loaderFailureError(lf, "")
		}
	}

	if strings.Contains(err.Error(), "3221225781") ||
		strings.Contains(err.Error(), "0xc0000135") {
		return fmt.Errorf(
			"llama.cpp could not start: a required Windows DLL is missing. "+
				"Install the free Microsoft Visual C++ Redistributable (64-bit) "+
				"from https://aka.ms/vs/17/release/vc_redist.x64.exe "+
				"and start again: %v",
			err,
		)
	}

	return fmt.Errorf(
		"llama.cpp exited during startup: %v",
		err,
	)
}

func (e *exitFailure) Error() string {
	msg := "llama.cpp exited during startup"

	if e.err != nil {
		msg = e.err.Error()
	}

	if tail := compactLines(e.tail, 12); tail != "" {
		msg += "\n\nEngine output (last lines):\n" + tail
	}

	return msg
}

func (e *exitFailure) Unwrap() error {
	return e.err
}

func (s *LlamaServer) tailLines(n int) string {
	return compactLines(s.errRing.lines(), n)
}

func compactLines(lines []string, n int) string {
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}

	var kept []string

	for _, line := range lines {
		line = strings.TrimSpace(line)

		if line == "" {
			continue
		}

		if len(line) > 200 {
			line = line[:200] + "…"
		}

		kept = append(kept, line)
	}

	return strings.Join(kept, "\n")
}

func needsNewerEngine(err error) bool {
	if err == nil {
		return false
	}

	msg := strings.ToLower(err.Error())

	for _, sig := range []string{
		"unknown model architecture",
		"unknown architecture",
		"unsupported architecture",
		"unknown model type",
		"unrecognized",
	} {
		if strings.Contains(msg, sig) {
			return true
		}
	}

	return false
}

// commitPendingEngineUpdate commits the deferred model-architecture
// engine update once the compat ladder has VERIFIED the new engine
// (StateReady). Called only from startLocked paths (switchMu held);
// a no-op when no deferred update is pending. v1.3.7.
func (s *LlamaServer) commitPendingEngineUpdate() {
	if s.pendingEngineUpdate == nil {
		return
	}

	staged := s.pendingEngineUpdate
	s.pendingEngineUpdate = nil

	staged.Commit()

	logging.Default().Info("engine",
		"model-architecture engine update verified ready — build %s committed as the active engine (next boot probes it)",
		staged.Tag())
}

// rollbackPendingEngineUpdate restores the previous engine package after
// the compat ladder FAILED to verify the deferred model-architecture
// update (startLocked exit). Called only from startLocked paths
// (switchMu held); a no-op when nothing is pending or the update already
// committed. v1.3.7.
func (s *LlamaServer) rollbackPendingEngineUpdate() {
	if s.pendingEngineUpdate == nil {
		return
	}

	staged := s.pendingEngineUpdate
	s.pendingEngineUpdate = nil

	if err := staged.Rollback(); err != nil {
		logging.Default().Warn("engine",
			"rollback of the unverified model-architecture engine update failed: %v", err)
		return
	}

	logging.Default().Warn("engine",
		"model-architecture engine update failed startup verification — previous package restored")
}

func (s *LlamaServer) updateEngineForModel(cfg *config.Config) bool {
	if s.engineUpdateTried {
		return false
	}

	s.engineUpdateTried = true

	if netcheck.IsOffline() {
		s.logf(
			"model needs a newer engine but the machine is offline — skipping auto-update",
		)
		return false
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Minute,
	)
	defer cancel()

	latest, err := updater.LatestTag(ctx)
	if err != nil || latest == "" {
		s.logf(
			"could not find a newer engine: %v",
			err,
		)
		return false
	}

	// v1.7.4 (P0 #3, B): the EFFECTIVE installed tag — the recorded tag, or
	// the committed manifest beside the binary when the state file lost it.
	current := updater.EffectiveInstalledEngineTag(cfg)

	if current == "" {
		current = updater.DefaultEngineTag
	}

	if latest == current {
		s.logf(
			"engine %s is already the newest release — "+
				"the model is still not loadable",
			current,
		)
		return false
	}

	s.logf(
		"this model needs a newer llama.cpp — updating %s → %s",
		current,
		latest,
	)

	logging.Default().Info(
		"engine",
		"auto-updating engine for new model architecture: %s → %s",
		current,
		latest,
	)

	s.setState(StateDownloading)

	// v1.3.7: the model-architecture auto-update now uses the SAME
	// deferred-commit transactional install as every other engine update
	// (the v1.3.6 path passed eng=nil, which selected the legacy
	// stop/download/copy/restart choreography: InstallStaged committed
	// IMMEDIATELY — no startup verification, no rollback, and the
	// last-known-good package was deleted by Commit before the new binary
	// had ever been launched). The ladder's next pass below IS the startup
	// verification: commitPendingEngineUpdate commits on ready, the
	// function-exit rollback restores the previous package on failure.
	staged, err := s.runEngineInstall(ctx, cfg, latest, s.publishDownloadProgress)
	if err != nil {
		s.logf(
			"engine auto-update failed: %v",
			err,
		)

		logging.Default().Warn(
			"engine",
			"auto-update failed: %v",
			err,
		)

		return false
	}

	// The deferred install swapped the new package in WITHOUT committing
	// the tag: the ladder's verification pass decides (see the call site in
	// the compat ladder).
	s.pendingEngineUpdate = staged

	next := s.src.Update(func(c *config.Config) {
		c.EngineCompat = 0
	})

	if err := config.Save(next.ConfigPath(), next); err != nil {
		s.logf("persist engine compat reset: %v", err)
	}

	return true
}

// autoGPUOffload decides GPU layer offload from MEASURED evidence
// (v1.2.6).
//
// Decision ladder, strongest evidence first:
//
//  1. the installed engine's OWN --list-devices enumerated a device →
//     offload is genuinely available;
//  2. a PREVIOUS boot's runtime log measured real offload
//     (OffloadEvidence non-empty) → the same launch posture is proven;
//  3. the engine build does not support enumeration but a Vulkan backend
//     sits beside the binary → the documented weaker fallback (the offload
//     line parsing verifies it at the next boot, feeding ladder step 2).
//
// The v1.2.5 rule — "Vulkan DLL exists + any adapter present" — is gone:
// a DLL beside the binary proves nothing about the devices the engine can
// drive, and a WMI adapter is not an engine capability.
