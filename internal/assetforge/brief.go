// Package assetforge is the SHEYTAN-LA GUI Asset Creator: the core-owned
// service that turns a natural-language brief — optionally grounded in a
// reference picture — into reviewable, exportable web assets for apps and
// websites (SVG marks, UI kits, web components and three.js 3D scenes).
//
// Authority contract (the same posture as every core package): the model
// proposes, assetforge validates. Model output is NEVER trusted:
//
//   - the model answers in ONE strict JSON envelope (parse.go);
//   - every file path is re-validated against a per-kind extension
//     allowlist, traversal-proof path rules and hard size bounds;
//   - SVG payloads are reviewed fail-closed (svg.go): scripts, event
//     handler attributes and external references are REJECTED, not
//     silently rewritten;
//   - 3D scenes are a validated SPEC (scene.go), never executable model
//     code — the three.js module the preview renders and the module the
//     export ships are COMPOSED by Go from the validated spec;
//   - the export bundle (export.go) is written by Go, carries the SHEYTAN
//     license header and tag on every human-readable file, and is packed
//     as one .zip for multi-file results.
//
// The picture path is honest by construction: the reference image is
// decoded in Go, its dominant palette is extracted (palette.go) and the
// palette rides in the prompt as the grounding signal. When the selected
// engine exposes vision (the llm.Message Images path converts attachments
// into image_url parts for the current turn), the image itself is attached
// as well; the result records which grounding modes were actually used so
// the UI never implies a capability that did not run.
//
// The frontend surface is internal/webshell assets (view id "assetforge");
// the API surface is the /api/assets/* routes (internal/api/assets.go).
// Presentation never owns validation, storage or export — that is this
// package.
package assetforge

import (
	"errors"
	"fmt"
	"strings"
)

// Kind is the asset family a brief asks for. The spelling is the stable
// wire form shared with the web shell.
type Kind string

// The asset families of the GUI Asset Creator.
const (
	// KindSVGIcon: a standalone SVG mark (icon, logo, sigil, badge) —
	// reviewed by svg.go, exported as .svg and 4K-rasterizable in the
	// shell preview.
	KindSVGIcon Kind = "svg-icon"

	// KindUIKit: a UI/UX kit (buttons, forms, cards, loaders) delivered
	// as HTML/CSS (+ .svg where needed) — the designated UI/UX section.
	KindUIKit Kind = "ui-kit"

	// KindWebComponent: a drop-in web component or code asset
	// (vanilla ES module + optional styles) for the user's project.
	KindWebComponent Kind = "web-component"

	// KindThreeScene: a three.js 3D scene delivered as a validated spec
	// plus a Go-composed ES module (never model-authored code).
	KindThreeScene Kind = "three-scene"

	// KindMotionLoop: a code-only looping animation — the model authors
	// a validated MOTION SPEC (shapes, colors, periodic primitives) and
	// Go composes every frame; the export ships a seamlessly looping
	// animated GIF (run 46208038529 work order: video by only codes,
	// .gif export, perfect looping, multi-asset mixing).
	KindMotionLoop Kind = "motion-loop"
)

// Kinds returns the ordered, UI-stable list of asset families.
func Kinds() []Kind {
	return []Kind{KindSVGIcon, KindUIKit, KindWebComponent, KindThreeScene, KindMotionLoop}
}

// Valid reports whether k is a known asset family.
func (k Kind) Valid() bool {
	for _, known := range Kinds() {
		if k == known {
			return true
		}
	}

	return false
}

// extensions is the per-kind export allowlist (parse.go enforces it).
var extensions = map[Kind]map[string]bool{
	KindSVGIcon:      {".svg": true},
	KindUIKit:        {".html": true, ".css": true, ".js": true, ".svg": true},
	KindWebComponent: {".js": true, ".css": true, ".html": true, ".svg": true},
	KindThreeScene:   {".js": true, ".json": true},
	KindMotionLoop:   {".json": true},
}

// extensionsFor returns the allowlist of k (kind must already be Valid).
func extensionsFor(k Kind) map[string]bool {
	return extensions[k]
}

// Hard bounds of the GUI Asset Creator (every one enforced in parse.go
// and export.go — the model never chooses its own limits).
const (
	MaxPromptBytes    = 8000    // the user's brief
	MaxFilesPerResult = 8       // files per generation
	MaxFileBytes      = 262144  // 256 KiB per file
	MaxTotalBytes     = 524288  // 512 KiB per result
	MaxImageBytes     = 8 << 20 // 8 MiB reference image
	MaxNameRunes      = 80      // result display name
	MaxNotesRunes     = 2000    // model's usage notes
	MaxPalette        = 8       // grounding palette entries
	MaxSceneObjects   = 24      // 3D spec objects
	MaxSceneLights    = 6       // 3D spec lights
)

// Typed failures of the validation pipeline (the API surfaces them
// verbatim — actionable, never a bare 500).
var (
	ErrEmptyPrompt      = errors.New("assetforge: the brief is empty — describe the asset you need")
	ErrPromptTooLarge   = errors.New("assetforge: the brief exceeds the 8000 byte limit")
	ErrInvalidKind      = errors.New("assetforge: unknown asset kind")
	ErrImageTooLarge    = errors.New("assetforge: the reference image exceeds the 8 MiB limit")
	ErrImageUndecodable = errors.New("assetforge: the reference image could not be decoded (PNG or JPEG only)")
	ErrBadOutput        = errors.New("assetforge: the model output did not follow the asset envelope")
	ErrUnsafeSVG        = errors.New("assetforge: the SVG was refused by the safety review")
	ErrBadSceneSpec     = errors.New("assetforge: the 3D scene spec failed validation")
	ErrNoEngine         = errors.New("assetforge: no generation engine is wired in this process")
	ErrEngineNotReady   = errors.New("assetforge: the generation engine is not running (no model selected or the engine is stopped) — select a model and start the engine, then retry")
	ErrEngineFailed     = errors.New("assetforge: the generation engine failed")
	ErrCancelled        = errors.New("assetforge: the generation was cancelled")
	ErrQueueFull        = errors.New("assetforge: the generation queue is full — wait for a running job to finish")
)

