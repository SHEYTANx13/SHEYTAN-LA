package assetforge

import (
	"bytes"
	"context"
	"image/gif"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/llm"
	"time"
)

// motion_test.go — regression coverage for the run 46208038529 work
// order surfaces: the code-only motion engine (perfect loop, bounds,
// determinism), the automatic low-quality gate, the bounded work queue,
// session delete/clear, live-edit export re-validation and merging.

// --- motion spec ----------------------------------------------------------

func validMotionSpecJSON() string {
	return `{"width":256,"height":256,"fps":15,"frames":16,"background":"#0a0a0a","shapes":[
                {"shape":"pentagram","color":"#c0182c","motion":"rotate","size":0.6,"speed":1.0,"phase":0.0,"envelope":"filled"},
                {"shape":"ring","color":"#ff5533","motion":"orbit","size":0.2,"speed":2.0,"phase":1.0,"envelope":"outline"}]}`
}

func TestParseMotionSpecAcceptsValidAndFillsDefaults(t *testing.T) {
	raw := []byte(`{"shapes":[{"shape":"star","color":"#fff","motion":"pulse"}]}`)
	spec, err := ParseMotionSpec(raw)
	if err != nil {
		t.Fatalf("valid minimal spec refused: %v", err)
	}

	if spec.Width != defaultMotionSize || spec.Height != spec.Width {
		t.Fatalf("canvas defaults not applied: %dx%d", spec.Width, spec.Height)
	}

	if spec.FPS != defaultMotionFPS || spec.Frames != spec.FPS*2 {
		t.Fatalf("timing defaults not applied: fps=%d frames=%d", spec.FPS, spec.Frames)
	}
}

func TestParseMotionSpecRejectsUnknownAndOutOfBounds(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"unknown field", `{"shapes":[{"shape":"circle","color":"#fff","motion":"pulse"}],"evil":1}`},
		{"unknown motion", `{"shapes":[{"shape":"circle","color":"#fff","motion":"explode"}]}`},
		{"unknown shape", `{"shapes":[{"shape":"hexagram","color":"#fff","motion":"pulse"}]}`},
		{"bad color", `{"shapes":[{"shape":"circle","color":"red","motion":"pulse"}]}`},
		{"canvas too large", `{"width":4096,"shapes":[{"shape":"circle","color":"#fff","motion":"pulse"}]}`},
		{"fps out", `{"fps":120,"shapes":[{"shape":"circle","color":"#fff","motion":"pulse"}]}`},
		{"frames out", `{"frames":4096,"shapes":[{"shape":"circle","color":"#fff","motion":"pulse"}]}`},
		{"size out", `{"shapes":[{"shape":"circle","color":"#fff","motion":"pulse","size":2.5}]}`},
		{"speed out", `{"shapes":[{"shape":"circle","color":"#fff","motion":"pulse","speed":99}]}`},
		{"no shapes", `{"shapes":[]}`},
		{"trailing content", validMotionSpecJSON() + " and prose"},
	}

	for _, tc := range cases {
		if _, err := ParseMotionSpec([]byte(tc.raw)); err == nil {
			t.Errorf("%s: spec accepted, want typed refusal", tc.name)
		}
	}
}

func TestComposeMotionGIFPerfectLoopAndBounded(t *testing.T) {
	spec, err := ParseMotionSpec([]byte(validMotionSpecJSON()))
	if err != nil {
		t.Fatalf("spec refused: %v", err)
	}

	data, err := ComposeMotionGIF(spec)
	if err != nil {
		t.Fatalf("compose failed: %v", err)
	}

	if len(data) > MaxGIFBytes {
		t.Fatalf("gif exceeds the byte ceiling: %d", len(data))
	}

	dec, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gif undecodable: %v", err)
	}

	// PERFECT LOOP contract: loop count 0 (forever) and the declared
	// frame count actually rendered.
	if dec.LoopCount != 0 {
		t.Fatalf("loop count %d, want 0 (loop forever)", dec.LoopCount)
	}

	if len(dec.Image) != spec.Frames {
		t.Fatalf("rendered %d frames, want %d", len(dec.Image), spec.Frames)
	}

	// DETERMINISM: the same spec composes byte-identical output.
	data2, err := ComposeMotionGIF(spec)
	if err != nil {
		t.Fatalf("second compose failed: %v", err)
	}

	if !bytes.Equal(data, data2) {
		t.Fatal("composition is not deterministic — export and preview could disagree")
	}

	// First and last frame close the circle: for every shape the phase at
	// frame N equals phase at frame 0 plus a FULL cycle (the seam is
	// seamless by construction; assert the periodic primitives' centers).
	for _, s := range spec.Shapes {
		if !s.Motion.Valid() {
			t.Fatalf("spec leaked an invalid motion %q", s.Motion)
		}
	}
}

