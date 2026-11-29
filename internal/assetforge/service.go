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

// maxHistory bounds the in-memory result store (bounded resources).
const maxHistory = 24

// Job is one tracked generation.
type Job struct {
	ID        string       `json:"id"`
	State     string       `json:"state"` // running | done | failed
	Kind      Kind         `json:"kind"`
	Brief     string       `json:"brief"`
	Error     string       `json:"error,omitempty"`
	Result    *ModelResult `json:"result,omitempty"`
	CreatedAt time.Time    `json:"createdAt"`
	UpdatedAt time.Time    `json:"updatedAt"`
}

// Service is the process-wide GUI Asset Creator authority. Ownership:
// one store, one bounded in-flight gate, no goroutine leaks (every job
// runs under its own bounded context; finished jobs never hold state
// beyond the store bound).
type Service struct {
	mu      sync.Mutex
	jobs    map[string]*Job
	order   []string
	seq     uint64
	engine  EngineProvider
	sem     chan struct{}
	imageMu sync.Mutex
	image   *ImageInfo
}

// New constructs the service over the stack's engine provider.
func New(engine EngineProvider) *Service {
	return &Service{
		jobs:   make(map[string]*Job, maxHistory),
		engine: engine,
		sem:    make(chan struct{}, 2), // bounded parallel generations
	}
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

// Generate starts ONE bounded generation and returns its job id. The work
// runs on its own goroutine under a timeout context; the job moves through
// running → done | failed and is observable via Job.
func (s *Service) Generate(ctx context.Context, brief Brief, imageData []byte) (string, error) {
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

	s.mu.Lock()
	s.seq++
	id := fmt.Sprintf("asset-%d-%d", s.seq, time.Now().UnixNano())
	job := &Job{ID: id, State: "running", Kind: brief.Kind, Brief: brief.Prompt, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	s.jobs[id] = job
	s.order = append(s.order, id)
	for len(s.order) > maxHistory {
		delete(s.jobs, s.order[0])
		s.order = s.order[1:]
	}
	s.mu.Unlock()

	go s.run(ctx, id, brief, grounding, imageData)

	return id, nil
}

// run executes one generation (owned goroutine; the bounded semaphore
// caps parallel engine load; the context always cancels the work).
func (s *Service) run(ctx context.Context, id string, brief Brief, grounding *ImageInfo, imageData []byte) {
	// The bounded gate honors the job context too: a canceled request can
	// never sit queued behind the semaphore past its own deadline.
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		s.fail(id, fmt.Errorf("%w: %v", ErrEngineFailed, ctx.Err()))

		return
	}

	jobCtx, cancel := context.WithTimeout(ctx, GenerationTimeout)
	defer cancel()

	s.touch(id, func(j *Job) {})

	backend := s.engine()
	if backend == nil {
		s.fail(id, ErrNoEngine)

		return
	}

	req := &llm.ChatRequest{
		Messages: []llm.Message{{
			Role:    "user",
			Content: buildPrompt(brief),
		}},
		MaxTokens:   8192,
		Temperature: 0.7,
		Stream:      false,
	}

	if brief.UseVision && len(imageData) > 0 {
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

		if _, err := stage.Write(imageData); err != nil {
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

	parsed, err := ParseModelResult([]byte(content), brief.Kind)
	if err != nil {
		s.fail(id, err)

		return
	}

	if grounding != nil {
		parsed.Palette = grounding.Palette
	}

	s.mu.Lock()
	if j := s.jobs[id]; j != nil {
		j.State = "done"
		j.Result = parsed
		j.UpdatedAt = time.Now().UTC()
	}
	s.mu.Unlock()

	logging.Default().Info("assetforge", "asset %s generated: kind=%s name=%q files=%d", id, brief.Kind, parsed.Name, len(parsed.Files))
}

// Job returns a COPY of one tracked job (callers cannot mutate the store).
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

	return cp, true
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

func (s *Service) fail(id string, err error) {
	s.touch(id, func(j *Job) {
		j.State = "failed"
		j.Error = err.Error()
	})

	logging.Default().Warn("assetforge", "asset %s failed: %v", id, err)
}

func (s *Service) touch(id string, fn func(*Job)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if j := s.jobs[id]; j != nil {
		fn(j)
		j.UpdatedAt = time.Now().UTC()
	}
}

// ErrJobNotFound is the typed unknown-job answer.
var ErrJobNotFound = errors.New("assetforge: unknown job id")
