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
// canned completion and records the requests it received.
type fakeBackend struct {
	llm.Backend // nil panics if an unimplemented method is called — the tests only use Generate

	answer   string
	err      error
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

// engineRecorder adapts the provider func to the test double.
func (f *fakeBackend) provider() EngineProvider {
	return func() llm.Backend { return f }
}

func TestGenerateHappyPath(t *testing.T) {
	backend := &fakeBackend{answer: svgEnvelope(validSVG)}
	svc := New(backend.provider())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	id, err := svc.Generate(ctx, Brief{Kind: KindSVGIcon, Prompt: "a pentagram badge"}, nil)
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

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	id, err := svc.Generate(ctx, Brief{Kind: KindSVGIcon, Prompt: "from the picture", UseVision: true}, []byte("png-bytes"))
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

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	id, err := svc.Generate(ctx, Brief{Kind: KindSVGIcon, Prompt: "match the picture"}, nil)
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

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	id, err := svc.Generate(ctx, Brief{Kind: KindSVGIcon, Prompt: "x"}, nil)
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

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	id, err := svc.Generate(ctx, Brief{Kind: KindSVGIcon, Prompt: "x"}, nil)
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

	_, err := svc.Generate(context.Background(), Brief{Kind: KindSVGIcon, Prompt: "x"}, nil)
	if err != ErrNoEngine {
		t.Fatalf("no engine must be ErrNoEngine, got %v", err)
	}
}

func TestHistoryBound(t *testing.T) {
	backend := &fakeBackend{answer: svgEnvelope(validSVG)}
	svc := New(backend.provider())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	for i := 0; i < maxHistory+6; i++ {
		id, err := svc.Generate(ctx, Brief{Kind: KindSVGIcon, Prompt: "x"}, nil)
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
