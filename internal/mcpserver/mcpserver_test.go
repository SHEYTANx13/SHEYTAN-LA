package mcpserver_test

// mcpserver_test.go — protocol, policy and real-core coverage:
//
//   - initialize handshake + protocol-version negotiation (echo and
//     unsupported-offer fallback);
//   - notifications are never answered; unknown methods fail typed;
//   - tools/list DENY-BY-DEFAULT: run_prompt is invisible until the
//     owner allows it, and a direct call is refused even when named;
//   - read-only tools return REAL core data through the in-process mux;
//   - the HTTP transport answers POST and refuses GET; oversized bodies
//     are refused without allocation;
//   - the stdio transport answers line-delimited JSON-RPC and exits
//     cleanly on EOF.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/api"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	mcpserver "github.com/SHEYTANx13/SHEYTAN-LA/internal/mcpserver"
)

// testMaxMessage mirrors the server's bound (the real constant is
// internal to the package under test).
const testMaxMessage = 1 << 20

// newTestLocal builds a Local over a REAL api.Server mux (the same
// construction every serving mode uses) with a controllable policy flag.
func newTestLocal(t *testing.T, allowRunPrompt *bool) *mcpserver.Local {
	t.Helper()

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.ModelsDir = cfg.DataDir + "/models"
	cfg.SessionsDir = cfg.DataDir + "/sessions"
	cfg.Host = "127.0.0.1"
	cfg.Port = 0
	cfg.Provider = "local"
	cfg.LlamaAutoStart = false
	cfg.UpdateSchedule = "off"

	srv, err := api.New(cfg)
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	if err := srv.EnsureSetup(); err != nil {
		t.Fatalf("EnsureSetup: %v", err)
	}
	t.Cleanup(srv.Close)

	core := srv.Handler()
	return mcpserver.NewLocal("test-agent", "test-version",
		func() http.Handler { return core },
		func() bool { return allowRunPrompt != nil && *allowRunPrompt },
	)
}

func rpc(id int, method string, params any) []byte {
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": id, "method": method, "params": params,
	})
	return b
}

type testRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func resultOf(t *testing.T, raw json.RawMessage) (map[string]any, *testRPCError) {
	t.Helper()
	var resp struct {
		Result map[string]any `json:"result"`
		Error  *testRPCError  `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("response is not JSON: %v (%s)", err, string(raw))
	}
	return resp.Result, resp.Error
}

func TestInitializeEchoesSupportedVersion(t *testing.T) {
	l := newTestLocal(t, nil)
	resp := l.HandleMessage(context.Background(), rpc(1, "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"clientInfo":      map[string]string{"name": "test", "version": "0"},
	}))
	res, errBody := resultOf(t, resp)
	if errBody != nil {
		t.Fatalf("initialize failed: %+v", errBody)
	}
	if res["protocolVersion"] != "2025-03-26" {
		t.Fatalf("protocolVersion = %v, want the offered 2025-03-26 echoed", res["protocolVersion"])
	}
	info, _ := res["serverInfo"].(map[string]any)
	if info == nil || info["name"] != "test-agent" {
		t.Fatalf("serverInfo missing or wrong: %+v", res["serverInfo"])
	}
	if _, ok := res["capabilities"].(map[string]any)["tools"]; !ok {
		t.Fatalf("tools capability missing: %+v", res["capabilities"])
	}
}

func TestInitializeAnswersBaselineOnUnsupportedOffer(t *testing.T) {
	l := newTestLocal(t, nil)
	resp := l.HandleMessage(context.Background(), rpc(1, "initialize", map[string]any{
		"protocolVersion": "1999-01-01",
	}))
	res, errBody := resultOf(t, resp)
	if errBody != nil {
		t.Fatalf("initialize failed: %+v", errBody)
	}
	if res["protocolVersion"] != mcpserver.ProtocolVersion {
		t.Fatalf("protocolVersion = %v, want the baseline %s", res["protocolVersion"], mcpserver.ProtocolVersion)
	}
}

func TestNotificationsAreNeverAnswered(t *testing.T) {
	l := newTestLocal(t, nil)
	if resp := l.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); resp != nil {
		t.Fatalf("notification must not be answered, got %s", string(resp))
	}
}

func TestUnknownMethodFailsTyped(t *testing.T) {
	l := newTestLocal(t, nil)
	resp := l.HandleMessage(context.Background(), rpc(7, "resources/list", map[string]any{}))
	_, errBody := resultOf(t, resp)
	if errBody == nil || errBody.Code != -32601 {
		t.Fatalf("want errMethodNotFound, got %+v", errBody)
	}
}

func TestToolsListDenyByDefault(t *testing.T) {
	allowed := false
	l := newTestLocal(t, &allowed)
	resp := l.HandleMessage(context.Background(), rpc(2, "tools/list", map[string]any{}))
	res, errBody := resultOf(t, resp)
	if errBody != nil {
		t.Fatalf("tools/list failed: %+v", errBody)
	}
	raw, _ := json.Marshal(res["tools"])
	var tools []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &tools); err != nil {
		t.Fatalf("tools shape wrong: %v (%s)", err, string(raw))
	}
	if len(tools) == 0 {
		t.Fatal("the read-only tool set must never be empty")
	}
	for _, tool := range tools {
		if tool.Name == "run_prompt" {
			t.Fatal("run_prompt must be INVISIBLE while the owner has not allowed it")
		}
	}
	// Direct call under the same policy: refused, typed.
	call := l.HandleMessage(context.Background(), rpc(3, "tools/call", map[string]any{
		"name": "run_prompt", "arguments": map[string]any{"message": "hi"},
	}))
	_, errBody = resultOf(t, call)
	if errBody == nil {
		t.Fatal("run_prompt call must be refused while disallowed")
	}
}

func TestToolsListExposesRunPromptWhenAllowed(t *testing.T) {
	allowed := true
	l := newTestLocal(t, &allowed)
	resp := l.HandleMessage(context.Background(), rpc(2, "tools/list", map[string]any{}))
	res, _ := resultOf(t, resp)
	raw, _ := json.Marshal(res["tools"])
	if !strings.Contains(string(raw), "run_prompt") {
		t.Fatalf("run_prompt must be listed when allowed; tools = %s", string(raw))
	}
}

func TestReadOnlyToolReturnsRealCoreData(t *testing.T) {
	l := newTestLocal(t, nil)
	call := l.HandleMessage(context.Background(), rpc(4, "tools/call", map[string]any{
		"name": "core_health", "arguments": map[string]any{},
	}))
	res, errBody := resultOf(t, call)
	if errBody != nil {
		t.Fatalf("core_health failed: %+v", errBody)
	}
	content, _ := json.Marshal(res["content"])
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &parts); err != nil || len(parts) != 1 || parts[0].Type != "text" {
		t.Fatalf("content shape wrong: %s", string(content))
	}
	if !strings.Contains(parts[0].Text, "ok") && !strings.Contains(parts[0].Text, "status") {
		t.Fatalf("core_health text missing the health payload: %.120s", parts[0].Text)
	}
}

func TestSessionReadRefusesPathShapedIDs(t *testing.T) {
	l := newTestLocal(t, nil)
	call := l.HandleMessage(context.Background(), rpc(5, "tools/call", map[string]any{
		"name": "session_read",
		"arguments": map[string]any{
			"sessionId": "../../etc/passwd",
		},
	}))
	res, _ := resultOf(t, call)
	content, _ := json.Marshal(res["content"])
	var parts []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(content, &parts)
	if res["isError"] != true || len(parts) == 0 ||
		!strings.Contains(parts[0].Text, "not a valid session identifier") {
		t.Fatalf("path-shaped session id must fail typed; got %s", string(content))
	}
}

func TestHTTPTransportPostAndRefusals(t *testing.T) {
	l := newTestLocal(t, nil)
	h := l.HTTPHandler()

	// GET → 405 with Allow.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mcp", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /mcp = %d, want 405", rec.Code)
	}

	// Valid POST → the initialize answer.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(
		rpc(9, "initialize", map[string]any{"protocolVersion": mcpserver.ProtocolVersion})))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /mcp = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"protocolVersion"`) {
		t.Fatalf("POST answer missing the initialize result: %.120s", rec.Body.String())
	}

	// Notification POST → 202, no body answer.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/mcp",
		bytes.NewReader([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("notification POST = %d, want 202", rec.Code)
	}

	// Oversized body → refused without allocation.
	huge := make([]byte, testMaxMessage+1)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(huge))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body = %d, want 413", rec.Code)
	}
}

