package api

// fakellama_models_payload_test.go — run 47657075088 (windows-x64 headless
// suite, 2026-12-06) regression pin for the fake engine's /v1/models wire
// contract.
//
// The failing test (TestModelSelectionDoesNotStartEngineWhileGateHeld)
// died with "engine did not reach verified ready (state ready)" ONLY on
// the Windows lane: the fake engine interpolated the raw --model argument
// into the JSON literal, and a Windows model path carries backslashes —
// invalid raw JSON escapes — so LlamaServer.verifyStartupState's
// json.Unmarshal honestly failed, verifiedModel stayed empty, and the
// selection returned 500 while the engine state was "ready". The payload
// helper now serializes through encoding/json exactly like the real
// llama-server, and this pin makes the Windows-shape path a
// first-class, every-platform regression: the payload for a backslash
// path MUST be valid JSON whose parsed id equals the path byte-for-byte
// (the same round-trip verifyStartupState performs on every boot).

import (
	"encoding/json"
	"reflect"
	"testing"
)

// TestFakeEngineModelsJSONSurvivesWindowsPaths pins the Windows-lane
// root cause of run 47657075088: the fake engine's /v1/models payload
// must be VALID JSON for a Windows-style model path (backslash escape
// sequences), and the parsed id must equal the served path exactly —
// the contract verifyStartupState and verifySelection rely on.
func TestFakeEngineModelsJSONSurvivesWindowsPaths(t *testing.T) {
	windowsPath := `C:\Users\runneradmin\AppData\Local\Temp\` +
		`TestModelSelectionDoesNotStartEngineWhileGateHeld\gemma-4-E2B-it-Q4_K_M.gguf`

	raw := v181ModelsListJSON(windowsPath)

	var parsed struct {
		Object string `json:"object"`
		Data   []struct {
			ID string `json:"id"`
		} `json:"data"`
	}

	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("the /v1/models payload is not valid JSON for a Windows model path: %v\npayload: %s", err, raw)
	}

	if len(parsed.Data) != 1 {
		t.Fatalf("the /v1/models payload lists %d models, want exactly 1 (payload: %s)", len(parsed.Data), raw)
	}

	if parsed.Data[0].ID != windowsPath {
		t.Fatalf("the served id does not round-trip the Windows path:\n got %q\nwant %q", parsed.Data[0].ID, windowsPath)
	}

	if parsed.Object != "list" {
		t.Fatalf("the /v1/models payload object = %q, want \"list\"", parsed.Object)
	}
}

// TestFakeEngineModelsJSONKeepsLegacyShape pins the contract the OTHER
// fixtures rely on: a plain POSIX-style id serializes to the same
// semantic payload the historical string-concatenation handler emitted
// (same parsed value; only the wire encoding differs), so no existing
// consumer changes meaning.
func TestFakeEngineModelsJSONKeepsLegacyShape(t *testing.T) {
	raw := v181ModelsListJSON("gemma-4-E2B-it-Q4_K_M.gguf")

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}

	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("payload for a plain id is not valid JSON: %v", err)
	}

	want := []string{"gemma-4-E2B-it-Q4_K_M.gguf"}
	got := make([]string, 0, len(parsed.Data))
	for _, d := range parsed.Data {
		got = append(got, d.ID)
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("served ids = %v, want %v", got, want)
	}
}
