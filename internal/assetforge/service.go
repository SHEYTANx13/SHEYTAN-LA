package assetforge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/llm"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// EngineProvider returns the generation backend the stack selected (the
// same authority the chat surface uses). It may return nil while the
// engine is not wired — the service answers the typed ErrNoEngine.
type EngineProvider func() llm.Backend

// GenerationTimeout bounds ONE model generation (the engine's own
// cancellation contract applies underneath; this is the asset surface's
// own ceiling — never unbounded work).
const GenerationTimeout = 5 * time.Minute

// Queue/work-pool bounds (run 46208038529 work order: "improve workload
// queuing" + "add smart routing with Go for maximum multi tasking"):
// generations drain through ONE bounded queue served by a FIXED worker
// pool — never a goroutine per request blocked on a semaphore. The
// queue depth is observable (QueuePosition) and a full queue is a typed
// refusal, not silent unbounded growth.
const (
	QueueDepth     = 64 // bounded pending queue
	WorkerPoolSize = 2  // fixed engine-parallelism (the old 2-slot gate)
	maxHistory     = 24
	maxJobEvents   = 20 // bounded per-job event trace (ring, oldest dropped)
)

// JobEvent is one bounded trace entry of a job's lifecycle — the debug/
// log-catch surface of the creator (what happened, when, in order).
type JobEvent struct {
	At    time.Time `json:"at"`
	Stage string    `json:"stage"`
	Note  string    `json:"note,omitempty"`
}

// Job is one tracked generation.
type Job struct {
	ID        string       `json:"id"`
	State     string       `json:"state"` // queued | running | done | failed
	Kind      Kind         `json:"kind"`
	Brief     string       `json:"brief"`
	Error     string       `json:"error,omitempty"`
	Result    *ModelResult `json:"result,omitempty"`
	CreatedAt time.Time    `json:"createdAt"`
	UpdatedAt time.Time    `json:"updatedAt"`
	Events    []JobEvent   `json:"events,omitempty"`

	// QueuePosition is the live 1..N slot of a queued job (0 otherwise);
	// attached on read, never stored.
	QueuePosition int `json:"queuePosition,omitempty"`
}

// Service is the process-wide GUI Asset Creator authority. Ownership:
// one store, ONE bounded queue drained by a FIXED worker pool, no
// goroutine leaks (every job runs under its own bounded context;
// finished jobs never hold state beyond the store bound).
type Service struct {
	mu      sync.Mutex
	jobs    map[string]*Job
	order   []string
	seq     uint64
	engine  EngineProvider
	queue   chan queuedJob
	imageMu sync.Mutex
	image   *ImageInfo

	// cancels holds the per-job cancel func from ENQUEUE until the job
	// reaches a terminal state (run 46937940834 fix): a generation's
	// lifetime belongs to the SERVICE, never to the caller's request
	// context — the HTTP handler that enqueued the job returns
	// immediately, and Go cancels a request context the moment its
	// handler returns. Binding the queued work to that context killed
	// every queued generation with "context canceled" (the GUI Asset
	// Creator always-error defect). Cancelling is now an explicit
	// operator action via Cancel(id).
	cancels map[string]context.CancelFunc
}

// queuedJob is one pending generation traveling through the queue (the
// full closure the worker needs — nothing is re-read from the request).
// ctx is the SERVICE-OWNED cancellable context created at enqueue time —
// deliberately NOT a caller/request context.
type queuedJob struct {
	ctx       context.Context
	id        string
	brief     Brief
	grounding *ImageInfo
	imageData []byte
}

// New constructs the service over the stack's engine provider and starts
// the fixed worker pool (the ONE place goroutines are created for
// generation work; exactly WorkerPoolSize of them, forever).
func New(engine EngineProvider) *Service {
	s := &Service{
		jobs:    make(map[string]*Job, maxHistory),
		engine:  engine,
		queue:   make(chan queuedJob, QueueDepth),
		cancels: make(map[string]context.CancelFunc),
	}

	for i := 0; i < WorkerPoolSize; i++ {
		go s.worker()
	}

	return s
}

