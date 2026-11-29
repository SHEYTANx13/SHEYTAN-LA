// assets.go — the GUI Asset Creator API surface (internal/assetforge).
//
// The routes are the ONLY way the web shell's "GUI Asset Creator" view
// talks to the core: briefs start bounded generations, jobs are observed,
// and the export route streams ONE zip bundle. Validation, safety review,
// grounding and packaging live entirely in internal/assetforge — this
// file only parses the request shapes, enforces the transport limits and
// answers with the typed errors.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/assetforge"
)

// maxAssetImageBytes mirrors assetforge.MaxImageBytes at the transport
// edge (multipart bodies are bounded BEFORE any decode).
const maxAssetImageBytes = int64(assetforge.MaxImageBytes)

// handleAssetsGenerate starts one generation.
func (s *Server) handleAssetsGenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errMethodNotAllowed())
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, assetforge.MaxPromptBytes+4096)

	var req struct {
		Kind    string   `json:"kind"`
		Prompt  string   `json:"prompt"`
		Vision  bool     `json:"vision"`
		Palette []string `json:"palette,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("the generate request must be one JSON object (kind, prompt, vision)"))
		return
	}

	var imageData []byte
	if req.Vision {
		if data, err := s.assetImageBytes(r); err == nil && len(data) > 0 {
			imageData = data
		} else if err != nil && !errors.Is(err, assetforge.ErrImageUndecodable) {
			// A missing/malformed multipart body with vision=true is a
			// typed refusal — never a silent text-only fallback.
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}

	brief := assetforge.Brief{
		Kind:      assetforge.Kind(req.Kind),
		Prompt:    req.Prompt,
		Palette:   req.Palette,
		UseVision: req.Vision && imageData != nil,
	}

	if grounding := s.assets.ImageReference(); grounding != nil && brief.UseVision {
		brief.Palette = grounding.Palette
	}

	id, err := s.assets.Generate(r.Context(), brief, imageData)
	if err != nil {
		writeErr(w, assetErrStatus(err), err)
		return
	}

	writeJSON(w, map[string]string{"jobId": id})
}

// assetImageBytes reads the multipart "image" file when present.
func (s *Server) assetImageBytes(r *http.Request) ([]byte, error) {
	if err := r.ParseMultipartForm(maxAssetImageBytes); err != nil {
		// No multipart body at all: treat as "no image attached" only when
		// the request carries no multipart content type.
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			return nil, assetforge.ErrImageUndecodable
		}

		return nil, errors.New("the reference image exceeds the transport bound")
	}

	file, _, err := r.FormFile("image")
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			return nil, assetforge.ErrImageUndecodable
		}

		return nil, errors.New("the reference image could not be read")
	}

	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, maxAssetImageBytes+1))
	if err != nil {
		return nil, errors.New("the reference image could not be read")
	}

	if int64(len(data)) > maxAssetImageBytes {
		return nil, assetforge.ErrImageTooLarge
	}

	return data, nil
}

// handleAssetsImage ingests the operator's reference picture: the core
// extracts the dominant palette (deterministic grounding) and answers with
// the read. The picture bytes are NOT retained beyond this call.
func (s *Server) handleAssetsImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errMethodNotAllowed())
		return
	}

	data, err := s.assetImageBytes(r)
	if err != nil {
		writeErr(w, assetErrStatus(err), err)
		return
	}

	info, err := assetforge.ExtractPalette(data)
	if err != nil {
		writeErr(w, assetErrStatus(err), err)
		return
	}

	s.assets.SetImageReference(info)
	writeJSON(w, info)
}

// handleAssetsImageClear forgets the reference grounding.
func (s *Server) handleAssetsImageClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errMethodNotAllowed())
		return
	}

	s.assets.SetImageReference(nil)
	writeJSON(w, map[string]bool{"cleared": true})
}

// handleAssetsJob observes one generation.
func (s *Server) handleAssetsJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errMethodNotAllowed())
		return
	}

	id := strings.TrimPrefix(r.URL.Path, "/api/assets/job/")
	if id == "" {
		writeErr(w, http.StatusBadRequest, errors.New("the job id is required"))
		return
	}

	job, ok := s.assets.Job(id)
	if !ok {
		writeErr(w, http.StatusNotFound, assetforge.ErrJobNotFound)
		return
	}

	writeJSON(w, job)
}

// handleAssetsHistory lists the tracked generations (bounded store).
func (s *Server) handleAssetsHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errMethodNotAllowed())
		return
	}

	writeJSON(w, map[string]any{"jobs": s.assets.History()})
}

// handleAssetsExport streams one finished job's zip bundle.
func (s *Server) handleAssetsExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errMethodNotAllowed())
		return
	}

	id := strings.TrimPrefix(r.URL.Path, "/api/assets/export/")
	if id == "" {
		writeErr(w, http.StatusBadRequest, errors.New("the job id is required"))
		return
	}

	name, data, err := s.assets.Export(id)
	if err != nil {
		writeErr(w, assetErrStatus(err), err)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// handleAssetsEngine reports which grounding/engine posture the surface
// currently serves (engine wired? reference picture set?) — the honest
// empty state, never a fake capability claim.
func (s *Server) handleAssetsEngine(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errMethodNotAllowed())
		return
	}

	wired := false

	if s.assets != nil {
		wired = s.assets.EngineWired()
	}

	ref := s.assets.ImageReference()

	answer := map[string]any{
		"engineWired":     wired,
		"referenceSet":    ref != nil,
		"kinds":           assetforgeKinds(),
		"maxPromptBytes":  assetforge.MaxPromptBytes,
		"maxImageBytes":   assetforge.MaxImageBytes,
		"maxFiles":        assetforge.MaxFilesPerResult,
		"generationLimit": assetforge.GenerationTimeout.String(),
	}

	if ref != nil {
		answer["reference"] = ref
	}

	writeJSON(w, answer)
}

// assetErrStatus maps typed assetforge failures to transport statuses.
func assetErrStatus(err error) int {
	switch {
	case errors.Is(err, assetforge.ErrNoEngine):
		return http.StatusServiceUnavailable
	case errors.Is(err, assetforge.ErrJobNotFound):
		return http.StatusNotFound
	case errors.Is(err, assetforge.ErrImageTooLarge),
		errors.Is(err, assetforge.ErrImageUndecodable),
		errors.Is(err, assetforge.ErrEmptyPrompt),
		errors.Is(err, assetforge.ErrPromptTooLarge),
		errors.Is(err, assetforge.ErrInvalidKind):
		return http.StatusBadRequest
	default:
		return http.StatusUnprocessableEntity // model-output and engine failures stay 422, never 500
	}
}

func assetforgeKinds() []string {
	kinds := assetforge.Kinds()
	out := make([]string, 0, len(kinds))

	for _, k := range kinds {
		out = append(out, string(k))
	}

	return out
}
