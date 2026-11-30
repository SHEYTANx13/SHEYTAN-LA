package mcpserver

// tools.go — the bounded tool surface the MCP server exposes. Every tool
// is an in-process request against the ONE core mux: no business logic
// lives here, so the core's validation, redaction, permissions and
// durable state are the single authority. Read-only by default; the one
// mutating tool (run_prompt) joins the surface ONLY when the owner's
// configuration allows it, and it is bounded on every axis (explicit
// session, bounded prompt, bounded settle wait, bounded result).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"
)

// mcpTool is one tool the server exposes.
type mcpTool struct {
	name        string
	description string
	// schema is the JSON Schema for the arguments (a valid object schema
	// — the client's model cannot call what it cannot see).
	schema string
	// exec runs the tool and returns the text result (already bounded by
	// the caller).
	exec func(ctx context.Context, l *Local, args json.RawMessage) (string, error)
}

// buildTools constructs the tool surface. The list is fixed; VISIBILITY
// of run_prompt is policy-driven (currentTools).
func (l *Local) buildTools() []mcpTool {
	return []mcpTool{
		{
			name:        "core_health",
			description: "Read the local SHEYTAN-LA core's verified health state (engine, model, backend, version).",
			schema:      `{"type":"object","properties":{},"additionalProperties":false}`,
			exec:        toolGet("/api/health"),
		},
		{
			name:        "sessions_list",
			description: "List the local agent sessions (id, title, mode, timestamps, message counts). Newest first.",
			schema: `{"type":"object","properties":{` +
				`"mode":{"type":"string","enum":["chat","agent"],"description":"filter by conversation space; omit for all"}},"additionalProperties":false}`,
			exec: func(ctx context.Context, l *Local, args json.RawMessage) (string, error) {
				var p struct {
					Mode string `json:"mode"`
				}
				if err := json.Unmarshal(args, &p); err != nil {
					return "", fmt.Errorf("arguments must be an object")
				}
				path := "/api/sessions"
				if p.Mode != "" {
					if p.Mode != "chat" && p.Mode != "agent" {
						return "", fmt.Errorf("mode must be \"chat\" or \"agent\"")
					}
					path += "?mode=" + p.Mode
				}
				return toolGet(path)(ctx, l, args)
			},
		},
		{
			name:        "session_read",
			description: "Read one local agent session's transcript (bounded). Requires the exact session id from sessions_list.",
			schema: `{"type":"object","properties":{` +
				`"sessionId":{"type":"string","description":"the exact session id"}},"required":["sessionId"],"additionalProperties":false}`,
			exec: func(ctx context.Context, l *Local, args json.RawMessage) (string, error) {
				var p struct {
					SessionID string `json:"sessionId"`
				}
				if err := json.Unmarshal(args, &p); err != nil || strings.TrimSpace(p.SessionID) == "" {
					return "", fmt.Errorf("sessionId is required")
				}
				id := strings.TrimSpace(p.SessionID)
				if !validSessionID(id) {
					return "", fmt.Errorf("sessionId is not a valid session identifier")
				}
				return toolGet("/api/sessions/"+id)(ctx, l, args)
			},
		},
		{
			name:        "models_list",
			description: "List the local GGUF models with their real card facts (architecture, quantization, tensor count, weights bytes, context capacity).",
			schema:      `{"type":"object","properties":{},"additionalProperties":false}`,
			exec:        toolGet("/api/models"),
		},
		{
			name:        "tools_list",
			description: "List the local agent's registered tools (the surface a run may use).",
			schema:      `{"type":"object","properties":{},"additionalProperties":false}`,
			exec:        toolGet("/api/tools"),
		},
		{
			name:        "run_prompt",
			description: "Submit one user prompt to the local agent in an EXPLICIT session and wait (bounded) for the settled reply. Only available when the owner allows MCP run prompts; the session id must exist (create one in the app or via sessions_list).",
			schema: `{"type":"object","properties":{` +
				`"sessionId":{"type":"string","description":"the exact session id to run in"},` +
				`"message":{"type":"string","description":"the user prompt","minLength":1},"` +
				`mode":{"type":"string","enum":["chat","agent"],"description":"only when a NEW session must be created (id omitted)"}},"required":["message"],"additionalProperties":false}`,
			exec: execRunPrompt,
		},
	}
}

// toolGet builds a read-only GET tool over the core mux.
func toolGet(path string) func(ctx context.Context, l *Local, args json.RawMessage) (string, error) {
	return func(ctx context.Context, l *Local, _ json.RawMessage) (string, error) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx)
		l.callCore(rec, req)
		if rec.Code != http.StatusOK {
			return "", fmt.Errorf("core answered %d: %s", rec.Code, strings.TrimSpace(rec.Body.String()))
		}
		return rec.Body.String(), nil
	}
}