// SetImageReference stores the extracted palette of the operator's
// reference picture (the picture itself is NOT retained — only the
// deterministic palette read and, when the operator opts into vision,
// the bytes passed straight through to the next generation's turn).
func (s *Service) SetImageReference(info *ImageInfo) {
	s.imageMu.Lock()
	s.image = info
	s.imageMu.Unlock()
}

// EngineWired reports whether a generation engine is reachable right now
// (the honest empty-state signal for the UI).
func (s *Service) EngineWired() bool {
	if s.engine == nil {
		return false
	}

	return s.engine() != nil
}

// ImageReference returns the current reference read (nil when none).
func (s *Service) ImageReference() *ImageInfo {
	s.imageMu.Lock()
	defer s.imageMu.Unlock()

	if s.image == nil {
		return nil
	}

	cp := *s.image

	return &cp
}

// Generate enqueues ONE bounded generation and returns its job id. The
// job moves queued → running → done | failed and is observable via Job;
// its queue position is part of the observable state.
//
// Deliberately NO context parameter (run 46937940834 root cause): the
// generation is QUEUED work whose lifetime the service owns — a caller's
// request context dies when the HTTP handler returns (long before a
// worker picks the job), so threading one in would cancel every queued
// generation. Cancellation is the explicit Cancel(id) path.
func (s *Service) Generate(brief Brief, imageData []byte) (string, error) {
	if err := brief.validate(); err != nil {
		return "", err
	}

	engine := s.engine
	if engine == nil || engine() == nil {
		return "", ErrNoEngine
	}

	var grounding *ImageInfo
	if ref := s.ImageReference(); ref != nil {
		grounding = ref
		brief.Palette = ref.Palette
	}

	// The job's context is created HERE, owned by the service, and its
	// cancel func stays reachable for Cancel(id) until the job is
	// terminal — the enqueue caller's context (if any) is irrelevant.
	jobCtx, cancel := context.WithCancel(context.Background())

	s.mu.Lock()
	s.seq++
	id := fmt.Sprintf("asset-%d-%d", s.seq, time.Now().UnixNano())
	job := &Job{
		ID:        id,
		State:     "queued",
		Kind:      brief.Kind,
		Brief:     brief.Prompt,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	s.jobs[id] = job
	s.order = append(s.order, id)
	s.cancels[id] = cancel
	for len(s.order) > maxHistory {
		delete(s.jobs, s.order[0])
		s.order = s.order[1:]
	}
	s.mu.Unlock()

	s.event(id, "queued", fmt.Sprintf("brief accepted (%s) — waiting for a free worker", brief.Kind))

	qj := queuedJob{ctx: jobCtx, id: id, brief: brief, grounding: grounding, imageData: imageData}
	select {
	case s.queue <- qj:
	default:
		// The bounded queue is FULL: a typed refusal, and the job record
		// is removed again — never silent unbounded growth.
		s.mu.Lock()
		delete(s.jobs, id)
		delete(s.cancels, id) // the refused job is gone: no cancel handle may leak
		for i, o := range s.order {
			if o == id {
				s.order = append(s.order[:i], s.order[i+1:]...)

				break
			}
		}
		s.mu.Unlock()

		return "", ErrQueueFull
	}

	return id, nil
}

// worker drains the generation queue (exactly WorkerPoolSize of these
// run for the lifetime of the service — the smart-routing cap on engine
// parallelism).
func (s *Service) worker() {
	for qj := range s.queue {
		s.run(qj)
	}
}

// run executes one queued generation (on a worker goroutine; the bounded
// context always cancels the work).
func (s *Service) run(qj queuedJob) {
	id := qj.id

	jobCtx, cancel := context.WithTimeout(qj.ctx, GenerationTimeout)
	defer cancel()

	// The state transition queued → running happens HERE (on the worker),
	// never at enqueue time — the observable state always tells the truth
	// about where the job actually is.
	s.mu.Lock()
	if j := s.jobs[id]; j != nil {
		j.State = "running"
		j.UpdatedAt = time.Now().UTC()
	}
	s.mu.Unlock()

	s.event(id, "running", "worker picked the job — the engine is proposing")

	// A job cancelled while it was queued (or raced with its cancel)
	// must fail with the honest operator-facing answer, never an
	// opaque engine transport error.
	if err := jobCtx.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			s.fail(id, ErrCancelled)

			return
		}

		s.fail(id, fmt.Errorf("%w: the generation could not start (%v)", ErrEngineFailed, err))

		return
	}

	backend := s.engine()
	if backend == nil {
		s.fail(id, ErrNoEngine)

		return
	}

	// Readiness preflight (run 46937940834 evidence): a WIRED backend
	// whose engine is not running (no model selected, engine stopped,
	// maintenance window) used to surface as an opaque transport
	// failure mid-generation. Ask the backend for its model state
	// FIRST; when it definitively reports nothing loaded, refuse with
	// the actionable typed error. A ModelInfo error is NOT a refusal —
	// the real generation call stays the authority on engine failures.
	if info, ierr := backend.ModelInfo(jobCtx); ierr == nil && !info.Loaded {
		s.fail(id, ErrEngineNotReady)

		return
	}

	req := &llm.ChatRequest{
		Messages: []llm.Message{{
			Role:    "user",
			Content: buildPrompt(qj.brief),
		}},
		MaxTokens:   8192,
		Temperature: 0.7,
		Stream:      false,
	}

	if qj.brief.UseVision && len(qj.imageData) > 0 {
		// Vision path: the backend converts image attachments into
		// image_url parts for the CURRENT turn (internal/llm wire
		// contract) by READING the referenced file — so the reference
		// bytes are staged in one bounded temp file for the duration of
		// the turn and removed when it ends. Nothing model-authored ever
		// chooses the path.
		stage, err := os.CreateTemp("", "sheytan-asset-reference-*.png")
		if err != nil {
			s.fail(id, fmt.Errorf("%w: reference staging: %v", ErrEngineFailed, err))

			return
		}

		stagedPath := stage.Name()

		if _, err := stage.Write(qj.imageData); err != nil {
			_ = stage.Close()
			_ = os.Remove(stagedPath)
			s.fail(id, fmt.Errorf("%w: reference staging: %v", ErrEngineFailed, err))

			return
		}

		if err := stage.Close(); err != nil {
			_ = os.Remove(stagedPath)
			s.fail(id, fmt.Errorf("%w: reference staging: %v", ErrEngineFailed, err))

			return
		}

		defer func() { _ = os.Remove(stagedPath) }()
		req.Messages[0].Images = []string{stagedPath}
	}

	res, err := backend.Generate(jobCtx, req)
	if err != nil {
		// Distinguish the operator's cancellation and the generation
		// ceiling from genuine engine failures — the job record must
		// say what actually happened.
		if errors.Is(err, context.Canceled) {
			s.fail(id, ErrCancelled)

			return
		}

		if errors.Is(err, context.DeadlineExceeded) {
			s.fail(id, fmt.Errorf("%w: the generation exceeded its %s ceiling", ErrEngineFailed, GenerationTimeout))

			return
		}

		s.fail(id, fmt.Errorf("%w: %v", ErrEngineFailed, err))

		return
	}

	content := ""
	if res != nil {
		for i := len(res.Choices) - 1; i >= 0; i-- {
			if c := res.Choices[i].Message.Content; strings.TrimSpace(c) != "" {
				content = c

				break
			}
		}
	}

	if content == "" {
		s.fail(id, fmt.Errorf("%w: the engine returned an empty completion", ErrBadOutput))

		return
	}

	s.event(id, "review", "completion received — envelope, safety and quality review running")

	parsed, err := ParseModelResult([]byte(content), qj.brief.Kind)
	if err != nil {
		s.fail(id, err)

		return
	}

	if qj.grounding != nil {
		parsed.Palette = qj.grounding.Palette
	}

	s.mu.Lock()
	if j := s.jobs[id]; j != nil {
		j.State = "done"
		j.Result = parsed
		j.UpdatedAt = time.Now().UTC()
	}
	delete(s.cancels, id) // terminal: the cancel handle must not leak
	s.mu.Unlock()

	s.event(id, "done", fmt.Sprintf("asset verified: name=%q files=%d", parsed.Name, len(parsed.Files)))
	logging.Default().Info("assetforge", "asset %s generated: kind=%s name=%q files=%d", id, qj.brief.Kind, parsed.Name, len(parsed.Files))
}

