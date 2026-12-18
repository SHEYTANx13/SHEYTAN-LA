// llama_state.go — runtime state machinery and model utilities: state
// transitions and exit diagnostics, restart episodes/watchdog, log and
// download progress surfaces, model path resolution and local model
// listing. Split verbatim from llama.go (same package, zero API
// changes).

package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/downloader"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/vision"
)

// LoadedModel returns the absolute path of the model currently served.
func (s *LlamaServer) LoadedModel() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.loaded
}

// setState records one state transition and publishes an EngineEvent to
// every subscriber.
func (s *LlamaServer) setState(st string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setStateLocked(st)
}

// setStateLocked performs a transition while s.mu is held. Callers that
// already hold the mutex (MarkBusy) use this to keep the aliveness check
// and the transition atomic.
func (s *LlamaServer) setStateLocked(st string) {
	previous := s.state

	if previous == st {
		return
	}

	s.state = st

	detail := s.detail
	model := ""

	if s.loaded != "" {
		model = filepath.Base(s.loaded)
	}

	ev := EngineEvent{
		State:     st,
		Previous:  previous,
		Model:     model,
		Detail:    detail,
		Timestamp: time.Now(),
	}
	// Live download progress rides along with "downloading"
	// transitions; leaving the state clears it so the UI never shows
	// stale progress.
	if st == StateDownloading {
		ev.Download = s.dlProgress.Load()
	}

	// The subscriber fan-out must never run under s.mu: a slow subscriber
	// would block the state machine. The snapshot+unlock below keeps the
	// non-blocking sends outside the state lock.
	s.subsMu.Lock()
	subs := make([]chan EngineEvent, 0, len(s.subs))
	for _, ch := range s.subs {
		subs = append(subs, ch)
	}
	s.subsMu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// exitDiagnostics is the v1.2.5 evidence bundle captured when the engine
// dies unexpectedly: enough to diagnose the death without a second run.
type exitDiagnostics struct {
	exit        string
	pid         int
	tag         string
	model       string
	state       string
	stopping    bool
	visionState string
	visionMsg   string
	stderrTail  []string
}

// render formats the diagnostics block appended to the unexpected-exit log.
func (d exitDiagnostics) render(stdoutTail []string) string {
	var b strings.Builder

	fmt.Fprintf(&b, "  pid=%d tag=%s model=%s state-before=%s busy=%v stopRequested=%v",
		d.pid, orUnknown(d.tag), d.model, d.state, d.state == StateBusy, d.stopping)

	fmt.Fprintf(&b, "\n  vision=%s", orUnknown(d.visionState))

	if d.visionMsg != "" {
		fmt.Fprintf(&b, " (%s)", d.visionMsg)
	}

	if len(d.stderrTail) > 0 {
		fmt.Fprintf(&b, "\n  stderr tail:\n    %s",
			strings.Join(d.stderrTail, "\n    "))
	}

	if len(stdoutTail) > 0 {
		tail := stdoutTail

		if len(tail) > 8 {
			tail = tail[len(tail)-8:]
		}

		fmt.Fprintf(&b, "\n  stdout tail:\n    %s",
			strings.Join(tail, "\n    "))
	}

	return b.String()
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}

	return s
}

// exitDescription renders an exec error as human evidence: the exit code
// or the terminating signal (unix), never a bare guess. Windows reports
// exit codes only (see exitdetail_windows.go).
func exitDescription(err error) string {
	if err == nil {
		return "clean exit (code 0)"
	}

	var exitErr *exec.ExitError

	if errors.As(err, &exitErr) {
		if code := exitErr.ExitCode(); code >= 0 {
			return fmt.Sprintf("code %d", code)
		}

		if sig := exitSignalPart(err); sig != "" {
			return sig
		}
	}

	return err.Error()
}

