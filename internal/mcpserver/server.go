// Package mcpserver implements the Model Context Protocol SERVER side:
// SHEYTAN-LA exposes its local agent surface to EXTERNAL MCP clients
// (desktop MCP hosts, remote/online agents) so local and online agent
// work can be combined over one protocol.
//
// Architecture (the mirror of internal/mcp, the MCP CLIENT side):
//
//	External MCP client (online agent, MCP host)
//	      ↓  JSON-RPC 2.0 (stdio lines or POST /mcp)
//	MCP Server adapter (THIS package — bounded, deny-by-default)
//	      ↓  in-process HTTP (the ONE core mux)
//	Go Core  (internal/api.Server — validation, permissions, state)
//
// The adapter owns NO business logic: every tool call is an in-process
// request against the same core mux the desktop IPC and the headless API
// serve, so validation, redaction, permissions and durable state stay in
// exactly one authority. The tool surface is read-only by default; the
// one mutating tool (run_prompt) exists only when the owner explicitly
// allows it in configuration (MCPAllowRunPrompt), and even then it is
// bounded: explicit session scope, a bounded settle wait, a bounded
// result size. Fail closed everywhere.
package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ProtocolVersion is the baseline MCP protocol version this server
// speaks. A client's initialize offer is echoed when this server also
// supports it (see negotiateVersion); otherwise the baseline is answered
// and the CLIENT decides to proceed or refuse (the spec's negotiation).
const ProtocolVersion = "2024-11-05"

// supportedVersions are the protocol versions this server can speak.
// Newer dated revisions are accepted because this server uses only the
// stable core surface (initialize / ping / tools.list / tools.call) —
// no capability that changed shape across those revisions.
var supportedVersions = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

// negotiateVersion answers the client's initialize offer: the offered
// version when supported, else the server baseline.
func negotiateVersion(offered string) string {
	if supportedVersions[offered] {
		return offered
	}
	return ProtocolVersion
}

// Bounds (mirroring the internal/mcp client's limits — one policy class
// on both sides of the protocol).
const (
	// maxMessageBytes bounds ONE inbound JSON-RPC message.
	maxMessageBytes = 1 << 20 // 1 MiB
	// resultSizeCap bounds one tool result delivered to the client.
	resultSizeCap = 32 << 10 // 32 KiB
	// toolTimeout bounds one tool execution.
	toolTimeout = 120 * time.Second
)

// JSON-RPC error codes (the standard transport+protocol subset).
const (
	errParse          = -32700
	errInvalidRequest = -32600
	errMethodNotFound = -32601
	errInvalidParams  = -32602
	errInternal       = -32603
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Local is the MCP server bound to the local core.
type Local struct {
	// core returns the ONE core mux (api.Server.Handler). It is a func
	// so the adapter never pins a half-constructed mux and never mounts
	// itself into the mux it drives.
	core func() http.Handler
	// allowRunPrompt reports the owner's live run_prompt opt-in.
	allowRunPrompt func() bool
	// self is the server identity answered by initialize.
	self serverInfo

	tools []mcpTool
}

type serverInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// NewLocal binds an MCP server to the local core mux. allowRunPrompt is
// consulted live on every tools/list and tools/call so an owner's
// configuration change takes effect without rebuilding the server.
func NewLocal(name, version string, core func() http.Handler, allowRunPrompt func() bool) *Local {
	l := &Local{
		core:           core,
		allowRunPrompt: allowRunPrompt,
		self:           serverInfo{Name: name, Version: version},
	}
	l.tools = l.buildTools()
	return l
}

// currentTools returns the tool surface for THIS moment: the read-only
// set, plus run_prompt only while the owner allows it.
func (l *Local) currentTools() []mcpTool {
	if l.allowRunPrompt != nil && l.allowRunPrompt() {
		return l.tools
	}
	out := make([]mcpTool, 0, len(l.tools))
	for _, t := range l.tools {
		if t.name != "run_prompt" {
			out = append(out, t)
		}
	}
	return out
}

// toolByName resolves a tool under the CURRENT policy: run_prompt is
// unresolvable unless the owner allows it (deny-by-default).
func (l *Local) toolByName(name string) (mcpTool, bool) {
	for _, t := range l.currentTools() {
		if t.name == name {
			return t, true
		}
	}
	return mcpTool{}, false
}

// callCore routes one request through the ONE core mux (in-process, no
// listener, no second transport).
func (l *Local) callCore(w http.ResponseWriter, r *http.Request) {
	l.core().ServeHTTP(w, r)
}

// ---------------------------------------------------------------------------
// JSON-RPC message handling
// ---------------------------------------------------------------------------

// HandleMessage processes ONE JSON-RPC message and returns the response
// (nil for notifications). The context bounds tool execution.
func (l *Local) HandleMessage(ctx context.Context, raw []byte) json.RawMessage {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return errorResponse(nil, errParse, "parse error: request is not valid JSON")
	}
	if req.JSONRPC != "2.0" {
		return errorResponse(req.ID, errInvalidRequest, `jsonrpc must be exactly "2.0"`)
	}
	if req.Method == "" {
		return errorResponse(req.ID, errInvalidRequest, "method is required")
	}

	respond := len(req.ID) > 0 && string(req.ID) != "null"

	switch req.Method {
	case "initialize":
		if !respond {
			return nil
		}
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		result := map[string]any{
			"protocolVersion": negotiateVersion(p.ProtocolVersion),
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": l.self,
		}
		return resultResponse(req.ID, result)

	case "notifications/initialized", "notifications/cancelled":
		return nil // notifications: never answered

	case "ping":
		if !respond {
			return nil
		}
		return resultResponse(req.ID, map[string]any{})

	case "tools/list":
		if !respond {
			return nil
		}
		tools := l.currentTools()
		out := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			out = append(out, map[string]any{
				"name":        t.name,
				"description": t.description,
				"inputSchema": json.RawMessage(t.schema),
			})
		}
		return resultResponse(req.ID, map[string]any{"tools": out})

	case "tools/call":
		if !respond {
			return nil
		}
		return l.handleToolCall(ctx, req)

	default:
		if !respond {
			return nil
		}
		return errorResponse(req.ID, errMethodNotFound, fmt.Sprintf("method %q is not supported by this server", req.Method))
	}
}

