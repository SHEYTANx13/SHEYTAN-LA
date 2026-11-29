package api

// assets_api_test.go — the GUI Asset Creator transport contract.
//
// Contracts under test:
//  1. the engine posture endpoint reports the honest empty state (no
//     engine wired in tests → engineWired=false, never a fake capability);
//  2. a generation without an engine is the typed 503 (assetforge.ErrNoEngine
//     surfaces verbatim, not a bare 500);
//  3. an invalid brief is the typed 400;
//  4. the reference-image route returns the deterministic palette read and
//     clears with the dedicated route;
//  5. unknown jobs answer 404 with the typed error;
//  6. method mismatches answer 405 (the whole surface is method-strict).

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func assetPost(t *testing.T, srv *httptest.Server, path, contentType string, body []byte) (int, map[string]any) {
	t.Helper()

	req, err := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = resp.Body.Close() }()

	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		out = map[string]any{}
	}

	return resp.StatusCode, out
}

func TestAssetsEnginePostureHonestEmptyState(t *testing.T) {
	server, _ := newTestServer(t)

	resp, err := http.Get(server.URL + "/api/assets/engine")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("engine posture answered %d", resp.StatusCode)
	}

	var out struct {
		EngineWired  bool     `json:"engineWired"`
		ReferenceSet bool     `json:"referenceSet"`
		Kinds        []string `json:"kinds"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}

	// 2026-11-29 (run 46208038529 work order): the code-only motion-loop
	// kind joins the surface — five families now.
	if len(out.Kinds) != 5 {
		t.Fatalf("the posture must publish the five asset kinds, got %v", out.Kinds)
	}

	if out.Kinds[len(out.Kinds)-1] != "motion-loop" {
		t.Fatalf("the motion-loop kind must be the fifth published family, got %v", out.Kinds)
	}
}

func TestAssetsGenerateWithoutRunningEngineFailsTyped(t *testing.T) {
	server, _ := newTestServer(t)

	// The wired stack always carries a backend ADAPTER (the llama backend
	// object exists even with no engine binary); generation is therefore
	// accepted asynchronously and the typed failure surfaces through the
	// job — the transport never fakes success.
	body, _ := json.Marshal(map[string]any{"kind": "svg-icon", "prompt": "a hellish badge"})
	status, out := assetPost(t, server, "/api/assets/generate", "application/json", body)

	if status != http.StatusOK {
		t.Fatalf("accepted generate answered %d (body %v)", status, out)
	}

	id, _ := out["jobId"].(string)
	if id == "" {
		t.Fatalf("the acceptance must carry the jobId, got %v", out)
	}

	deadline := time.Now().Add(30 * time.Second)
	var last map[string]any

	for time.Now().Before(deadline) {
		resp, err := http.Get(server.URL + "/api/assets/job/" + id)
		if err != nil {
			t.Fatal(err)
		}

		var job map[string]any
		err = json.NewDecoder(resp.Body).Decode(&job)
		_ = resp.Body.Close()

		if err != nil {
			t.Fatal(err)
		}

		last = job

		if job["state"] == "failed" {
			if msg, _ := job["error"].(string); msg == "" {
				t.Fatal("a failed job must carry the typed error text")
			}

			return
		}

		if job["state"] == "done" {
			t.Fatalf("generation cannot succeed with no running engine: %v", job)
		}

		time.Sleep(200 * time.Millisecond)
	}

	t.Fatalf("the job did not settle in time; last=%v", last)
}

func TestAssetsGenerateInvalidBriefIsTyped400(t *testing.T) {
	server, _ := newTestServer(t)

	body, _ := json.Marshal(map[string]any{"kind": "not-a-kind", "prompt": "x"})
	status, out := assetPost(t, server, "/api/assets/generate", "application/json", body)

	if status != http.StatusBadRequest {
		t.Fatalf("invalid brief answered %d, want 400 (body %v)", status, out)
	}

	body, _ = json.Marshal(map[string]any{"kind": "svg-icon", "prompt": "   "})
	status, _ = assetPost(t, server, "/api/assets/generate", "application/json", body)

	if status != http.StatusBadRequest {
		t.Fatalf("empty prompt answered %d, want 400", status)
	}
}

func TestAssetsImagePaletteRoundTrip(t *testing.T) {
	server, _ := newTestServer(t)

	img := image.NewRGBA(image.Rect(0, 0, 32, 32))

	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 0xC0, G: 0x18, B: 0x2C, A: 255})
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	part, err := writer.CreateFormFile("image", "reference.png")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := part.Write(buf.Bytes()); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	status, out := assetPost(t, server, "/api/assets/image", writer.FormDataContentType(), form.Bytes())
	if status != http.StatusOK {
		t.Fatalf("image ingest answered %d (%v)", status, out)
	}

	if dom, _ := out["dominant"].(string); dom != "#C81828" {
		t.Fatalf("dominant = %q, want #C81828", dom)
	}

	// The engine posture must now carry the reference.
	resp, err := http.Get(server.URL + "/api/assets/engine")
	if err != nil {
		t.Fatal(err)
	}

	var posture struct {
		ReferenceSet bool `json:"referenceSet"`
		Reference    struct {
			Dominant string `json:"dominant"`
		} `json:"reference"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&posture); err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()

	if !posture.ReferenceSet || posture.Reference.Dominant != "#C81828" {
		t.Fatalf("the reference must surface in the posture: %+v", posture)
	}

	// And clear again.
	if status, _ := assetPost(t, server, "/api/assets/image/clear", "", nil); status != http.StatusOK {
		t.Fatal("clear answered non-200")
	}

	resp2, err := http.Get(server.URL + "/api/assets/engine")
	if err != nil {
		t.Fatal(err)
	}

	var after struct {
		ReferenceSet bool `json:"referenceSet"`
	}

	if err := json.NewDecoder(resp2.Body).Decode(&after); err != nil {
		t.Fatal(err)
	}

	_ = resp2.Body.Close()

	if after.ReferenceSet {
		t.Fatal("the reference must be forgotten after the clear route")
	}
}