// restartBudgetResetAfter is the stability window a boot must reach before
// it counts as a genuinely healthy episode for the watchdog budget. A
// crash-loop (boot → ready → die within seconds) NEVER resets the counter,
// so repeated crashes exhaust the bounded budget and surface as `failed`
// instead of recovering forever. Variable, not const: tests shrink it.
var restartBudgetResetAfter = 60 * time.Second

// beginEpisodeLocked starts a fresh alive episode: a new generation token,
// an armed-stop reset and a cleared detail. The restart budget resets ONLY
// when the previous episode was genuinely stable — a short-lived boot that
// immediately died again keeps its place on the bounded ladder. Callers
// hold s.mu and invoke this ONLY after a verified successful boot.
//
// Returns false when a deliberate Stop() raced the boot: the caller must
// NOT open a new episode and must kill the fresh child instead (the
// shutdown owns the lifecycle).
func (s *LlamaServer) beginEpisodeLocked() bool {
	if s.stopping {
		return false
	}

	s.gen++

	if s.startedAt.IsZero() || time.Since(s.startedAt) >= restartBudgetResetAfter {
		s.restarts = 0
	}

	s.stopping = false
	s.detail = ""
	s.startedAt = time.Now()

	return true
}

// bootCommit is the verdict of the v1.11.1 boot-commit honesty gate.
type bootCommit int

const (
	// bootCommitted: the episode began and Ready was published in the
	// SAME critical section — any later death is classified against an
	// alive state (honest stopped transition + bounded restart).
	bootCommitted bootCommit = iota

	// bootExitObserved: the exit watcher recorded the CURRENT child's
	// death before the commit. The boot must refuse to publish ready —
	// the compatibility ladder owns the retry with a fresh child.
	bootExitObserved

	// bootStopWon: a deliberate Stop() raced the boot; the shutdown
	// owns the lifecycle and the fresh child must be killed.
	bootStopWon
)

// commitBootOutcome performs the ready commit as ONE mutex-serialized
// decision: the death record (exitSeen), the episode begin and the ready
// transition cannot interleave with the exit watcher's classification.
// Before v1.11.1 the episode begin and the ready transition were two
// separate critical sections, and a child dying between its /health 200
// and the ready transition was classified against the transient
// "starting" state — the crash was swallowed silently (no stopped event,
// no restart) while the boot stranded a dead process behind a ready
// label (run 41901967798: TestStopDuringRestartBackoffCancelsRestart,
// "crashed engine never reported stopped").
func (s *LlamaServer) commitBootOutcome() bootCommit {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.exitSeen {
		return bootExitObserved
	}

	if !s.beginEpisodeLocked() {
		return bootStopWon
	}

	// The ready transition rides the SAME critical section: from here
	// on the watcher classifies any death against an alive state.
	s.setStateLocked(StateReady)

	return bootCommitted
}

// abortFreshBoot kills a child that became healthy while a deliberate Stop()
// raced the boot. Deterministic: the child is reaped (bounded) and the state
// machine lands on stopped — a shutdown can never be overwritten by a boot
// that lost the race.
func (s *LlamaServer) abortFreshBoot() {
	s.mu.Lock()
	c := s.cmd
	d := s.exitDone
	s.cmd = nil
	s.exitDone = nil
	s.loaded = ""
	s.mu.Unlock()

	if c != nil && c.Process != nil {
		_ = c.Process.Kill()
	}

	if d != nil {
		select {
		case <-d:
		case <-time.After(3 * time.Second):
		}
	}

	s.setState(StateStopped)
}

// cancelWatchdog cancels any pending watchdog restart and waits (bounded)
// for its goroutine to exit. Called from Stop(): after Stop returns, no
// delayed watchdog can later call Start(). Safe to call any time.
func (s *LlamaServer) cancelWatchdog() {
	s.mu.Lock()
	stopCh, doneCh := s.watchStop, s.watchDone
	s.watchArmed = false
	s.watchStop = nil
	s.watchDone = nil
	s.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}

	if doneCh != nil {
		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
			// The watchdog is mid-Start(); the boot itself honors
			// the stopping flag at its ladder checkpoints, so no
			// engine can survive a completed shutdown because of
			// this.
		}
	}
}