func TestStdioTransportLinesAndCleanEOF(t *testing.T) {
	allowed := false
	l := newTestLocal(t, &allowed)

	var in bytes.Buffer
	in.Write(rpc(1, "initialize", map[string]any{"protocolVersion": mcpserver.ProtocolVersion}))
	in.WriteByte('\n')
	in.WriteString(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")
	in.WriteString("\n") // blank lines are skipped, never answered
	in.Write(rpc(2, "tools/list", map[string]any{}))
	in.WriteByte('\n')

	var out bytes.Buffer
	if err := l.ServeStdio(context.Background(), &in, &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want exactly 2 responses (initialize + tools/list), got %d: %s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"protocolVersion"`) {
		t.Fatalf("first line must be the initialize answer: %s", lines[0])
	}
	if strings.Contains(lines[1], "run_prompt") {
		t.Fatalf("stdio tools/list must be deny-by-default: %s", lines[1])
	}
}

// TestCoreHandlerMountsMCPEndpoint pins the wiring: the REAL core mux
// answers /mcp with the MCP protocol (the integration point every
// serving mode — serve, headless, localipc — inherits).
func TestCoreHandlerMountsMCPEndpoint(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.ModelsDir = cfg.DataDir + "/models"
	cfg.SessionsDir = cfg.DataDir + "/sessions"
	cfg.Host = "127.0.0.1"
	cfg.Port = 0
	cfg.Provider = "local"
	cfg.LlamaAutoStart = false
	cfg.UpdateSchedule = "off"

	srv, err := api.New(cfg)
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	t.Cleanup(srv.Close)
	if err := srv.EnsureSetup(); err != nil {
		t.Fatalf("EnsureSetup: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(
		rpc(1, "initialize", map[string]any{"protocolVersion": mcpserver.ProtocolVersion})))
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST core/mcp = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "protocolVersion") {
		t.Fatalf("the mounted endpoint answered non-MCP content: %.120s", rec.Body.String())
	}
}

func TestMalformedLineAnswersParseError(t *testing.T) {
	l := newTestLocal(t, nil)
	var in bytes.Buffer
	in.WriteString("this is not json\n")
	var out bytes.Buffer
	if err := l.ServeStdio(context.Background(), &in, &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	if !strings.Contains(out.String(), `"error"`) || !strings.Contains(out.String(), "not valid JSON") {
		t.Fatalf("malformed line must answer a parse error, got: %s", out.String())
	}
}
