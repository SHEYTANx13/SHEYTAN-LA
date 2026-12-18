// llama_vision.go — multimodal projector state: vision activation,
// projector path and the VisionStatus snapshot surface. Split verbatim
// from llama.go (same package, zero API changes).

package llm

import (
	"os"
	"path/filepath"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/vision"
)

// VisionActive reports whether the running engine carries a multimodal
// projector.
func (s *LlamaServer) VisionActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return aliveStates[s.state] && s.mmproj != ""
}

// ProjectorPath returns the active projector file.
func (s *LlamaServer) ProjectorPath() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.mmproj
}

// setVision records a vision state-machine transition (v1.2.0). Every
// caller passes a reason grounded in real evidence: pairing, a verified
// boot, projector rejection, or an unresolvable override.
func (s *LlamaServer) setVision(state vision.State, reason string) {
	s.mu.Lock()
	s.visionState = state
	s.visionReason = reason
	s.mu.Unlock()
}

// visionSnapshot reads the current vision state under the lock.
func (s *LlamaServer) visionSnapshot() (vision.State, string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.visionState, s.visionReason
}

// VisionStatus is the runtime vision readiness surface consumed by
// /api/engine (v1.2.0). Ready is only ever reported because the engine is
// actually serving WITH the projector; the projector byte size is measured
// from disk at snapshot time.
type VisionStatus struct {
	Active         bool         `json:"active"`
	State          vision.State `json:"state"`
	Reason         string       `json:"reason,omitempty"`
	Projector      string       `json:"projector,omitempty"`
	ProjectorName  string       `json:"projectorName,omitempty"`
	ProjectorBytes int64        `json:"projectorBytes,omitempty"`
}

// VisionStatus returns the current vision readiness of the engine. Before
// the first boot it reports the evidence-backed capability evaluation for
// the configured model; during a boot it reports loading; after a verified
// boot with the projector it reports ready.
func (s *LlamaServer) VisionStatus() VisionStatus {
	state, reason := s.visionSnapshot()

	s.mu.Lock()
	mmproj := s.mmproj
	alive := aliveStates[s.state]
	engineReady := s.state == StateReady || s.state == StateRunning ||
		s.state == StateBusy
	s.mu.Unlock()

	if !state.Known() {
		state = vision.StateSupported
		reason = "no boot has evaluated vision yet"
	}

	// A projector in flight on a verified engine is READY — the engine
	// state machine only reaches Ready after /health + model
	// verification succeeded with that exact launch configuration.
	if alive && mmproj != "" && state == vision.StateLoading && engineReady {
		state = vision.StateReady
		reason = "mmproj verified: engine serving with the paired projector " +
			filepath.Base(mmproj)
	}

	vs := VisionStatus{
		Active: alive && mmproj != "",
		State:  state,
		Reason: reason,
	}

	if mmproj != "" {
		vs.Projector = mmproj
		vs.ProjectorName = filepath.Base(mmproj)
		if fi, err := os.Stat(mmproj); err == nil {
			vs.ProjectorBytes = fi.Size()
		}
	}

	return vs
}
