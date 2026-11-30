package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
)

// The Mesh Computing read surface (run 46342626805 UI update): read-only,
// honest about the disabled default, and never carrying payload/result
// bytes. These tests exercise the route through the real Handler with a
// real runtime stack — the same surface the shell's Mesh workspace reads.

func TestMeshEndpointDisabledByDefault(t *testing.T) {
	server, _ := newTestServer(t)

	resp, err := http.Get(server.URL + "/api/mesh")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	var body struct {
		Available bool             `json:"available"`
		Enabled   bool             `json:"enabled"`
		Started   bool             `json:"started"`
		Role      string           `json:"role"`
		Jobs      map[string]int   `json:"jobs"`
		Recent    []map[string]any `json:"recent"`
		Note      string           `json:"note"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}

	// The fail-closed default: mesh exists on the stack (constructed at
	// boot) but is disabled, never started, and holds zero jobs.
	if !body.Available {
		t.Fatalf("available = false — the runtime stack must construct the mesh manager")
	}
	if body.Enabled || body.Started {
		t.Fatalf("enabled=%v started=%v — mesh is OFF by default and Start is owner-gated", body.Enabled, body.Started)
	}
	if len(body.Recent) != 0 {
		t.Fatalf("recent = %v, want empty on a fresh install", body.Recent)
	}
	if body.Note == "" {
		t.Fatalf("the honesty note is missing — the surface must name the disabled default")
	}
	for _, key := range []string{"pending", "leased", "running", "committed", "failed", "canceled"} {
		if v, ok := body.Jobs[key]; ok && v != 0 {
			t.Fatalf("jobs.%s = %d on a fresh install, want 0", key, v)
		}
	}
}

func TestMeshEndpointRejectsNonGET(t *testing.T) {
	server, _ := newTestServer(t)

	resp, err := http.Post(server.URL+"/api/mesh", "application/json", nil)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405 — the mesh surface is read-only", resp.StatusCode)
	}
}

// TestMeshEndpointNeverCarriesJobBytes: the sanitized projection must
// never expose the payload/result byte fields. The whole-response scan
// is the proof: no JSON key of the byte fields can appear anywhere.
func TestMeshEndpointNeverCarriesJobBytes(t *testing.T) {
	server, _ := newTestServer(t)

	resp, err := http.Get(server.URL + "/api/mesh")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()

	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}

	encoded, _ := json.Marshal(raw)
	if strings.Contains(string(encoded), "\"payload\"") || strings.Contains(string(encoded), "\"result\"") {
		t.Fatalf("the mesh surface leaked a payload/result field: %s", encoded)
	}
	if _, ok := raw["recent"]; !ok {
		t.Fatalf("the surface must always carry the recent list (possibly empty)")
	}
}

// The in-shell 3D Studio topology route (run 46342626805 UI update): the
// SAME validated read-only DTO the loopback browser viewer serves, on
// the shell's same-origin surface.

func TestStudioTopologyEndpointShape(t *testing.T) {
	// StudioEnabled MUST be set through the pre-New mutator: EnsureSetup
	// arms the startup-maintenance goroutine, which concurrently copies
	// the shared config struct — writing the returned cfg after
	// newTestServer raced with it and failed the race gate on run
	// 46416764430 (mesh_api_test.go used to set it at this exact point).
	server, _ := newTestServerConfigured(t, func(c *config.Config) {
		c.StudioEnabled = true
	})

	resp, err := http.Get(server.URL + "/api/studio/topology")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control = %q, want no-store — the topology is a live read model", cc)
	}

	var body struct {
		GeneratedAt string `json:"generatedAt"`
		Nodes       []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
			Kind  string `json:"kind"`
		} `json:"nodes"`
		Edges []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"edges"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(body.Nodes) == 0 {
		t.Fatalf("the topology served zero nodes — the composition must fail closed, never empty")
	}
	ids := map[string]bool{}
	for _, n := range body.Nodes {
		if n.ID == "" || n.Label == "" {
			t.Fatalf("node with empty id/label: %+v", n)
		}
		if ids[n.ID] {
			t.Fatalf("duplicate node id %q", n.ID)
		}
		ids[n.ID] = true
	}
	for _, e := range body.Edges {
		if !ids[e.From] || !ids[e.To] {
			t.Fatalf("dangling edge %v", e)
		}
	}
}

func TestStudioTopologyEndpointRejectsNonGET(t *testing.T) {
	server, _ := newTestServer(t)

	resp, err := http.Post(server.URL+"/api/studio/topology", "application/json", nil)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405 — the scene has no command route", resp.StatusCode)
	}
}