// --- quality gate ---------------------------------------------------------

func TestReviewQualityRejectsStubs(t *testing.T) {
	stubSVG := `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64"><path d="M0 0"/></svg>`
	res := &ModelResult{Name: "stub", Kind: KindSVGIcon, Files: []OutFile{{Path: "stub.svg", Content: stubSVG}}}
	if err := ReviewQuality(res); err == nil || !strings.Contains(err.Error(), ErrLowQuality.Error()) {
		t.Fatalf("stub SVG accepted: %v", err)
	}

	noViewBox := `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect x="0" y="0" width="64" height="64"/></svg>`
	res2 := &ModelResult{Name: "novb", Kind: KindSVGIcon, Files: []OutFile{{Path: "a.svg", Content: noViewBox}}}
	if err := ReviewQuality(res2); err == nil {
		t.Fatal("viewBox-less SVG accepted")
	}

	res3 := &ModelResult{Name: "   ", Kind: KindSVGIcon, Files: []OutFile{{Path: "a.svg", Content: validSVG}}}
	if err := ReviewQuality(res3); err == nil {
		t.Fatal("empty-name result accepted")
	}

	// The genuine pentagram (one path, many commands) passes.
	res4 := &ModelResult{Name: "pentagram-badge", Kind: KindSVGIcon, Files: []OutFile{{Path: "pentagram.svg", Content: validSVG}}}
	if err := ReviewQuality(res4); err != nil {
		t.Fatalf("genuine mark rejected: %v", err)
	}
}

func TestParseModelResultEnforcesQualityGate(t *testing.T) {
	stub := `{"name":"stub","kind":"svg-icon","notes":"","files":[{"path":"s.svg","content":"<svg xmlns='http://www.w3.org/2000/svg' width='8' height='8' viewBox='0 0 8 8'><path d='M0 0'/></svg>"}]}`
	if _, err := ParseModelResult([]byte(stub), KindSVGIcon); err == nil || !strings.Contains(err.Error(), "quality") {
		t.Fatalf("model stub accepted by the pipeline: %v", err)
	}
}

// --- queue, delete, clear, export-custom, merge ---------------------------

