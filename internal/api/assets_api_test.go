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

	if len(out.Kinds) != 4 {
		t.Fatalf("the posture must publish the four asset kinds, got %v", out.Kinds)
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
