package assetforge

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/llm"
)

// fakeBackend is a scripted llm.Backend: it answers Generate with a
// canned completion and records the requests it received. notReady
// scripts the readiness preflight (ModelInfo.Loaded=false — the
// engine-down/no-model state of run 46937940834).
type fakeBackend struct {
	llm.Backend // nil panics if an unimplemented method is called — the tests only use Generate/ModelInfo

	answer   string
	err      error
	notReady bool
	requests []*llm.ChatRequest
}

func (f *fakeBackend) Generate(_ context.Context, req *llm.ChatRequest) (*llm.ChatResponse, error) {
	f.requests = append(f.requests, req)

	if f.err != nil {
		return nil, f.err
	}

	var resp llm.ChatResponse
	resp.Choices = append(resp.Choices, struct {
		Message      llm.Message `json:"message"`
		FinishReason string      `json:"finish_reason"`
	}{Message: llm.Message{Role: "assistant", Content: f.answer}, FinishReason: "stop"})

	return &resp, nil
}

func (f *fakeBackend) ModelInfo(_ context.Context) (llm.ModelInfo, error) {
	return llm.ModelInfo{Backend: "fake", Loaded: !f.notReady}, nil
}

// blockingBackend keeps its generation in flight until released or its
// context is cancelled (the cancellation-test double; the queue/sharing
// variant lives in motion_test.go — same type, ctx-aware).

// engineRecorder adapts the provider func to the test double.
func (f *fakeBackend) provider() EngineProvider {
	return func() llm.Backend { return f }
}

func TestGenerateHappyPath(t *testing.T) {
	backend := &fakeBackend{answer: svgEnvelope(validSVG)}
	svc := New(backend.provider())

	id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "a pentagram badge"}, nil)
	if err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	waitState(t, svc, id, "done", 5*time.Second)

	job, _ := svc.Job(id)
	if job.Result == nil || len(job.Result.Files) != 1 {
		t.Fatalf("result missing: %+v", job)
	}

	if len(backend.requests) != 1 || backend.requests[0].Stream {
		t.Fatalf("the service must issue ONE non-streaming request, got %+v", backend.requests)
	}

	if name, data, err := svc.Export(id); err != nil || !strings.HasSuffix(name, ".zip") || len(data) == 0 {
		t.Fatalf("export failed: name=%q bytes=%d err=%v", name, len(data), err)
	}

	if history := svc.History(); len(history) != 1 || history[0].ID != id {
		t.Fatalf("history wrong: %+v", history)
	}
}

func TestGenerateVisionPathAttachesImage(t *testing.T) {
	backend := &fakeBackend{answer: svgEnvelope(validSVG)}
	svc := New(backend.provider())

	id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "from the picture", UseVision: true}, []byte("png-bytes"))
	if err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	waitState(t, svc, id, "done", 5*time.Second)

	if len(backend.requests[0].Messages[0].Images) != 1 {
		t.Fatal("the vision path must attach the reference image to the turn")
	}
}

func TestGeneratePaletteGrounding(t *testing.T) {
	backend := &fakeBackend{answer: svgEnvelope(validSVG)}
	svc := New(backend.provider())

	svc.SetImageReference(&ImageInfo{Width: 10, Height: 10, Palette: []string{"#C82034"}, Dominant: "#C82034"})

	id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "match the picture"}, nil)
	if err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	waitState(t, svc, id, "done", 5*time.Second)

	prompt := backend.requests[0].Messages[0].Content
	if !strings.Contains(prompt, "#C82034") {
		t.Fatal("the grounding palette must ride in the prompt")
	}

	job, _ := svc.Job(id)
	if len(job.Result.Palette) != 1 || job.Result.Palette[0] != "#C82034" {
		t.Fatalf("the result must record the grounding palette, got %+v", job.Result)
	}
}

func TestGenerateEngineFailureSurfacesTyped(t *testing.T) {
	backend := &fakeBackend{err: errors.New("engine dead")}
	svc := New(backend.provider())

	id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "x"}, nil)
	if err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	waitState(t, svc, id, "failed", 5*time.Second)

	job, _ := svc.Job(id)
	if !strings.Contains(job.Error, ErrEngineFailed.Error()) {
		t.Fatalf("failure must wrap the typed engine error, got %q", job.Error)
	}

	if _, _, err := svc.Export(id); err == nil {
		t.Fatal("export of a failed job must be refused")
	}
}

func TestGenerateModelGarbageFailsClosed(t *testing.T) {
	backend := &fakeBackend{answer: "I will happily write you an SVG!"}
	svc := New(backend.provider())

	id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "x"}, nil)
	if err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	waitState(t, svc, id, "failed", 5*time.Second)

	job, _ := svc.Job(id)
	if !strings.Contains(job.Error, ErrBadOutput.Error()) {
		t.Fatalf("prose answers must fail with the typed envelope error, got %q", job.Error)
	}
}