// scheduleAutoRestart implements the watchdog's bounded recovery: restart
// the engine with exponential backoff (1s, 2s, 4s) up to maxAutoRestarts
// times per alive episode. When the budget is spent the engine reports
// failed and only an explicit user action may retry. Deliberate stops are
// honored: the stopping flag suppresses recovery entirely.
//
// v1.2.5 lifecycle ownership: the pending restart is an OWNED, CANCELABLE
// timer (no naked time.Sleep), armed for one specific generation; only one
// restart can be armed at a time; Stop() cancels and reaps it; a stale
// watchdog from an older episode re-validates its generation before acting
// and can never resurrect a newer lifecycle.
func (s *LlamaServer) scheduleAutoRestart(modelPath string) {
	s.mu.Lock()

	if s.stopping {
		s.mu.Unlock()
		return
	}

	if s.watchArmed {
		// Only one restart attempt can be scheduled at a time.
		s.mu.Unlock()
		return
	}

	if s.restarts >= maxAutoRestarts {
		s.detail = fmt.Sprintf(
			"Unexpected exit: engine failed %d times — automatic recovery exhausted: %s",
			s.restarts,
			s.tailLines(3),
		)

		s.mu.Unlock()

		s.setState(StateFailed)

		logging.Default().Error(
			"engine",
			"auto-restart budget exhausted; engine reported as failed",
		)

		return
	}

	s.restarts++

	attempt := s.restarts
	delay := time.Duration(1<<(attempt-1)) * time.Second // 1s, 2s, 4s
	gen := s.gen

	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	s.watchArmed = true
	s.watchStop = stopCh
	s.watchDone = doneCh

	s.mu.Unlock()

	logging.Default().Warn(
		"engine",
		"engine died — automatic restart %d/%d in %v",
		attempt,
		maxAutoRestarts,
		delay,
	)

	s.SetDetail(fmt.Sprintf(
		"Unexpected exit — restarting %d/%d in %v",
		attempt, maxAutoRestarts, delay,
	))

	go func() {
		defer close(doneCh)

		timer := time.NewTimer(delay)
		defer timer.Stop()

		select {
		case <-timer.C:
		case <-stopCh:
			// Canceled: deliberate shutdown (or an explicit
			// teardown) while the restart was pending. No restart.
			return
		}

		s.mu.Lock()
		stale := s.stopping || s.gen != gen
		s.watchArmed = false
		s.watchStop = nil
		s.watchDone = nil
		s.mu.Unlock()

		if stale {
			// A deliberate stop happened during the backoff, or a
			// newer engine episode started: this watchdog is
			// history and must not resurrect anything.
			return
		}

		if err := s.Start(); err != nil {
			logging.Default().Error(
				"engine",
				"auto-restart %d/%d failed: %v",
				attempt,
				maxAutoRestarts,
				err,
			)

			// The next death (or this failure's terminal state) advances
			// the bounded ladder; nothing unbounded ever loops here.
			return
		}

		logging.Default().Info(
			"engine",
			"engine auto-restarted successfully (model %s)",
			filepath.Base(modelPath),
		)
	}()
}

func (s *LlamaServer) logf(
	format string,
	args ...interface{},
) {
	line := fmt.Sprintf(format, args...)
	s.logBuf.add(line)
}

