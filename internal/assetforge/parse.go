package assetforge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// OutFile is one validated file of a model result.
type OutFile struct {
	Path     string `json:"path"`
	Language string `json:"language,omitempty"`
	Content  string `json:"content"`
}

// ModelResult is the validated, bounds-checked result of one generation.
type ModelResult struct {
	Name    string      `json:"name"`
	Kind    Kind        `json:"kind"`
	Notes   string      `json:"notes,omitempty"`
	Files   []OutFile   `json:"files"`
	Scene   *SceneSpec  `json:"scene,omitempty"`  // set for KindThreeScene
	Motion  *MotionSpec `json:"motion,omitempty"` // set for KindMotionLoop
	Palette []string    `json:"palette,omitempty"`
}

// modelEnvelope is the wire shape the model is required to answer with.
// Unknown fields are REJECTED (strict decoding — a chatty model wrapper
// that adds prose keys fails loudly instead of smuggling content in).
type modelEnvelope struct {
	Name  string    `json:"name"`
	Kind  string    `json:"kind"`
	Notes string    `json:"notes"`
	Files []OutFile `json:"files"`
}

// ParseModelResult turns the raw model completion into a ModelResult.
// Every rule here is fail-closed: bounds, path shapes, per-kind extension
// allowlists and JSON sanity. The returned error always wraps a typed
// ErrBadOutput reason.
func ParseModelResult(raw []byte, kind Kind) (*ModelResult, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	var env modelEnvelope
	if err := dec.Decode(&env); err != nil {
		return nil, fmt.Errorf("%w: JSON envelope: %v", ErrBadOutput, err)
	}

	// The decoder must have consumed the WHOLE payload: trailing prose
	// after the JSON object (a common model failure) is a rejection, not
	// a truncation.
	if dec.More() {
		return nil, fmt.Errorf("%w: trailing content after the JSON object", ErrBadOutput)
	}

	if len(env.Name) == 0 || len([]rune(env.Name)) > MaxNameRunes {
		return nil, fmt.Errorf("%w: name must be 1..%d characters", ErrBadOutput, MaxNameRunes)
	}

	if Kind(env.Kind) != kind {
		return nil, fmt.Errorf("%w: answered kind %q, brief asked for %q", ErrBadOutput, env.Kind, string(kind))
	}

	if len([]rune(env.Notes)) > MaxNotesRunes {
		return nil, fmt.Errorf("%w: notes exceed %d characters", ErrBadOutput, MaxNotesRunes)
	}

	if len(env.Files) == 0 {
		return nil, fmt.Errorf("%w: no files", ErrBadOutput)
	}

	if len(env.Files) > MaxFilesPerResult {
		return nil, fmt.Errorf("%w: %d files exceeds the %d file bound", ErrBadOutput, len(env.Files), MaxFilesPerResult)
	}

	allowed := extensionsFor(kind)
	seen := map[string]bool{}
	total := 0

	files := make([]OutFile, 0, len(env.Files))
	for i, f := range env.Files {
		clean, err := safeAssetPath(f.Path, allowed)
		if err != nil {
			return nil, err
		}

		if seen[clean] {
			return nil, fmt.Errorf("%w: duplicate file path %q", ErrBadOutput, clean)
		}

		seen[clean] = true

		if int64(len(f.Content)) > MaxFileBytes {
			return nil, fmt.Errorf("%w: file %q exceeds the %d byte bound", ErrBadOutput, clean, MaxFileBytes)
		}

		total += len(f.Content)
		if total > MaxTotalBytes {
			return nil, fmt.Errorf("%w: total payload exceeds the %d byte bound", ErrBadOutput, MaxTotalBytes)
		}

		if strings.TrimSpace(f.Content) == "" {
			return nil, fmt.Errorf("%w: file %q is empty", ErrBadOutput, clean)
		}

		files = append(files, OutFile{Path: clean, Language: strings.TrimSpace(f.Language), Content: f.Content})
		_ = i
	}

	res := &ModelResult{Name: env.Name, Kind: kind, Notes: env.Notes, Files: files, Palette: []string{}}

	// Per-family structural review.
	for _, f := range files {
		switch {
		case strings.HasSuffix(f.Path, ".svg"):
			if err := ReviewSVG([]byte(f.Content)); err != nil {
				return nil, err
			}
		}
	}

	if kind == KindThreeScene {
		var specRaw []byte
		for _, f := range files {
			if f.Path == "scene.json" {
				specRaw = []byte(f.Content)

				break
			}
		}

		if specRaw == nil {
			return nil, fmt.Errorf("%w: a three-scene result must carry scene.json", ErrBadOutput)
		}

		spec, err := ParseSceneSpec(specRaw)
		if err != nil {
			return nil, err
		}

		res.Scene = spec
	}

	if kind == KindMotionLoop {
		var specRaw []byte
		for _, f := range files {
			if f.Path == "motion.json" {
				specRaw = []byte(f.Content)

				break
			}
		}

		if specRaw == nil {
			return nil, fmt.Errorf("%w: a motion-loop result must carry motion.json", ErrBadOutput)
		}

		spec, err := ParseMotionSpec(specRaw)
		if err != nil {
			return nil, err
		}

		res.Motion = spec
	}

	// The AUTOMATIC LOW-QUALITY GATE (run 46208038529 work order): every
	// result must clear the structural quality review BEFORE it can enter
	// the history or an export — low-quality output is rejected here,
	// never shown with a warning sticker.
	if err := ReviewQuality(res); err != nil {
		return nil, err
	}

	return res, nil
}