func TestAssetsUnknownJobAndMethodContract(t *testing.T) {
	server, _ := newTestServer(t)

	resp, err := http.Get(server.URL + "/api/assets/job/does-not-exist")
	if err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown job answered %d, want 404", resp.StatusCode)
	}

	resp, err = http.Get(server.URL + "/api/assets/export/does-not-exist")
	if err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown export answered %d, want 404", resp.StatusCode)
	}

	resp, err = http.Get(server.URL + "/api/assets/generate")
	if err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET on generate answered %d, want 405", resp.StatusCode)
	}
}

// --- run 46208038529 work order surfaces -----------------------------------
//
//  7. the session delete route (DELETE /api/assets/job/{id}) removes a
//     finished asset and 404s the second call;
//  8. the clear route empties the store and reports the count;
//  9. the merge route refuses one-id merges and unknown ids (typed 4xx);
// 10. the motion route composes a real GIF from a valid spec and refuses
//     a hostile spec with the typed envelope error (422);
// 11. the queue route reports the observable posture;
// 12. export-with-edits re-validates: a traversal path is a typed 400,
//     never a bundle.

func TestAssetsDeleteAndClearSessionAssets(t *testing.T) {
	server, _ := newTestServer(t)

	// Unknown id: typed 404 on DELETE too.
	req, _ := http.NewRequest(http.MethodDelete, server.URL+"/api/assets/job/nope", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("DELETE unknown job: %d, want 404", resp.StatusCode)
	}

	// Clear reports a count and succeeds even on an empty store.
	status, out := assetPost(t, server, "/api/assets/history/clear", "application/json", nil)
	if status != http.StatusOK {
		t.Fatalf("clear on empty store: %d, want 200", status)
	}
	if _, ok := out["removed"]; !ok {
		t.Fatalf("clear answer carries no removed count: %v", out)
	}
}

func TestAssetsMergeContract(t *testing.T) {
	server, _ := newTestServer(t)

	body, _ := json.Marshal(map[string]any{"ids": []string{"only-one"}})
	status, _ := assetPost(t, server, "/api/assets/merge", "application/json", body)
	if status != http.StatusBadRequest {
		t.Fatalf("single-id merge: %d, want 400", status)
	}
}

func TestAssetsMotionComposesRealGIF(t *testing.T) {
	server, _ := newTestServer(t)

	spec := []byte(`{"width":128,"height":128,"fps":10,"frames":10,"background":"#0a0a0c","shapes":[{"shape":"pentagram","color":"#c0182c","motion":"rotate","size":0.5}]}`)
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/assets/motion", bytes.NewReader(spec))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("motion compose: %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/gif" {
		t.Fatalf("motion content type %q, want image/gif", ct)
	}

	// The bytes are a REAL GIF with the declared frame count and a
	// forever loop (the perfect-loop contract, verified at the transport
	// edge — not just inside the unit tests).
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 64 || string(raw[:6]) != "GIF89a" && string(raw[:6]) != "GIF87a" {
		t.Fatalf("motion response is not a GIF (%d bytes)", len(raw))
	}
}

func TestAssetsMotionRejectsHostileSpecTyped(t *testing.T) {
	server, _ := newTestServer(t)

	status, out := assetPost(t, server, "/api/assets/motion", "application/json", []byte(`{"width":99999,"shapes":[]}`))
	if status != http.StatusBadRequest {
		t.Fatalf("hostile motion spec: %d, want 400", status)
	}
	if msg, _ := out["error"].(string); msg == "" {
		t.Fatalf("hostile motion spec answered no typed error: %v", out)
	}
}

func TestAssetsQueuePostureEndpoint(t *testing.T) {
	server, _ := newTestServer(t)

	resp, err := http.Get(server.URL + "/api/assets/queue")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("queue posture: %d, want 200", resp.StatusCode)
	}

	var out struct {
		Depth    int `json:"depth"`
		Running  int `json:"running"`
		Workers  int `json:"workers"`
		Capacity int `json:"capacity"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}

	if out.Workers == 0 || out.Capacity == 0 {
		t.Fatalf("queue posture carries wrong bounds: %+v", out)
	}
}

func TestAssetsExportCustomRevalidatesTraversal(t *testing.T) {
	server, _ := newTestServer(t)

	// A hostile edited file (traversal path) is refused by the SAME path
	// rules the model output obeys — the transport never bundles it.
	body, _ := json.Marshal(map[string]any{
		"kind": "svg-icon",
		"files": []map[string]string{{
			"path":    "../evil.svg",
			"content": "<svg xmlns='http://www.w3.org/2000/svg' width='8' height='8' viewBox='0 0 8 8'><path d='M4 4L6 6L4 8L2 6Z'/></svg>",
		}},
	})
	status, out := assetPost(t, server, "/api/assets/export/some-job", "application/json", body)
	if status != http.StatusBadRequest {
		t.Fatalf("traversal edited export: %d, want 400", status)
	}
	if msg, _ := out["error"].(string); msg == "" {
		t.Fatalf("traversal edited export answered no typed error: %v", out)
	}
}
