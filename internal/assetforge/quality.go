package assetforge

import (
	"errors"
	"fmt"
	"strings"
)

// quality.go — the AUTOMATIC LOW-QUALITY GATE (run 46208038529 work
// order: "improve the standard of the assets by removing low quality
// assets automatically").
//
// Every validated result passes this structural quality review AFTER the
// safety/bounds pipeline and BEFORE it can enter the history or an
// export bundle. The gate is fail-closed: a result that fails the review
// is REJECTED (typed ErrLowQuality), never silently rewritten and never
// handed to the operator with a warning sticker. The heuristics are
// deterministic, cheap and documented — they catch the classic model
// failure shapes (stub files, viewBox-less marks, style-less markup,
// console-only scripts) without pretending to be an aesthetic judge.

// ErrLowQuality is the typed rejection of the automatic quality gate.
var ErrLowQuality = errors.New("assetforge: the result was rejected by the automatic quality review")

// Quality thresholds — constants, never magic numbers inline.
const (
	// MinSVGDrawingScore: an SVG mark must carry this much DRAWING substance
	// — non-path drawing elements (circle/rect/polygon/...) plus the draw
	// commands inside path `d` attributes (M/L/C/Q/A/H/V/Z). One weight
	// unit per element or command; a stub (`<path d="M0 0"/>`, a bare
	// `<rect/>`) scores below the floor, while a single-path pentagram
	// (one element, ~11 commands) clears it comfortably.
	MinSVGDrawingScore = 3

	// MinHTMLTags: a UI kit demo page must carry at least this many
	// element tags — a bare <html><body></body></html> shell is not a
	// kit demo.
	MinHTMLTags = 8

	// MinJSLines: an ES module must carry at least this many non-empty,
	// non-comment lines — a console.log stub is not a component.
	MinJSLines = 6

	// MinCSSRules: a stylesheet must define at least this many rules —
	// one `body {}` stub fails the kit standard.
	MinCSSRules = 4
)

// ReviewQuality runs the automatic low-quality gate over a parsed
// result. It returns nil when the result meets the shipped standard and
// a typed ErrLowQuality wrap naming the first failing criterion
// otherwise. Deterministic by construction (pure string/structure
// inspection, no randomness, no I/O).
func ReviewQuality(res *ModelResult) error {
	if res == nil || len(res.Files) == 0 {
		return fmt.Errorf("%w: the result carries no files", ErrLowQuality)
	}

	name := SanitizeName(res.Name)
	if name == "" || name == "sheytan-asset" {
		// SanitizeName collapses a garbage name to the fallback — a
		// result whose name sanitizes to NOTHING is a stub result.
		if strings.TrimSpace(res.Name) == "" || strings.Trim(nameSanitizer.ReplaceAllString(strings.ToLower(res.Name), "-"), "-") == "" {
			return fmt.Errorf("%w: the result name is empty or unusable", ErrLowQuality)
		}
	}

	for _, f := range res.Files {
		switch {
		case strings.HasSuffix(f.Path, ".svg"):
			if err := qualitySVG(f.Content); err != nil {
				return fmt.Errorf("%w: %s: %v", ErrLowQuality, f.Path, err)
			}
		case strings.HasSuffix(f.Path, ".html"):
			if err := qualityHTML(f.Content); err != nil {
				return fmt.Errorf("%w: %s: %v", ErrLowQuality, f.Path, err)
			}
		case strings.HasSuffix(f.Path, ".css"):
			if err := qualityCSS(f.Content); err != nil {
				return fmt.Errorf("%w: %s: %v", ErrLowQuality, f.Path, err)
			}
		case strings.HasSuffix(f.Path, ".js"):
			if err := qualityJS(f.Content); err != nil {
				return fmt.Errorf("%w: %s: %v", ErrLowQuality, f.Path, err)
			}
		case strings.HasSuffix(f.Path, ".json"):
			// scene.json / motion.json: already structurally validated by
			// their spec parsers; nothing extra to judge here.
		}
	}

	return nil
}

// qualitySVG checks the mark standard: explicit canvas + real drawing.
func qualitySVG(content string) error {
	lower := strings.ToLower(content)
	if !strings.Contains(lower, "viewbox") {
		return fmt.Errorf("%w: the SVG has no viewBox — it cannot scale losslessly", ErrLowQuality)
	}

	score := 0
	for _, el := range []string{"<circle", "<rect", "<ellipse", "<polygon", "<polyline", "<line", "<g", "<use", "<text"} {
		score += strings.Count(lower, el)
	}

	// Draw commands inside every path's `d` attribute (a single path can
	// legitimately carry a whole mark — the pentagram-badge shape is one
	// path with ~11 commands). Splitting on `d="` leaves each segment
	// STARTING at the value; the body runs to the closing quote. The
	// FIRST segment (before any `d="`) is attribute soup and is skipped;
	// inside a value, a command letter counts only at a COMMAND position
	// (start, or preceded by a separator/digit) — ordinary words like
	// "xmlns" carry the same letters and must never count.
	for i, seg := range strings.Split(lower, `d="`) {
		if i == 0 {
			continue
		}

		body := seg
		if idx := strings.IndexByte(seg, '"'); idx >= 0 {
			body = seg[:idx]
		}

		score += svgCommandCount(body)
	}

	if score < MinSVGDrawingScore {
		return fmt.Errorf("%w: the SVG carries a drawing score of %d, want at least %d — a one-command stub is not a deliverable mark", ErrLowQuality, score, MinSVGDrawingScore)
	}

	return nil
}

// svgCommandCount counts SVG path commands inside a `d` value. A letter
// counts only at a command position: index 0, or right after a space,
// comma, digit, sign or close-paren — the positions the path grammar
// puts commands at. Letters inside unbroken words never count.
func svgCommandCount(body string) int {
	count := 0
	prev := rune(';')
	first := true

	for _, r := range body {
		if strings.ContainsRune("mlhvcsqtaMLHVCSQTA", r) {
			switch prev {
			case ' ', ',', '.', '-', ')', ';':
				count++
			default:
				if first {
					count++
				}
			}
		}

		prev = r
		first = false
	}

	return count
}

// qualityHTML checks the demo-page standard: real structure + styling.
func qualityHTML(content string) error {
	lower := strings.ToLower(content)

	tags := 0
	for _, c := range content {
		if c == '<' {
			tags++
		}
	}

	if tags < MinHTMLTags {
		return fmt.Errorf("%w: the HTML carries %d tags, want at least %d — a bare shell is not a kit demo", ErrLowQuality, tags, MinHTMLTags)
	}

	if !strings.Contains(lower, "<style") && !strings.Contains(lower, "stylesheet") && !strings.Contains(lower, "<link") {
		return fmt.Errorf("%w: the HTML has no styling — a self-contained kit demo must carry its CSS", ErrLowQuality)
	}

	return nil
}

// qualityCSS checks the stylesheet standard: a real rule set.
func qualityCSS(content string) error {
	rules := strings.Count(content, "{")
	if rules < MinCSSRules {
		return fmt.Errorf("%w: the stylesheet defines %d rules, want at least %d — a one-rule stub is not a kit stylesheet", ErrLowQuality, rules, MinCSSRules)
	}

	return nil
}

// qualityJS checks the module standard: meaningful, commented code.
func qualityJS(content string) error {
	lines := 0

	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
			continue
		}

		lines++
	}

	if lines < MinJSLines {
		return fmt.Errorf("%w: the module carries %d code lines, want at least %d — a console stub is not a component", ErrLowQuality, lines, MinJSLines)
	}

	return nil
}