// Brief is one validated generation request.
type Brief struct {
	Kind      Kind
	Prompt    string
	Palette   []string // grounding palette (hex, from palette.go) — may be empty
	UseVision bool     // attach the reference image bytes to the model turn
}

// validate enforces the request-side bounds (the API calls this before
// any engine work).
func (b Brief) validate() error {
	if !b.Kind.Valid() {
		return fmt.Errorf("%w: %q", ErrInvalidKind, string(b.Kind))
	}

	trimmed := strings.TrimSpace(b.Prompt)
	if trimmed == "" {
		return ErrEmptyPrompt
	}

	if len(b.Prompt) > MaxPromptBytes {
		return ErrPromptTooLarge
	}

	if len(b.Palette) > MaxPalette {
		return fmt.Errorf("%w: %d palette entries", ErrBadOutput, len(b.Palette))
	}

	return nil
}

// buildPrompt is the ONE deterministic prompt the creator sends to the
// model. It pins the strict JSON envelope, the per-kind expectations and
// the SHEYTAN identity, and carries the grounding palette when present.
// Pure function — golden-tested.
func buildPrompt(b Brief) string {
	var sb strings.Builder

	sb.WriteString(`You are the SHEYTAN-LA asset engine inside a local-first AI laboratory. `)
	sb.WriteString("Create ONE web asset from the brief below. ")
	sb.WriteString("Answer with ONE JSON object and NOTHING else — no markdown fence, no commentary — exactly this shape:\n")
	sb.WriteString(`{"name": "<short-kebab-name>", "kind": "<kind>", "notes": "<usage notes, <=2000 chars>", "files": [{"path": "<file.ext>", "content": "<full file text>"}]}` + "\n\n")

	switch b.Kind {
	case KindSVGIcon:
		sb.WriteString("kind must be \"svg-icon\". Deliver exactly ONE file: a single standalone SVG (path extension .svg) with an explicit width/height and viewBox. No external references, no scripts.\n")
	case KindUIKit:
		sb.WriteString("kind must be \"ui-kit\". Deliver a self-contained UI/UX kit: one .html demo page plus one .css stylesheet (+ .svg inline marks where needed). Every control must have visible hover, focus-visible, active, disabled, loading and error states. Touch targets in the kit CSS must be at least 44px on coarse pointers.\n")
	case KindWebComponent:
		sb.WriteString("kind must be \"web-component\". Deliver a vanilla ES module .js (no framework, no build step) plus an optional .css and a small .html usage demo.\n")
	case KindThreeScene:
		sb.WriteString(`kind must be "three-scene". Deliver exactly TWO files: "scene.json" whose content is a JSON spec of this shape — {"camera":{"fov":45,"position":[x,y,z]},"background":"#hex","objects":[{"type":"box|sphere|torus|cone|cylinder|plane|icosahedron|torusKnot","position":[x,y,z],"rotation":[x,y,z],"scale":[x,y,z],"material":{"color":"#hex","metalness":0,"roughness":0,"emissive":"#hex","wireframe":false,"opacity":1}}],"lights":[{"type":"ambient|directional|point","color":"#hex","intensity":1,"position":[x,y,z]}],"ground":false} — and "scene.js" whose content is that same spec JSON literal (and nothing else). Do NOT write renderer code; the laboratory composes the three.js module itself from the validated spec.` + "\n")
	case KindMotionLoop:
		sb.WriteString(`kind must be "motion-loop". Deliver exactly ONE file: "motion.json" whose content is a JSON spec of this shape — {"width":512,"height":512,"fps":15,"frames":30,"background":"#0a0a0a","shapes":[{"shape":"circle|ring|square|triangle|star|pentagram","color":"#hex","motion":"rotate|orbit|pulse|oscillate","size":0.3,"speed":1.0,"phase":0.0,"envelope":"filled|outline"}]} — bounds: canvas edges 64..512 px, fps 5..30, frames 8..96, 1..12 shapes, size 0.05..0.95, speed 0.25..4, phase 0..6.283. The laboratory composes every frame itself and ships a seamlessly looping GIF; do NOT write renderer code.` + "\n")
	}

	if len(b.Palette) > 0 {
		sb.WriteString("\nThe asset is grounded in this extracted palette from the operator's reference picture (use these colors as the core scheme): " + strings.Join(b.Palette, ", ") + ".\n")
	}

	if b.UseVision {
		sb.WriteString("An image is attached to this turn — treat it as the visual reference and reconcile it with the palette.\n")
	}

	sb.WriteString("\nBrief: " + strings.TrimSpace(b.Prompt) + "\n")
	sb.WriteString("Quality bar: production-grade, self-contained, no placeholder text, no external network references, comment the entry points. The result is published under the SHEYTAN license and must be immediately usable by a web or app developer.\n")

	return sb.String()
}