// event appends one bounded trace entry to a job (the debug/log-catch
// surface; the ring keeps the newest maxJobEvents entries).
func (s *Service) event(id, stage, note string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	j := s.jobs[id]
	if j == nil {
		return
	}

	j.Events = append(j.Events, JobEvent{At: time.Now().UTC(), Stage: stage, Note: note})
	if len(j.Events) > maxJobEvents {
		j.Events = j.Events[len(j.Events)-maxJobEvents:]
	}

	j.UpdatedAt = time.Now().UTC()
}

// QueuePosition reports the 1-based queue position of a queued job
// (0 for running/finished/unknown jobs). The position is computed from
// the registration order — the same order the workers drain in.
func (s *Service) QueuePosition(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	pos := 0

	for _, oid := range s.order {
		if j := s.jobs[oid]; j != nil && j.State == "queued" {
			pos++

			if oid == id {
				return pos
			}
		}
	}

	return 0
}

// QueuePosture is the observable queue state (the debugging surface).
type QueuePosture struct {
	Depth    int `json:"depth"`    // pending (queued) jobs
	Running  int `json:"running"`  // in-flight generations
	Workers  int `json:"workers"`  // fixed pool size
	Capacity int `json:"capacity"` // queue depth bound
}

// Posture returns the current queue posture.
func (s *Service) Posture() QueuePosture {
	s.mu.Lock()
	defer s.mu.Unlock()

	p := QueuePosture{Workers: WorkerPoolSize, Capacity: QueueDepth}

	for _, oid := range s.order {
		switch j := s.jobs[oid]; {
		case j != nil && j.State == "queued":
			p.Depth++
		case j != nil && j.State == "running":
			p.Running++
		}
	}

	return p
}

