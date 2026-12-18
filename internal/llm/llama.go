package llm

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/downloader"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/updater"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/vision"
)

// Engine lifecycle states (v1.1.3 spec): the backend process state is
// authoritative and the UI may never invent any of these.
//
//	idle        fresh manager, nothing attempted yet
//	downloading engine binary is being fetched
//	starting    subprocess spawned, model loading (health pending)
//	ready       healthy: /health 200, model loaded, no inference in flight
//	running     subprocess alive and serving (superset of ready/busy)
//	busy        inference request in flight
//	stopping    deliberate shutdown in progress
//	stopped     terminated deliberately (or died without auto-restart armed)
//	failed      terminal failure after bounded retries
const (
	StateIdle        = "idle"
	StateDownloading = "downloading"
	StateStarting    = "starting"
	StateReady       = "ready"
	StateRunning     = "running"
	StateBusy        = "busy"
	StateStopping    = "stopping"
	StateStopped     = "stopped"
	StateFailed      = "failed"
)

// aliveStates are the states in which the subprocess is alive and the
// HTTP endpoint is expected to answer.
var aliveStates = map[string]bool{
	StateRunning: true,
	StateReady:   true,
	StateBusy:    true,
}

// EngineEvent is one state transition published to subscribers (API/WS).
type EngineEvent struct {
	State     string    `json:"state"`
	Previous  string    `json:"previous"`
	Model     string    `json:"model,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	Timestamp time.Time `json:"timestamp"`
	// Download carries live asset-download progress (phase, bytes,
	// speed, ETA, source, verification) while the state is
	// "downloading" — the v1.2.3 Download Manager surfaces REAL
	// measured progress instead of a bare state label. Nil outside
	// downloads.
	Download *downloader.Progress `json:"download,omitempty"`
}

// LlamaServer manages a llama.cpp server subprocess. This is the standalone
// inference engine that replaces LM Studio's local server.
type LlamaServer struct {
	// src is the live configuration source. Engine starts capture one
	// consistent snapshot; health probes read the current value.
	// (v1.1.4: replaced the shared mutable *Config which raced the HTTP
	// config patcher.)
	src     *config.Source
	cmd     *exec.Cmd
	mu      sync.Mutex
	state   string
	detail  string
	logBuf  *ringBuffer
	errRing *ringBuffer
	// outRing is the bounded tail of the engine's OWN stdout load output
	// (v1.11.2): when a GPU candidate fails to prove execution, its
	// load_tensors lines are included in the failure diagnosis so the
	// reason (device rejected, CPU fallback, driver mismatch) is visible
	// instead of an opaque refusal.
	outRing *ringBuffer

	loaded   string // absolute path of the model currently loaded by the subprocess
	switchMu sync.Mutex

	// mmproj is the multimodal projector the engine was launched with.
	// Empty when the engine runs text-only.
	mmproj string

	// visionState / visionReason carry the v1.2.0 vision readiness state
	// machine for the RUNNING (or last) boot: loading → ready when the
	// projector survives a verified boot, degraded after the bounded
	// text-only retry, failed when an explicit override could not resolve
	// or the boot failed outright. Between boots it holds the evidence-
	// backed capability evaluation for the configured model. Guarded by mu.
	visionState  vision.State
	visionReason string

	// engineUpdateTried prevents repeated engine self-updates during one
	// application run.
	engineUpdateTried bool

	// restarts counts auto-restart attempts for the CURRENT alive episode;
	// reset on each successful Start. Bounded by maxAutoRestarts.
	restarts int

	// gen is the lifecycle episode counter (v1.2.5). Incremented on every
	// successful boot; a watchdog armed for episode N may only act while
	// gen == N. This is what makes a stale restart from an OLDER engine
	// episode unable to resurrect an engine after a newer lifecycle has
	// started or stopped.
	gen uint64

	// watchdog ownership (v1.2.5). Exactly one pending restart can be
	// armed at a time; Stop() cancels it and waits for the goroutine to
	// exit, so after Stop() completes no delayed watchdog can call Start().
	// Guarded by mu. watchStop is closed to cancel; watchDone is closed by
	// the watchdog goroutine on exit.
	watchArmed bool
	watchStop  chan struct{}
	watchDone  chan struct{}

	// startedAt is the time of the last successful boot (v1.1.5: the
	// measured uptime base for backend Metrics).
	startedAt time.Time

	// stopping arms the deliberate-shutdown flag so the exit watcher's
	// auto-restart is suppressed while Stop() runs.
	stopping bool

	// exitDone is the CURRENT process's watcher-done channel: closed by
	// the watcher goroutine after cmd.Wait() has returned. Stop() waits
	// on it (bounded) so a killed child is fully reaped — and on Windows
	// its executable unlocked — before Stop reports completion.
	// Guarded by mu. Nil when no process is owned.
	exitDone chan struct{}

	// exitSeen records that the exit watcher observed the CURRENT
	// child's death (v1.11.1 boot-commit honesty gate, run
	// 41901967798). The watcher sets it in the same critical section
	// that confiscates cmd, and the boot's ready-commit re-reads it
	// under the SAME mutex: a child that dies between its /health 200
	// and the ready commit can no longer be classified against the
	// transient "starting" state — a classification that silently
	// swallowed the death (no stopped event, no watchdog) while the
	// boot stranded a dead process behind a ready label. Reset at
	// every spawn. Guarded by mu.
	exitSeen bool

	// caps is the engine capability profile in force for the CURRENT or
	// last boot (Phase 7). Guarded by mu. Resolved per boot from the
	// persisted verified profile / --help detection, then persisted again
	// after a verified successful startup.
	caps *EngineCaps

	// verifiedModel / verifiedCtx record what the startup state machine
	// actually verified after /health went 200 (Phase 7): the served model
	// list and the engine-reported context capability. Empty/0 when the
	// verification probe was unavailable — the UI must never present a
	// stronger claim than what was verified.
	verifiedModel string
	verifiedCtx   int

	// offloadEvidence (v1.2.6) is the MEASURED runtime offload line the
	// engine printed during the CURRENT boot (e.g. "offloaded
	// 33/33 layers to GPU"). Empty = no offload observed yet — an honest
	// unknown, never a guess. Guarded by mu.
	//
	// v1.8.6 PER-BOOT TRUTH: the line is RESET at every launch
	// (launchArgs) — evidence belongs to the process boot that
	// produced it, so a restart or model swap can never inherit the
	// previous boot's GPU execution claim. Each boot re-proves.
	offloadEvidence string

	// gpuCandidateProving (v1.8.6) is true ONLY while a bounded GPU
	// candidate transaction is PROVING the Vulkan variant inside
	// updateEngineVariantTx (extraVerify != nil): the candidate launch
	// may enable GPU offload from SELECTION evidence (enumeration) —
	// the transaction's verification hook then REQUIRES the measured
	// offload line, so the proof is still enforced downstream. A
	// normal serving launch never sets this: serving AUTO stays
	// CPU-safe until execution is proven. Guarded by mu.
	gpuCandidateProving bool

	// runGate (v1.9.4) is the run-coordination seam installed by the
	// API layer (anyRunActive): it reports whether an agent/chat run
	// is live RIGHT NOW. updateEngineVariantTx consults it at the
	// DESTRUCTIVE boundary — before stopping a RUNNING engine — so an
	// engine-changing transaction can never tear the serving engine
	// out from under an active generation. The caller-side eligibility
	// check evaluates the same condition once, BEFORE a transaction
	// that can legitimately run for many minutes (download → swap →
	// verify → rollback); without this re-check the gate is
	// check-then-act across that whole window. Guarded by mu.
	runGate func() bool

	// admission (v1.9.5) is the run-ADMISSION half of the same
	// coordination: while an engine-mutation claim is held, new run
	// admission is refused by the API layer, closing the TOCTOU
	// window between the destructive-boundary check and the stop.
	// Guarded by mu.
	admission EngineAdmission

	// mutationClaimed (v1.9.5) mirrors an held admission claim for
	// the advisory EngineMutationActive signal. Guarded by mu.
	mutationClaimed bool

	// subs receive every state transition (never blocked; slow subscribers
	// drop events). Registered via SubscribeEvents.
	subsMu sync.Mutex
	subs   map[int]chan EngineEvent
	subSeq int

	// dlJob / dlProgress expose the v1.2.3 Download Manager job while
	// an engine asset (llama.cpp archive, future model packages) is
	// being fetched: measured progress for the UI and a cancellation
	// handle. dlProgress is nil outside downloads.
	dlJob      atomic.Pointer[downloader.Job]
	dlProgress atomic.Pointer[downloader.Progress]

	// v1.3.6 (spec §4/§7): first-class failure diagnostics. lastPreflight
	// records the last preflight evidence; lastFailure the last decoded
	// startup failure (exit code, decoded Windows loader class, tails).
	// Both are guarded by mu and surfaced through EngineDiagnostics and
	// /api/engine — the UI must render the REAL failure, never a spinner.
	lastPreflight *EnginePreflight
	lastFailure   *EngineFailureReport

	// updateCancel (v1.3.6) cancels an in-flight provisioning operation
	// driven through the unified installer (CancelDownload). Guarded by mu.
	updateCancel context.CancelFunc

	// testStagedArchive (test seam, v1.3.6): when non-empty,
	// UpdateEngineNow runs the transaction from this archive instead
	// of downloading — deterministic CI without a network.
	testStagedArchive string

	// pendingEngineUpdate holds the DEFERRED-COMMIT staged install of the
	// auto-update-for-model path (v1.3.7). The compat ladder's next pass is
	// the startup verification: it COMMITS when the engine reaches ready and
	// a function-exit deferred rollback restores the last-known-good package
	// when it does not. Touched only under switchMu (startLocked paths).
	pendingEngineUpdate *updater.StagedInstall
}

// maxAutoRestarts bounds the watchdog's automatic recovery attempts per
// alive episode. Retries are bounded by design: after this many backoff
// restarts the engine reports failed and waits for explicit user action.
const maxAutoRestarts = 3

type ringBuffer struct {
	mu   sync.Mutex
	buf  []string
	head int
	size int
}

func newRing(n int) *ringBuffer {
	return &ringBuffer{
		buf:  make([]string, n),
		size: n,
	}
}

func (r *ringBuffer) add(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.buf[r.head] = s
	r.head = (r.head + 1) % r.size
}

func (r *ringBuffer) lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]string, 0, r.size)

	for i := 0; i < r.size; i++ {
		idx := (r.head + i) % r.size

		if r.buf[idx] != "" {
			out = append(out, r.buf[idx])
		}
	}

	return out
}

func (r *ringBuffer) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.buf = make([]string, r.size)
	r.head = 0
}

// NewLlamaServer returns a manager bound to the live config source.
func NewLlamaServer(src *config.Source) *LlamaServer {
	return &LlamaServer{
		src:     src,
		state:   StateIdle,
		logBuf:  newRing(500),
		errRing: newRing(64),
		outRing: newRing(64),
		subs:    make(map[int]chan EngineEvent),
	}
}

// ErrEngineBusyWithRun is the v1.9.4 coordination refusal: an
// engine-changing transaction reached its destructive boundary (stopping
// a RUNNING engine) while a run is active. The transaction fails CLOSED
// — the serving engine is never torn down under an active generation.
var ErrEngineBusyWithRun = errors.New(
	"a run is active — engine variant transaction deferred to protect the live generation")

// SetRunGate installs the run-coordination seam (the API layer's
// anyRunActive). The gate is consulted by updateEngineVariantTx at the
// destructive boundary; nil (tests without an API layer) preserves the
// historical behavior.
func (s *LlamaServer) SetRunGate(gate func() bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.runGate = gate
}

// EngineAdmission (v1.9.5, P1) is the admission-control half of the
// engine/run coordination. It closes the check-then-act window between
// the transaction's destructive-boundary gate check and the Stop() that
// follows it: while a transaction holds the mutation claim, run
// admission is refused deterministically, so a run accepted before the
// claim is visible to the claim's atomic `live` verdict, and a run
// admitted after the claim never exists. Implementations must make
// BeginEngineMutation and run registration linearizable (the API server
// takes both under the same runsMu critical section).
//
// The returned `live` verdict is the authoritative "a run is already
// active" answer for the destructive boundary: when true the caller
// must NOT take the claim and must refuse the transaction.
type EngineAdmission interface {
	// BeginEngineMutation atomically (with respect to run admission)
	// records the engine-mutation claim and reports whether a run is
	// already live. When live is true no claim was taken.
	BeginEngineMutation() (live bool)
	// EndEngineMutation releases a claim taken by a successful
	// BeginEngineMutation. Never called when live was true.
	EndEngineMutation()
}

// SetAdmissionControl installs the admission-control seam. nil (tests
// without an API layer) preserves the historical behavior: the
// destructive-boundary run gate alone.
func (s *LlamaServer) SetAdmissionControl(a EngineAdmission) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.admission = a
}

// EngineMutationActive reports whether an engine-mutation claim is
// currently held — the fast advisory signal admission pre-checks use
// for a deterministic early refusal. The airtight coordination remains
// the BeginEngineMutation critical section itself.
func (s *LlamaServer) EngineMutationActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.mutationClaimed
}

// runActiveNow reports the installed gate's verdict under mu. A nil gate
// (never wired) reports false — the transaction then behaves exactly as
// before v1.9.4.
func (s *LlamaServer) runActiveNow() bool {
	s.mu.Lock()
	gate := s.runGate
	s.mu.Unlock()

	if gate == nil {
		return false
	}

	return gate()
}

// InvalidSamplingConfigError is the v1.6.1 P0 classification: the launch
// was refused because a sampling value in the configuration is
// parser-invalid (the in-the-wild "--repeat-penalty 0" rejection).
//
// It is DETERMINISTIC: no compatibility level, option repair, engine
// update or accelerator fallback can ever make the value work, so the
// compatibility ladder and the retry loop are never entered for it. The
// message names the field, the violated rule and the fix so the user can
// act immediately.
type InvalidSamplingConfigError struct {
	Problems []config.SamplingProblem
}

func (e *InvalidSamplingConfigError) Error() string {
	out := "engine start refused — invalid sampling configuration (fix these values, then start again):"

	for _, p := range e.Problems {
		out += "\n  " + p.String()
	}

	return out
}

// validateSamplingForLaunch is the authoritative pre-launch gate: it runs
// BEFORE any engine process exists — before the ownership lease decision,
// before the engine download/provision path, before the capability probe
// and long before the compatibility ladder. See internal/config/sampling.go
// for the defect narrative and the exact rule set.
//
// v1.6.2 audit closure: the raw user extra arguments (llamaExtraArgs) are
// linted here too — a malformed numeric argument in the extra string is
// as deterministic as a bad repeatPenalty and must fail the same way
// (zero spawns, no ladder, no accelerator downgrade for a config typo).
func validateSamplingForLaunch(cfg *config.Config) error {
	if cfg == nil {
		return nil
	}

	problems := config.ValidateSamplingOptions(cfg.LLM)
	problems = append(problems, config.ValidateExtraArgs(cfg.LlamaExtraArgs)...)

	if len(problems) > 0 {
		return &InvalidSamplingConfigError{Problems: problems}
	}

	return nil
}

// SubscribeEvents registers a channel receiving every engine state
// transition. The returned func unsubscribes. Channels are buffered;
// slow consumers drop transitions rather than block the engine.
func (s *LlamaServer) SubscribeEvents() (<-chan EngineEvent, func()) {
	s.subsMu.Lock()
	defer s.subsMu.Unlock()

	ch := make(chan EngineEvent, 32)
	s.subSeq++
	id := s.subSeq
	s.subs[id] = ch

	return ch, func() {
		s.subsMu.Lock()
		defer s.subsMu.Unlock()

		if _, ok := s.subs[id]; ok {
			// v1.11.1: the channel is deliberately NOT closed. The fan-out
			// snapshots subscribers under subsMu but sends OUTSIDE it;
			// closing here could race a send on a snapshotted channel
			// (send on a closed channel panics — a worse fate than a
			// dropped event, and tests unsubscribe while the watchdog may
			// still publish). The abandoned channel is garbage-collected;
			// every consumer is select-based and never relies on closure.
			delete(s.subs, id)
		}
	}
}

// Detail returns the latest human-readable engine detail (failure reason,
// recovery note). Empty when nothing noteworthy happened.
func (s *LlamaServer) Detail() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.detail
}

// SetDetail records a human-readable state detail.
func (s *LlamaServer) SetDetail(detail string) {
	s.mu.Lock()
	s.detail = detail
	s.mu.Unlock()
}

// IsAlive reports whether the subprocess is alive and serving.
func (s *LlamaServer) IsAlive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return aliveStates[s.state]
}

// MarkBusy flips the healthy engine between ready and busy around an
// inference request. It is a no-op unless the engine is alive — remote
// providers and adopted engines never report busy through this path.
//
// v1.1.4: the whole transition runs under one mutex acquisition. The
// previous version checked aliveness, released the lock, then re-locked in
// setState — a process death inside that window could be overwritten by a
// stale busy/ready transition.
func (s *LlamaServer) MarkBusy(busy bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !aliveStates[s.state] || s.stopping {
		return
	}

	switch {
	case busy && s.state != StateBusy:
		s.setStateLocked(StateBusy)
	case !busy && s.state == StateBusy:
		s.setStateLocked(StateReady)
	}
}

// State returns the current server state.
func (s *LlamaServer) State() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.state
}

// Logs returns the most recent log lines from the subprocess.
func (s *LlamaServer) Logs() []string {
	return s.logBuf.lines()
}

// IsRunning returns true if the subprocess is alive and listening.
// Both the coarse "running" and the fine-grained "ready"/"busy" states
// count: callers only care whether the endpoint is expected to answer.
func (s *LlamaServer) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return aliveStates[s.state]
}
