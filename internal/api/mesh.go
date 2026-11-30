// mesh.go — the Mesh Computing read surface (run 46342626805 UI update).
//
// The mesh package is the SINGLE production authority for distributed
// AI-inference compute; this handler is a read-only window over its
// published state. It never starts, stops, configures or dispatches
// anything: the owner's enable decision stays in the configuration, and
// job submission stays behind the coordinator's allowlist and
// privacy-class gates. The surface exists so the shell's Mesh workspace
// (and any local read-only consumer) sees the SAME truth the manager
// holds — lifecycle facts, the sanitized job summary and recent job
// records with payload and result bytes excluded by construction.
//
// Honesty contract: phase 1 of the mesh blueprint has no transport, no
// discovery and no peers; a fresh installation reports enabled=false,
// started=false with zero jobs. The answer names that state explicitly
// instead of dressing it up as connectivity.
package api

import (
	"net/http"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/mesh"
)

// meshMaxRecent bounds the recent-jobs list this surface serves; the
// manager itself caps at mesh.maxRecentJobs — the handler asks for the
// cap and lets the authority apply its own bound.
const meshMaxRecent = mesh.MaxRecentJobs

// meshManager resolves the live mesh authority off the ONE runtime
// stack. A stack without a mesh manager (construction failed at boot)
// is reported, never fabricated.
func (s *Server) meshManager() *mesh.Manager {
	if s.stack == nil {
		return nil
	}

	return s.stack.Mesh
}

// handleMesh serves the read-only mesh state. GET/HEAD only.
func (s *Server) handleMesh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, errMethodNotAllowed())

		return
	}

	mgr := s.meshManager()
	if mgr == nil {
		writeJSON(w, map[string]any{
			"available": false,
			"enabled":   false,
			"started":   false,
			"reason":    "the mesh manager is unavailable on this runtime stack",
		})

		return
	}

	st := mgr.Status()
	writeJSON(w, map[string]any{
		"available": true,
		"enabled":   st.Enabled,
		"started":   st.Started,
		"role":      st.Role,
		"jobs":      st.Jobs,
		"recent":    mgr.RecentJobs(meshMaxRecent),
		"note":      "mesh computing is disabled by default and only the owner's explicit enable turns anything on; job payloads and results are never served on this surface",
	})
}