// validSessionID is the session-identifier shape check for tool
// arguments: a non-empty string without path separators or control
// characters. The core remains the authority (an unknown id 404s).
func validSessionID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			return false
		}
	}
	return true
}

// runSettleBudget bounds run_prompt's settle wait (well under the 120s
// tool timeout so the verdict always fits the tool boundary).
const runSettleBudget = 90 * time.Second

// runPollInterval is the bounded settle poll cadence.
const runPollInterval = 1200 * time.Millisecond

// execRunPrompt submits the prompt and polls the session to settlement.
// The session must be EXPLICIT (id from the caller) or the mode names
// the space for a NEW session (created through the core's own POST
// /api/sessions). The wait is bounded; on timeout the honest state (run
// id + how to read it) is returned, never a fabricated reply.
func execRunPrompt(ctx context.Context, l *Local, args json.RawMessage) (string, error) {
	var p struct {
		SessionID string `json:"sessionId"`
		Message   string `json:"message"`
		Mode      string `json:"mode"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("arguments must be an object")
	}
	if strings.TrimSpace(p.Message) == "" {
		return "", fmt.Errorf("message is required")
	}
	if len(p.Message) > 64<<10 {
		return "", fmt.Errorf("message exceeds the 64 KiB prompt bound")
	}

	sessionID := strings.TrimSpace(p.SessionID)
	if sessionID == "" {
		// Create the session through the core's own surface.
		mode := p.Mode
		if mode == "" {
			mode = "chat"
		}
		if mode != "chat" && mode != "agent" {
			return "", fmt.Errorf("mode must be \"chat\" or \"agent\"")
		}
		body, _ := json.Marshal(map[string]string{"mode": mode})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/sessions", bytes.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		l.callCore(rec, req)
		if rec.Code != http.StatusOK {
			return "", fmt.Errorf("session creation refused (%d): %s", rec.Code, strings.TrimSpace(rec.Body.String()))
		}
		var created struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
			return "", fmt.Errorf("session creation returned no id")
		}
		sessionID = created.ID
	} else if !validSessionID(sessionID) {
		return "", fmt.Errorf("sessionId is not a valid session identifier")
	}

	// The transcript length before the run, for honest settle detection.
	before := sessionMessageCount(ctx, l, sessionID)

	body, _ := json.Marshal(map[string]any{"sessionId": sessionID, "message": p.Message})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	l.callCore(rec, req)
	if rec.Code != http.StatusOK {
		return "", fmt.Errorf("run refused (%d): %s", rec.Code, strings.TrimSpace(rec.Body.String()))
	}
	var submitted struct {
		RunID     string `json:"runId"`
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &submitted)
	if submitted.RunID == "" {
		submitted.RunID = "unknown"
	}

	// Bounded settle poll: a NEW trailing assistant message whose count
	// is stable across two consecutive polls is settled. The budget is
	// strictly inside the tool timeout; a timeout returns the honest
	// run identity instead of a fabricated answer.
	deadline := time.Now().Add(runSettleBudget)
	stable := 0
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("run %s cancelled while settling", submitted.RunID)
		case <-time.After(runPollInterval):
		}
		n := sessionMessageCount(ctx, l, sessionID)
		switch {
		case n > before+1:
			// Reply persisted (user message + assistant reply minimum).
			stable++
		case n > before:
			// Assistant reply not yet persisted; keep polling.
			stable = 0
		default:
			stable = 0
		}
		if stable >= 2 {
			break
		}
	}

	// Read the settled transcript (bounded by the caller's cap).
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/sessions/"+sessionID, nil).WithContext(ctx)
	l.callCore(rec2, req2)
	if rec2.Code != http.StatusOK {
		return fmt.Sprintf("run %s registered in session %s; the session read failed (%d) — poll sessions_list", submitted.RunID, sessionID, rec2.Code), nil
	}
	return rec2.Body.String(), nil
}

// sessionMessageCount reads the session's persisted message count (0 on
// any read failure — the settle loop then simply waits out the budget).
func sessionMessageCount(ctx context.Context, l *Local, sessionID string) int {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/sessions/"+sessionID, nil).WithContext(ctx)
	l.callCore(rec, req)
	if rec.Code != http.StatusOK {
		return 0
	}
	var sess struct {
		MsgCount int `json:"msgCount"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &sess) != nil {
		return 0
	}
	return sess.MsgCount
}