func TestGenerateWithoutEngineIsTyped(t *testing.T) {
	svc := New(func() llm.Backend { return nil })

	_, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "x"}, nil)
	if err != ErrNoEngine {
		t.Fatalf("no engine must be ErrNoEngine, got %v", err)
	}
}

// TestGenerateEngineNotReadyIsActionable pins the run 46937940834
// evidence: a WIRED backend whose engine is not running (no model
// selected) must fail the job with the actionable typed answer — never
// an opaque transport error, never a fake success.
func TestGenerateEngineNotReadyIsActionable(t *testing.T) {
	backend := &fakeBackend{answer: svgEnvelope(validSVG), notReady: true}
	svc := New(backend.provider())

	id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "x"}, nil)
	if err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	waitState(t, svc, id, "failed", 5*time.Second)

	job, _ := svc.Job(id)
	if !strings.Contains(job.Error, ErrEngineNotReady.Error()) {
		t.Fatalf("engine-down must be the actionable typed error, got %q", job.Error)
	}

	if len(backend.requests) != 0 {
		t.Fatalf("the not-ready preflight must run BEFORE any generation request, got %d", len(backend.requests))
	}
}

// TestQueuedJobSurvivesQueueWait is the run 46937940834 regression: the
// generation's lifetime belongs to the SERVICE. Both workers are held
// busy, the job waits in the queue, and it must COMPLETE once a worker
// frees up — the old code threaded the enqueuing HTTP handler's request
// context into the queued job, and Go cancels that context the moment
// the handler returns, so every queued generation died with "context
// canceled". The Generate signature no longer accepts a context at all
// (compile-level guarantee that no caller can reintroduce the defect).
func TestQueuedJobSurvivesQueueWait(t *testing.T) {
	blk := &blockingBackend{release: make(chan struct{})}
	blk.answer = svgEnvelope(validSVG)
	svc := New(func() llm.Backend { return blk })

	if _, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "holder 1"}, nil); err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	if _, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "holder 2"}, nil); err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	// Both workers are now draining the two held jobs; the third
	// generation must wait in the queue.
	third, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "the queued survivor"}, nil)
	if err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)

	for time.Now().Before(deadline) {
		if job, ok := svc.Job(third); ok && job.State == "queued" && job.QueuePosition == 1 {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	if job, ok := svc.Job(third); !ok || job.State != "queued" {
		t.Fatalf("the third job must sit in the queue, got state=%q", job.State)
	}

	// No caller context exists to die — the service owns the job. Release
	// the backend: the holders complete and the queued survivor must then
	// run to completion on a freed worker.
	close(blk.release)

	waitState(t, svc, third, "done", 5*time.Second)
}

// TestCancelRunningJob pins the operator-facing cancellation path: the
// job record must carry the typed ErrCancelled answer (the UI and the
// log say the operator cancelled — never an opaque engine error).
func TestCancelRunningJob(t *testing.T) {
	svc := New(func() llm.Backend { return &blockingBackend{} })

	id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "long work"}, nil)
	if err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	waitState(t, svc, id, "running", 5*time.Second)

	if err := svc.Cancel(id); err != nil {
		t.Fatalf("cancel refused: %v", err)
	}

	waitState(t, svc, id, "failed", 5*time.Second)

	job, _ := svc.Job(id)
	if !strings.Contains(job.Error, ErrCancelled.Error()) {
		t.Fatalf("a cancelled job must carry the typed cancellation, got %q", job.Error)
	}

	if err := svc.Cancel(id); err == nil {
		t.Fatal("cancelling a finished job must be refused")
	}
}

func TestHistoryBound(t *testing.T) {
	backend := &fakeBackend{answer: svgEnvelope(validSVG)}
	svc := New(backend.provider())

	for i := 0; i < maxHistory+6; i++ {
		id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "x"}, nil)
		if err != nil {
			t.Fatalf("generate refused: %v", err)
		}

		waitState(t, svc, id, "done", 5*time.Second)
	}

	if got := len(svc.History()); got != maxHistory {
		t.Fatalf("history carries %d jobs, want the %d bound (no unbounded store)", got, maxHistory)
	}
}

func waitState(t *testing.T, svc *Service, id, want string, within time.Duration) {
	t.Helper()

	deadline := time.Now().Add(within)

	for time.Now().Before(deadline) {
		if job, ok := svc.Job(id); ok && job.State == want {
			return
		}

		time.Sleep(5 * time.Millisecond)
	}

	job, _ := svc.Job(id)
	t.Fatalf("job %s did not reach %q in time (state=%q error=%q)", id, want, job.State, job.Error)
}