// publishDownloadProgress stores the latest measured progress and fans it
// out to engine-event subscribers (throttled upstream to ~4 Hz). It runs
// on the download goroutine; fan-out is non-blocking by contract.
func (s *LlamaServer) publishDownloadProgress(p downloader.Progress) {
	snapshot := p
	s.dlProgress.Store(&snapshot)

	ev := EngineEvent{
		State:     StateDownloading,
		Timestamp: time.Now(),
		Download:  &snapshot,
	}

	s.subsMu.Lock()
	subs := make([]chan EngineEvent, 0, len(s.subs))
	for _, ch := range s.subs {
		subs = append(subs, ch)
	}
	s.subsMu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// DownloadProgress returns the live engine-asset download progress, or
// nil when nothing is being downloaded.
func (s *LlamaServer) DownloadProgress() *downloader.Progress {
	return s.dlProgress.Load()
}

// CancelDownload aborts an in-flight engine provisioning operation
// (v1.3.6: the unified installer runs under a cancellable context; the
// .part file is kept so a retry can resume instead of restarting).
func (s *LlamaServer) CancelDownload() bool {
	s.mu.Lock()
	cancel := s.updateCancel
	s.mu.Unlock()

	if cancel == nil {
		return false
	}

	cancel()
	return true
}

// ErrNoModelSelected is the v1.5.0 model-first contract error: an
// engine/model load requires an EXPLICIT model selection. It is returned
// by ResolveModelPath when no model name is configured — the resolution
// NEVER falls back to an arbitrary "first .gguf in the directory" — and
// by the runtime prewarm/run gates for the same reason. Callers use
// errors.Is to distinguish "the user must choose a model" from engine
// failures.
var ErrNoModelSelected = errors.New("no model selected")

// ResolveModelPath resolves a configured model name (or path) to a real
// GGUF under modelsDir.
//
// v1.5.0 MODEL-FIRST CONTRACT: an empty name NEVER resolves. The previous
// behavior — returning the first .gguf in directory order — made a fresh
// install (Model="", LlamaAutoStart=true) silently prewarm an ARBITRARY
// model before the user had selected one. Resolution order for a real
// name: absolute path → exact (case-fold) file match → substring match →
// fuzzy token match.
func ResolveModelPath(
	modelsDir,
	name string,
) (string, error) {
	name = strings.TrimSpace(name)

	if name != "" {
		// v1.11.1 path-injection: `name` is USER-SELECTED (config/API). The
		// explicit-external-path capability is kept for ABSOLUTE paths —
		// validated NUL-free and used verbatim, nothing appended. A
		// relative name is never resolved against the process CWD anymore;
		// it is matched against the models dir below (the documented
		// resolution order: absolute path → exact → substring → fuzzy).
		if strings.ContainsRune(name, '\x00') {
			return "", fmt.Errorf("invalid model %q: contains NUL", name)
		}
		if filepath.IsAbs(name) {
			abs := filepath.Clean(name)
			// v1.11.1 sink-level rooting: the rooted-shape gate is the
			// lexical half of the selected-host-path contract enforced
			// at the point of use.
			if hostPathShape.MatchString(abs) {
				if fi, err := os.Stat(abs); err == nil && !fi.IsDir() {
					return abs, nil
				}
			}
		}
	}

	entries, err := os.ReadDir(modelsDir)
	if err != nil {
		if name == "" {
			return "",
				fmt.Errorf(
					"%w — and the models dir %s is empty or missing "+
						"(drop a .gguf file inside it, then pick one)",
					ErrNoModelSelected,
					modelsDir,
				)
		}

		return "",
			fmt.Errorf(
				"cannot read models dir %s: %w",
				modelsDir,
				err,
			)
	}

	var files []string

	for _, e := range entries {
		if e.IsDir() ||
			!strings.HasSuffix(
				strings.ToLower(e.Name()),
				".gguf",
			) {
			continue
		}

		files = append(files, e.Name())
	}

	if name == "" {
		if len(files) == 0 {
			return "",
				fmt.Errorf(
					"%w — no .gguf files in %s yet (drop a model file inside it, then pick one)",
					ErrNoModelSelected,
					modelsDir,
				)
		}

		return "",
			fmt.Errorf(
				"%w — %d local model(s) are available in %s; pick one in the Model Selector first",
				ErrNoModelSelected,
				len(files),
				modelsDir,
			)
	}

	if len(files) == 0 {
		return "",
			fmt.Errorf(
				"no .gguf files in %s — drop a model file inside it and try again",
				modelsDir,
			)
	}

	for _, f := range files {
		if strings.EqualFold(f, name) {
			return filepath.Join(modelsDir, f), nil
		}
	}

	lower := strings.ToLower(name)

	for _, f := range files {
		if strings.Contains(
			strings.ToLower(f),
			lower,
		) {
			return filepath.Join(modelsDir, f), nil
		}
	}

	tokens := fuzzyTokens(name)

	if len(tokens) > 0 {
		for _, f := range files {
			lf := strings.ToLower(f)
			all := true

			for _, tok := range tokens {
				if !strings.Contains(lf, tok) {
					all = false
					break
				}
			}

			if all {
				return filepath.Join(modelsDir, f), nil
			}
		}
	}

	return "",
		fmt.Errorf(
			"no .gguf in %s matches %q (have: %s)",
			modelsDir,
			name,
			strings.Join(files, ", "),
		)
}

func fuzzyTokens(name string) []string {
	var toks []string

	for _, field := range strings.Fields(
		strings.ToLower(name),
	) {
		var cur strings.Builder

		for _, r := range field {
			if (r >= 'a' && r <= 'z') ||
				(r >= '0' && r <= '9') {
				cur.WriteRune(r)
			}
		}

		if cur.Len() > 0 {
			toks = append(toks, cur.String())
		}
	}

	return toks
}

func llamaBinaryName() string {
	switch runtime.GOOS {
	case "windows":
		return "llama-server.exe"
	case "darwin":
		return "llama-server"
	default:
		return "llama-server"
	}
}

func ListLocalModels(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var out []string

	for _, e := range entries {
		if e.IsDir() ||
			!strings.HasSuffix(
				strings.ToLower(e.Name()),
				".gguf",
			) {
			continue
		}

		if vision.IsMMProj(e.Name()) {
			continue
		}

		out = append(out, e.Name())
	}

	return out
}

func (s *LlamaServer) ListLoadedModels() ([]string, error) {
	if !s.IsRunning() {
		return nil,
			fmt.Errorf("llama.cpp server not running")
	}

	cfg := s.src.Load()

	url := fmt.Sprintf(
		"http://%s:%d/v1/models",
		cfg.LlamaHost,
		cfg.LlamaPort,
	)

	// v1.1.4: bounded request. The previous plain http.Get could hang an
	// HTTP handler forever when the engine stopped answering mid-poll.
	client := &http.Client{Timeout: 5 * time.Second}

	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}

	if err := json.NewDecoder(
		resp.Body,
	).Decode(&body); err != nil {
		return nil, err
	}

	var out []string

	for _, model := range body.Data {
		out = append(out, model.ID)
	}

	return out, nil
}

func PortInUse(host string, port int) bool {
	addr := fmt.Sprintf(
		"%s:%d",
		host,
		port,
	)

	l, err := net.Listen(
		"tcp",
		addr,
	)
	if err != nil {
		return true
	}

	_ = l.Close()
	return false
}

type lineWriter struct {
	buf []byte
	cb  func(string)
}

func newLineWriter(
	cb func(string),
) *lineWriter {
	return &lineWriter{
		cb: cb,
	}
}

func (w *lineWriter) Write(
	p []byte,
) (int, error) {
	w.buf = append(w.buf, p...)

	for {
		i := -1

		for j, b := range w.buf {
			if b == '\n' {
				i = j
				break
			}
		}

		if i < 0 {
			break
		}

		line := strings.TrimRight(
			string(w.buf[:i]),
			"\r",
		)

		w.buf = w.buf[i+1:]
		w.cb(line)
	}

	return len(p), nil
}