// Cancel aborts one queued-or-running generation (the operator-facing
// cancellation path of the service-owned job contexts, run 46937940834
// fix). The job lands in the failed state carrying the typed
// ErrCancelled answer — the UI and the log say the operator cancelled,
// never an opaque engine error. Finished/failed/unknown jobs are typed
// refusals.
func (s *Service) Cancel(id string) error {
	s.mu.Lock()
	j := s.jobs[id]
	if j == nil {
		s.mu.Unlock()

		return ErrJobNotFound
	}

	if j.State != "queued" && j.State != "running" {
		state := j.State
		s.mu.Unlock()

		return fmt.Errorf("assetforge: the job is already %s — nothing to cancel", state)
	}

	cancel := s.cancels[id]
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	s.event(id, "cancel-requested", "cancel requested by the operator")

	return nil
}

// Job returns a COPY of one tracked job (callers cannot mutate the
// store), with the live queue position attached for queued jobs.
func (s *Service) Job(id string) (Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	j := s.jobs[id]
	if j == nil {
		return Job{}, false
	}

	cp := *j
	if j.Result != nil {
		res := *j.Result
		res.Files = append([]OutFile(nil), j.Result.Files...)

		cp.Result = &res
	}

	if j.State == "queued" {
		cp.QueuePosition = s.queuePositionLocked(id)
	}

	return cp, true
}