// handleToolCall executes tools/call through the execution boundary:
// bounded time, bounded result, typed refusal for unknown tools.
func (l *Local) handleToolCall(ctx context.Context, req rpcRequest) json.RawMessage {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &p); err != nil {
		return errorResponse(req.ID, errInvalidParams, "params must be an object with a tool name")
	}

	tool, ok := l.toolByName(p.Name)
	if !ok {
		return errorResponse(req.ID, errInvalidParams,
			fmt.Sprintf("tool %q is not exposed by this server (deny-by-default policy)", p.Name))
	}

	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()

	text, err := tool.exec(ctx, l, orEmptyObject(p.Arguments))
	if err != nil {
		// Typed tool failure: the MCP shape for "the tool ran and
		// refused" is an isError result, not a JSON-RPC error — the
		// client's model sees the reason either way.
		return resultResponse(req.ID, map[string]any{
			"content": []map[string]any{{"type": "text", "text": boundResult(err.Error())}},
			"isError": true,
		})
	}
	return resultResponse(req.ID, map[string]any{
		"content": []map[string]any{{"type": "text", "text": boundResult(text)}},
	})
}

func orEmptyObject(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage("{}")
	}
	return raw
}

// boundResult enforces the result size cap (same cap as the client side).
func boundResult(s string) string {
	if len(s) > resultSizeCap {
		return s[:resultSizeCap] + fmt.Sprintf("\n[result bounded at %d bytes]", resultSizeCap)
	}
	return s
}

func resultResponse(id json.RawMessage, result any) json.RawMessage {
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "result": result})
	if err != nil {
		return errorResponse(id, errInternal, "response marshal failure")
	}
	return raw
}

func errorResponse(id json.RawMessage, code int, message string) json.RawMessage {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	raw, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage(id),
		"error":   rpcErrorBody{Code: code, Message: message},
	})
	return raw
}

// ---------------------------------------------------------------------------
// Transports
// ---------------------------------------------------------------------------

// ServeStdio runs the MCP server over newline-delimited JSON-RPC on
// stdin/stdout — the transport local MCP hosts (and the stdio client in
// internal/mcp) speak. It returns when stdin closes or ctx is cancelled.
// Malformed lines are answered with a parse error (id null); oversized
// lines are refused without allocation.
func (l *Local) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	w := &syncWriter{w: out}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), maxMessageBytes)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if !sc.Scan() {
			return nil // stdin closed: clean shutdown
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if len(line) > maxMessageBytes {
			writeJSONLines(w, errorResponse(nil, errInvalidRequest, "message exceeds the size bound"))
			continue
		}
		if resp := l.HandleMessage(ctx, []byte(line)); resp != nil {
			writeJSONLines(w, resp)
		}
	}
}

// HTTPHandler serves the MCP protocol over HTTP: ONE JSON-RPC message
// per POST (bounded body), the response as one JSON document. This is
// the transport ONLINE agents use against the API server (loopback by
// default; token-gated when an API token is configured).
func (l *Local) HTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "the MCP endpoint accepts POST (one JSON-RPC message per request)", http.StatusMethodNotAllowed)
			return
		}

		body := http.MaxBytesReader(w, r.Body, maxMessageBytes)
		raw, err := io.ReadAll(body)
		if err != nil {
			writeJSONHTTP(w, http.StatusRequestEntityTooLarge, errorResponse(nil, errInvalidRequest, "request body exceeds the size bound"))
			return
		}
		if len(raw) == 0 {
			writeJSONHTTP(w, http.StatusBadRequest, errorResponse(nil, errParse, "empty request body"))
			return
		}

		resp := l.HandleMessage(r.Context(), raw)
		if resp == nil {
			// A notification over HTTP has no response channel — answer
			// 202 so the client knows the message was consumed.
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSONHTTP(w, http.StatusOK, resp)
	})
}

// --- small shared writers -------------------------------------------------

type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

func writeJSONLines(w io.Writer, raw json.RawMessage) {
	_, _ = w.Write(append(raw, '\n'))
}

func writeJSONHTTP(w http.ResponseWriter, status int, raw json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}
