package api

// v1.11.5 (2026-12-09 attachment work order §B) — ATTACHMENT-ONLY SEND E2E.
//
// The work order's concrete composer defect: the frontend returned early
// when the text field was empty even when staged attachments were riding
// along, and the core mirrored the defect at admission ("message required
// (or regenerate=true)"). An attachment-only send was therefore silently
// discarded at BOTH boundaries — the user's files never reached the model.
//
// The fix composes a REAL turn from the staged files: admission accepts
// message OR staged attachments (OR regenerate), the user turn is appended
// even with an empty caption (so the transcript shows the send and the
// image-routing pass has a target), and the retrieval block carries the
// staged content to the engine exactly as a captioned send would.
//
// These pins cover the full vertical slice on the api boundary:
//
//      1. an attachment-only run is ACCEPTED (200) — not the 400 refusal;
//      2. the staged file's extracted content reaches the ENGINE request
//         even though the query is empty (zero-overlap delivery in staged
//         order — the v1.11.2 contract this work order builds on);
//      3. the session transcript carries the user turn with the attachment
//         name, and a first attachment-only send titles the conversation
//         from the staged file — never an empty title;
//      4. the pre-existing strictness survives: an empty prompt with NO
//         attachments and no regenerate is still a 400.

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

// stageTextAttachment uploads a text file through /api/attachments and
// returns its id, name and kind (the shared staging pipeline — validate →
// safe staging → inspect → chunk → cache).
func stageTextAttachment(t *testing.T, server *httptest.Server, name, content string) (id, kind string) {
	t.Helper()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)

	part, err := writer.CreateFormFile("files", name)
	if err != nil {
		t.Fatalf("form file: %v", err)
	}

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

	return uploaded.Attachments[0].ID, uploaded.Attachments[0].Kind
}

// sessionMessages fetches the session and returns its persisted messages
// as decoded maps (role/content/attachments exactly as the wire speaks).
func sessionMessages(t *testing.T, server *httptest.Server, sessionID string) []map[string]any {
	t.Helper()

	resp, err := http.Get(server.URL + "/api/sessions/" + sessionID)
	if err != nil {
		t.Fatalf("GET session: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET session: status = %d", resp.StatusCode)
	}

	var decoded struct {
		Messages []map[string]any `json:"messages"`
		Title    string           `json:"title"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		t.Fatalf("decode session: %v", err)
	}

	return decoded.Messages
}

func TestAttachmentOnlySendReachesModel(t *testing.T) {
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

	attID, kind := stageTextAttachment(t, server,
		"lighthouse-log.txt",
		strings.Repeat("Beam station notebook: the prism rotates at dusk. SECRET-MARKER-PRISM-77341.\n", 12))
	if kind != "text" {
		t.Fatalf("kind = %q, want text", kind)
	}

	// THE attachment-only send: empty message, staged file riding along.
	resp, err := http.Post(server.URL+"/api/run", "application/json",
		strings.NewReader(fmt.Sprintf(`{"sessionId":%q,"message":"","attachmentIds":[%q]}`, sessionID, attID)))
	if err != nil {
		t.Fatalf("POST /api/run: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("attachment-only run: status = %d, want 200 (the composer's files must never be silently discarded)", resp.StatusCode)
	}

	var accepted struct {
		RunID string `json:"runId"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&accepted); err != nil || accepted.RunID == "" {
		t.Fatalf("decode run response: err=%v runId=%q", err, accepted.RunID)
	}

	if !waitForRunSettledFor(t, srv, sessionID, accepted.RunID) {
		t.Fatal("the attachment-only run never settled")
	}

	// The engine request carries the staged content — the model really
	// received the file even with no caption typed.
	reqs := cap.snapshot()
	if len(reqs) == 0 {
		for _, line := range mgr.Recent(40) {
			t.Logf("LOG %s", line)
		}
		t.Fatal("the engine never received a request")
	}
	prompt := flattenRequestMessages(reqs[len(reqs)-1])

	if !strings.Contains(prompt, "[staged attachments relevant to this turn]") {
		t.Fatalf("the staged-attachment block never reached the model request:\n%s", prompt)
	}
	if !strings.Contains(prompt, "SECRET-MARKER-PRISM-77341") {
		t.Fatalf("the attachment's extracted content never reached the model request:\n%s", prompt)
	}

	// The transcript carries the send: a user turn with the attachment
	// name, present even though the caption was empty.
	msgs := sessionMessages(t, server, sessionID)
	foundUser := false
	for _, m := range msgs {
		role, _ := m["role"].(string)
		if role != "user" {
			continue
		}
		foundUser = true
		atts, _ := m["attachments"].([]any)
		if len(atts) == 0 || atts[0] != "lighthouse-log.txt" {
			t.Fatalf("the attachment-only user turn lost the attachment name: %v", m)
		}
		break
	}
	if !foundUser {
		t.Fatalf("no user turn persisted for the attachment-only send: %v", msgs)
	}

	// A first attachment-only send titles the conversation from the file.
	resp2, err2 := http.Get(server.URL + "/api/sessions/" + sessionID)
	if err2 != nil {
		t.Fatalf("GET session for title: %v", err2)
	}
	defer resp2.Body.Close()
	var sess struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&sess); err != nil {
		t.Fatalf("decode session title: %v", err)
	}
	if !strings.Contains(sess.Title, "lighthouse-log.txt") {
		t.Fatalf("title = %q, want it derived from the staged file name", sess.Title)
	}
}

func TestEmptyPromptWithoutAttachmentsStillRefused(t *testing.T) {
	engine := remoteFakeEngine(t, "unused.")
	_, server := newRemoteServerWithHandle(t, engine.URL)

	sessionID := createSessionForRun(t, server)

	resp, err := http.Post(server.URL+"/api/run", "application/json",
		strings.NewReader(fmt.Sprintf(`{"sessionId":%q,"message":""}`, sessionID)))
	if err != nil {
		t.Fatalf("POST /api/run: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty prompt with no attachments: status = %d, want 400", resp.StatusCode)
	}
}