// Delete removes one finished-or-failed job from the session store (the
// delete option for created assets, run 46208038529 work order). A
// queued/running job cannot be deleted from under its worker — the call
// refuses with a typed error instead.
func (s *Service) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	j := s.jobs[id]
	if j == nil {
		return ErrJobNotFound
	}

	if j.State == "queued" || j.State == "running" {
		return fmt.Errorf("assetforge: the job is still %s — it can be deleted once it finishes", j.State)
	}

	delete(s.jobs, id)
	for i, o := range s.order {
		if o == id {
			s.order = append(s.order[:i], s.order[i+1:]...)

			break
		}
	}

	logging.Default().Info("assetforge", "asset %s deleted from the session store", id)

	return nil
}

// Clear empties the whole session store (finished and failed jobs only;
// in-flight work is preserved — deleting a running generation from under
// its worker would be a resource leak).
func (s *Service) Clear() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	removed := 0

	kept := make([]string, 0, len(s.order))
	for _, oid := range s.order {
		j := s.jobs[oid]
		if j == nil {
			continue
		}

		if j.State == "queued" || j.State == "running" {
			kept = append(kept, oid)

			continue
		}

		delete(s.jobs, oid)
		removed++
	}

	s.order = kept

	if removed > 0 {
		logging.Default().Info("assetforge", "session store cleared: %d assets removed", removed)
	}

	return removed
}

// History returns the tracked jobs newest-first (bounded store copies).
func (s *Service) History() []Job {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]Job, 0, len(s.order))

	for i := len(s.order) - 1; i >= 0; i-- {
		if j := s.jobs[s.order[i]]; j != nil {
			cp := *j
			out = append(out, cp)
		}
	}

	return out
}

// Export renders one finished job's bundle (zip bytes).
func (s *Service) Export(id string) (string, []byte, error) {
	job, ok := s.Job(id)
	if !ok {
		return "", nil, ErrJobNotFound
	}

	if job.State != "done" || job.Result == nil {
		return "", nil, errors.New("assetforge: the generation has not finished")
	}

	data, err := Bundle(job.Result, job.UpdatedAt)
	if err != nil {
		return "", nil, err
	}

	return SanitizeName(job.Result.Name) + ".zip", data, nil
}

// ExportCustom re-validates EDITED files (the live-editing path) through
// the exact same pipeline the model output goes through — extension
// allowlists, bounds, per-family safety review, the automatic quality
// gate — and bundles the result. The presentation never validates: the
// core owns every refusal, for model output AND for operator edits.
func (s *Service) ExportCustom(id string, name string, kind Kind, files []OutFile) (string, []byte, error) {
	// The edit payload is validated BEFORE any resource lookup: a hostile
	// payload is refused on its own shape, never gated on the job it
	// claims to belong to (fail closed at the boundary).
	if !kind.Valid() {
		return "", nil, fmt.Errorf("%w: %q", ErrInvalidKind, string(kind))
	}

	edited, err := ValidateEditedFiles(files, kind)
	if err != nil {
		return "", nil, err
	}

	job, ok := s.Job(id)
	if !ok {
		return "", nil, ErrJobNotFound
	}

	if job.State != "done" || job.Result == nil {
		return "", nil, errors.New("assetforge: the generation has not finished")
	}

	res := &ModelResult{
		Name:    SanitizeName(name),
		Kind:    kind,
		Notes:   job.Result.Notes,
		Files:   edited,
		Scene:   job.Result.Scene,
		Motion:  job.Result.Motion,
		Palette: job.Result.Palette,
	}

	// A live-edited scene/motion spec re-parses through its own strict
	// validator (the spec file may itself have been edited).
	if kind == KindThreeScene || kind == KindMotionLoop {
		res.Scene, res.Motion = nil, nil

		for _, f := range edited {
			switch {
			case f.Path == "scene.json":
				spec, err := ParseSceneSpec([]byte(f.Content))
				if err != nil {
					return "", nil, err
				}

				res.Scene = spec
			case f.Path == "motion.json":
				spec, err := ParseMotionSpec([]byte(f.Content))
				if err != nil {
					return "", nil, err
				}

				res.Motion = spec
			}
		}
	}

	if err := ReviewQuality(res); err != nil {
		return "", nil, err
	}

	data, err := Bundle(res, time.Now().UTC())
	if err != nil {
		return "", nil, err
	}

	return SanitizeName(res.Name) + ".zip", data, nil
}

