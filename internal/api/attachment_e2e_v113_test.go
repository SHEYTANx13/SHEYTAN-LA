package api

// v1.11.3 (2026-12-05 work order §5 Priority C) — FILE-ATTACHMENT E2E.
//
// The work order asserts attachments "fail to load or become available
// to the model". The staging pipeline itself is mature (v1.1.3: select →
// validate → stage → extract → chunk → cache → associate → retrieve →
// bounded model input) and the HISTORY-REFERENCE attachment path is
// already pinned end to end (run_crossmode_test.go). What was never
// pinned at the api level: a FILE attachment uploaded through
// /api/attachments, sent with a chat run, REALLY reaching the model
// request — and staying available to the session's LATER turns through
// the persisted association. This test pins both halves: turn one proves
// the extracted content travels to the engine; turn two (no attachmentIds)
// proves the association persists instead of silently vanishing.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// postRunRaw posts a raw JSON /api/run body and returns the runId.
func postRunRaw(t *testing.T, server *httptest.Server, body string) string {
	t.Helper()

	resp, err := http.Post(server.URL+"/api/run", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST /api/run: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/run: status = %d", resp.StatusCode)
	}

	var decoded struct {
		RunID string `json:"runId"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		t.Fatalf("decode run response: %v", err)
	}
	if decoded.RunID == "" {
		t.Fatal("POST /api/run returned no runId")
	}

	return decoded.RunID
}

func TestFileAttachmentContentReachesModelAndPersists(t *testing.T) {
	logDir := t.TempDir()
	mgr, lerr := logging.New(logDir)
	if lerr != nil {
		t.Fatalf("logging.New: %v", lerr)
	}
	prev := logging.Default()
	logging.SetDefault(mgr)
	t.Cleanup(func() {
		logging.SetDefault(prev)
		_ = mgr.Close()
	})

	engine, cap := newCapturingEngine(t)
	srv, server := newRemoteServerWithHandle(t, engine.URL)

	created := createSessionWithMode(t, server, "chat")
	sessionID, _ := created["id"].(string)
	if sessionID == "" {
		t.Fatal("session id empty")
	}

	// Upload a text file whose content is ONLY available through the
	// attachment — the marker never appears in any chat message.
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)

	part, err := writer.CreateFormFile("files", "dome-notes.txt")
	if err != nil {
		t.Fatalf("form file: %v", err)
	}

	content := strings.Repeat(
		"Observatory maintenance codebook: rotate the zircon weathervane clockwise twice. SECRET-MARKER-ZIRCON-90210.\n",
		12)

	if _, err := part.Write([]byte(content)); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	upload, err := http.Post(server.URL+"/api/attachments", writer.FormDataContentType(), &buf)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	defer upload.Body.Close()

	var uploaded struct {
		OK          bool `json:"ok"`
		Attachments []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"attachments"`
		Failed []map[string]string `json:"failed"`
	}
	if err := json.NewDecoder(upload.Body).Decode(&uploaded); err != nil {
		t.Fatalf("decode upload: %v", err)
	}
	if !uploaded.OK || len(uploaded.Attachments) != 1 {
		t.Fatalf("upload mismatch: ok=%v n=%d failed=%v",
			uploaded.OK, len(uploaded.Attachments), uploaded.Failed)
	}
	att := uploaded.Attachments[0]
	if att.Kind != "text" {
		t.Fatalf("kind = %q, want text", att.Kind)
	}

	// Turn one: the chat asks about the file's content with the
	// attachment explicitly attached.
	run1ID := postRunRaw(t, server, fmt.Sprintf(
		`{"sessionId":%q,"message":"What is the maintenance code for the zircon weathervane?","attachmentIds":[%q]}`,
		sessionID, att.ID))

	if !waitForRunSettledFor(t, srv, sessionID, run1ID) {
		t.Fatal("the first run never settled")
	}

	reqs := cap.snapshot()
	if len(reqs) == 0 {
		t.Fatal("the engine never received a request")
	}
	prompt := flattenRequestMessages(reqs[0])

	if !strings.Contains(prompt, "[staged attachments relevant to this turn]") {
		t.Fatalf("the staged-attachment block never reached the model request:\n%s", prompt)
	}
	if !strings.Contains(prompt, "SECRET-MARKER-ZIRCON-90210") {
		t.Fatalf("the attachment's extracted content never reached the model request:\n%s", prompt)
	}

	// Turn two, WITHOUT attachmentIds: the persisted association must
	// keep the attachment available to the session's later turns — the
	// "still there when the conversation reopens" half of the contract.
	run2ID := postRunRaw(t, server, fmt.Sprintf(
		`{"sessionId":%q,"message":"Repeat the weathervane code exactly."}`,
		sessionID))

	if !waitForRunSettledFor(t, srv, sessionID, run2ID) {
		t.Fatal("the second run never settled")
	}

	reqs = cap.snapshot()
	if len(reqs) < 2 {
		for _, line := range mgr.Recent(40) {
			t.Logf("LOG %s", line)
		}
		t.Fatalf("the second turn never reached the engine (requests=%d)", len(reqs))
	}
	prompt2 := flattenRequestMessages(reqs[len(reqs)-1])

	if !strings.Contains(prompt2, "SECRET-MARKER-ZIRCON-90210") {
		t.Fatalf("the association did not persist: the attachment content is absent from the second turn:\n%s", prompt2)
	}
}