// ValidateEditedFiles re-validates operator-edited files through the
// exact same file pipeline the model output passes (paths, extension
// allowlist, bounds, non-empty, per-file safety review). It is the
// live-editing path's entry to the core — the presentation never
// validates, the core owns every refusal.
func ValidateEditedFiles(files []OutFile, kind Kind) ([]OutFile, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: no files", ErrBadOutput)
	}

	if len(files) > MaxFilesPerResult {
		return nil, fmt.Errorf("%w: %d files exceeds the %d file bound", ErrBadOutput, len(files), MaxFilesPerResult)
	}

	allowed := extensionsFor(kind)
	seen := map[string]bool{}
	total := 0

	out := make([]OutFile, 0, len(files))
	for _, f := range files {
		clean, err := safeAssetPath(f.Path, allowed)
		if err != nil {
			return nil, err
		}

		if seen[clean] {
			return nil, fmt.Errorf("%w: duplicate file path %q", ErrBadOutput, clean)
		}

		seen[clean] = true

		if int64(len(f.Content)) > MaxFileBytes {
			return nil, fmt.Errorf("%w: file %q exceeds the %d byte bound", ErrBadOutput, clean, MaxFileBytes)
		}

		total += len(f.Content)
		if total > MaxTotalBytes {
			return nil, fmt.Errorf("%w: total payload exceeds the %d byte bound", ErrBadOutput, MaxTotalBytes)
		}

		if strings.TrimSpace(f.Content) == "" {
			return nil, fmt.Errorf("%w: file %q is empty", ErrBadOutput, clean)
		}

		out = append(out, OutFile{Path: clean, Language: strings.TrimSpace(f.Language), Content: f.Content})
	}

	// Per-family structural safety review (same as model output).
	for _, f := range out {
		if strings.HasSuffix(f.Path, ".svg") {
			if err := ReviewSVG([]byte(f.Content)); err != nil {
				return nil, err
			}
		}
	}

	return out, nil
}

// safeAssetPath enforces the traversal-proof path rules and the per-kind
// extension allowlist: bare relative names with at most one directory
// level, no absolutes, no Windows separators or drive letters, no dot
// segments, no dotfiles.
func safeAssetPath(p string, allowed map[string]bool) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" || len(p) > 120 {
		return "", fmt.Errorf("%w: file path must be 1..120 characters", ErrBadOutput)
	}

	if strings.ContainsAny(p, "\\\x00") || strings.Contains(p, ":") {
		return "", fmt.Errorf("%w: file path %q carries a separator or drive form that is not allowed", ErrBadOutput, p)
	}

	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") {
		return "", fmt.Errorf("%w: file path %q must be relative", ErrBadOutput, p)
	}

	clean := path.Clean(p)
	if clean == "." || strings.HasPrefix(clean, "..") || strings.Contains(clean, "../") {
		return "", fmt.Errorf("%w: file path %q escapes the result root", ErrBadOutput, p)
	}

	for _, seg := range strings.Split(clean, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return "", fmt.Errorf("%w: file path %q has an illegal segment", ErrBadOutput, p)
		}
	}

	if !allowed[path.Ext(clean)] {
		return "", fmt.Errorf("%w: extension of %q is not allowed for this asset kind", ErrBadOutput, clean)
	}

	return clean, nil
}