// Merge composes ONE bundle from SEVERAL finished assets (the merging/
// mixing option, run 46208038529 work order): every asset's files land
// under the shared root, name collisions resolve deterministically
// (asset-name prefix), and the manifest records the sources. The result
// re-validates through the same bounds pipeline — merged bundles obey
// the exact same rules single assets do.
func (s *Service) Merge(ids []string) (string, []byte, error) {
	if len(ids) < 2 {
		return "", nil, errors.New("assetforge: merging needs at least two finished assets")
	}

	if len(ids) > MaxFilesPerResult {
		return "", nil, fmt.Errorf("assetforge: merging more than %d assets exceeds the bundle bound", MaxFilesPerResult)
	}

	var merged []OutFile
	names := make([]string, 0, len(ids))
	kind := Kind("")
	seen := map[string]bool{}

	for _, id := range ids {
		job, ok := s.Job(id)
		if !ok {
			return "", nil, ErrJobNotFound
		}

		if job.State != "done" || job.Result == nil {
			return "", nil, fmt.Errorf("assetforge: %s has not finished — only finished assets can be merged", id)
		}

		res := job.Result
		names = append(names, res.Name)

		if kind == "" {
			kind = res.Kind
		}

		for _, f := range res.Files {
			path := f.Path
			if seen[path] {
				path = SanitizeName(res.Name) + "/" + path
			}

			for seen[path] {
				path = "merged-" + path
			}

			seen[path] = true
			merged = append(merged, OutFile{Path: path, Language: f.Language, Content: f.Content})
		}
	}

	res := &ModelResult{
		Name:    "merged-" + SanitizeName(strings.Join(names, "-")),
		Kind:    kind,
		Notes:   "Merged by the SHEYTAN GUI Asset Creator from: " + strings.Join(names, ", "),
		Files:   merged,
		Palette: []string{},
	}

	if err := ReviewQuality(res); err != nil {
		return "", nil, err
	}

	data, err := Bundle(res, time.Now().UTC())
	if err != nil {
		return "", nil, err
	}

	return SanitizeName(res.Name) + ".zip", data, nil
}

// ComposeMotion renders one finished motion-loop job's spec into the
// looping GIF bytes (the preview/download source; deterministic, bounded).
func (s *Service) ComposeMotion(id string) ([]byte, error) {
	job, ok := s.Job(id)
	if !ok {
		return nil, ErrJobNotFound
	}

	if job.State != "done" || job.Result == nil || job.Result.Motion == nil {
		return nil, errors.New("assetforge: the job carries no motion spec to compose")
	}

	return ComposeMotionGIF(job.Result.Motion)
}

func (s *Service) fail(id string, err error) {
	s.mu.Lock()
	j := s.jobs[id]
	if j != nil {
		j.State = "failed"
		j.Error = err.Error()
		j.UpdatedAt = time.Now().UTC()
	}
	delete(s.cancels, id) // terminal: the cancel handle must not leak
	s.mu.Unlock()

	s.event(id, "failed", err.Error())
	logging.Default().Warn("assetforge", "asset %s failed: %v", id, err)
}

// queuePositionLocked computes the queue position while holding the lock
// (Job's helper; callers must hold s.mu).
func (s *Service) queuePositionLocked(id string) int {
	pos := 0

	for _, oid := range s.order {
		if j := s.jobs[oid]; j != nil && j.State == "queued" {
			pos++

			if oid == id {
				return pos
			}
		}
	}

	return 0
}

// ErrJobNotFound is the typed unknown-job answer.
var ErrJobNotFound = errors.New("assetforge: unknown job id")