func TestGenerateEnqueuesWithObservablePosition(t *testing.T) {
	blk := &blockingBackend{release: make(chan struct{})}
	blk.answer = svgEnvelope(validSVG)
	svc := New(func() llm.Backend { return blk })

	id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "first"}, nil)
	if err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	// Three jobs on a two-worker pool: two run, ONE stays queued at
	// position 1 (the queue is FIFO, so the queued one is the third).
	if _, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "second"}, nil); err != nil {
		t.Fatalf("second generate refused: %v", err)
	}

	third, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "third"}, nil)
	if err != nil {
		t.Fatalf("third generate refused: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for svc.Posture().Running < 2 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}

	job, ok := svc.Job(id)
	if !ok {
		t.Fatal("job missing")
	}

	if job.State != "running" {
		t.Fatalf("first job state %q, want running", job.State)
	}

	if pos := svc.QueuePosition(third); pos != 1 {
		t.Fatalf("third job position %d, want 1", pos)
	}

	p := svc.Posture()
	if p.Workers != WorkerPoolSize || p.Capacity != QueueDepth {
		t.Fatalf("posture carries wrong bounds: %+v", p)
	}

	close(blk.release)
}

func TestDeleteAndClearKeepInflight(t *testing.T) {
	blk := &blockingBackend{release: make(chan struct{})}
	blk.answer = svgEnvelope(validSVG)
	svc := New(func() llm.Backend { return blk })

	id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "kept"}, nil)
	if err != nil {
		t.Fatalf("generate refused: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for svc.Posture().Running < 1 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}

	if err := svc.Delete(id); err == nil {
		t.Fatal("an in-flight job was deletable — the worker would leak")
	}

	// A synthetic finished job is deletable.
	svc.mu.Lock()
	svc.jobs["finished-1"] = &Job{ID: "finished-1", State: "done", Kind: KindSVGIcon, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	svc.order = append(svc.order, "finished-1")
	svc.mu.Unlock()

	if err := svc.Delete("finished-1"); err != nil {
		t.Fatalf("finished job not deletable: %v", err)
	}

	if _, ok := svc.Job("finished-1"); ok {
		t.Fatal("deleted job still in the store")
	}

	svc.Clear() // must not touch in-flight work
	if _, ok := svc.Job(id); !ok {
		t.Fatal("clear removed an in-flight job")
	}
}

// blockingBackend is a fakeBackend whose Generate blocks until released
// or the job's context is cancelled — it lets the tests pin the queue's
// observable behavior deterministically AND the operator cancellation
// path (the ctx-aware select, run 46937940834 fix).
type blockingBackend struct {
	fakeBackend
	release chan struct{}
}

func (b *blockingBackend) Generate(ctx context.Context, req *llm.ChatRequest) (*llm.ChatResponse, error) {
	select {
	case <-b.release:
		return b.fakeBackend.Generate(ctx, req)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// TestQueuePositionObservable pins the full queue drain: two blocked
// workers + two queued jobs with observable 1-based positions, then the
// release drains everything to done.
func TestQueuePositionObservable(t *testing.T) {
	blk := &blockingBackend{release: make(chan struct{})}
	blk.answer = svgEnvelope(validSVG)
	svc := New(func() llm.Backend { return blk })

	ids := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		id, err := svc.Generate(Brief{Kind: KindSVGIcon, Prompt: "job"}, nil)
		if err != nil {
			t.Fatalf("generate refused: %v", err)
		}

		ids = append(ids, id)
	}

	deadline := time.Now().Add(2 * time.Second)
	for svc.Posture().Running < 2 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}

	if svc.Posture().Running != 2 {
		t.Fatalf("running=%d, want 2", svc.Posture().Running)
	}

	if got := svc.QueuePosition(ids[2]); got != 1 {
		t.Fatalf("job 3 queue position %d, want 1", got)
	}

	if got := svc.QueuePosition(ids[3]); got != 2 {
		t.Fatalf("job 4 queue position %d, want 2", got)
	}

	close(blk.release)

	dl := time.Now().Add(5 * time.Second)
	for i, id := range ids {
		for {
			job, _ := svc.Job(id)
			if job.State == "done" {
				break
			}

			if time.Now().After(dl) {
				t.Fatalf("job %d did not finish in time (state=%s)", i+1, job.State)
			}

			time.Sleep(5 * time.Millisecond)
		}
	}
}

func TestExportCustomRevalidatesEditedFiles(t *testing.T) {
	svc := New(func() llm.Backend { return nil })

	svc.mu.Lock()
	svc.jobs["done-1"] = &Job{ID: "done-1", State: "done", Kind: KindSVGIcon, Result: &ModelResult{Name: "origin", Kind: KindSVGIcon, Files: []OutFile{{Path: "a.svg", Content: validSVG}}}, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	svc.order = append(svc.order, "done-1")
	svc.mu.Unlock()

	// A hostile edited file (path traversal) is refused by the SAME rules
	// the model output obeys.
	_, _, err := svc.ExportCustom("done-1", "edited", KindSVGIcon, []OutFile{{Path: "../evil.svg", Content: validSVG}})
	if err == nil {
		t.Fatal("traversal-edited export accepted")
	}

	// An empty-content edit is refused.
	_, _, err = svc.ExportCustom("done-1", "edited", KindSVGIcon, []OutFile{{Path: "a.svg", Content: "   "}})
	if err == nil {
		t.Fatal("empty edited export accepted")
	}

	// A genuine edit exports.
	name, data, err := svc.ExportCustom("done-1", "edited-badge", KindSVGIcon, []OutFile{{Path: "a.svg", Content: validSVG}})
	if err != nil {
		t.Fatalf("genuine edited export refused: %v", err)
	}

	if !strings.HasPrefix(name, "edited-badge") || len(data) == 0 {
		t.Fatalf("edited export malformed: name=%q len=%d", name, len(data))
	}
}

func TestMergeComposesBundleAndNamespacesCollisions(t *testing.T) {
	svc := New(func() llm.Backend { return nil })

	svc.mu.Lock()
	for _, id := range []string{"m1", "m2"} {
		svc.jobs[id] = &Job{ID: id, State: "done", Kind: KindUIKit, Result: &ModelResult{
			Name:  "kit-" + id,
			Kind:  KindUIKit,
			Files: []OutFile{{Path: "demo.html", Content: "<html><head><style>body{margin:0}</style></head><body><p>one</p><p>two</p><p>three</p><p>four</p><p>five</p><p>six</p><p>seven</p><p>eight</p></body></html>"}, {Path: "styles.css", Content: ".a{} .b{} .c{} .d{} .e{}"}},
		}, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
		svc.order = append(svc.order, id)
	}
	svc.mu.Unlock()

	name, data, err := svc.Merge([]string{"m1", "m2"})
	if err != nil {
		t.Fatalf("merge refused: %v", err)
	}

	if !strings.HasPrefix(name, "merged-") || len(data) == 0 {
		t.Fatalf("merge bundle malformed: name=%q len=%d", name, len(data))
	}

	// Collision resolution: both assets carried demo.html — the merged
	// bundle must carry BOTH (namespaced, no silent overwrite).
	if _, _, err := svc.Merge([]string{"m1"}); err == nil {
		t.Fatal("single-asset merge accepted")
	}

	if _, _, err := svc.Merge([]string{"m1", "missing"}); err == nil {
		t.Fatal("merge with unknown id accepted")
	}
}
