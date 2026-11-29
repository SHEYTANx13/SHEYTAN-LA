package assetforge

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"
)

// --- brief / prompt -----------------------------------------------------

func TestBriefValidation(t *testing.T) {
	if err := (Brief{Kind: KindSVGIcon, Prompt: "x"}).validate(); err != nil {
		t.Fatalf("valid brief rejected: %v", err)
	}

	if err := (Brief{Kind: "nonsense", Prompt: "x"}).validate(); err == nil || !errors.Is(err, ErrInvalidKind) {
		t.Fatalf("unknown kind must be ErrInvalidKind, got %v", err)
	}

	if err := (Brief{Kind: KindSVGIcon, Prompt: "   "}).validate(); err == nil || !errors.Is(err, ErrEmptyPrompt) {
		t.Fatalf("empty prompt must be ErrEmptyPrompt, got %v", err)
	}

	if err := (Brief{Kind: KindSVGIcon, Prompt: strings.Repeat("x", MaxPromptBytes+1)}).validate(); err == nil {
		t.Fatal("oversized prompt must be rejected")
	}
}

func TestBuildPromptPinsTheEnvelope(t *testing.T) {
	p := buildPrompt(Brief{Kind: KindSVGIcon, Prompt: "a pentagram badge", Palette: []string{"#FF0000", "#220000"}})

	for _, want := range []string{`"files"`, `"name"`, `"kind"`, "svg-icon", "#FF0000", "a pentagram badge", "SHEYTAN"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt is missing %q", want)
		}
	}

	scene := buildPrompt(Brief{Kind: KindThreeScene, Prompt: "a demonic gate"})
	for _, want := range []string{"scene.json", "torusKnot", "Do NOT write renderer code"} {
		if !strings.Contains(scene, want) {
			t.Errorf("scene prompt is missing %q", want)
		}
	}
}

// --- parse ---------------------------------------------------------------

const validSVG = `<?xml version="1.0"?>
<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64"><path d="M32 2 L40 26 H62 L44 40 L50 62 L32 48 L14 62 L20 40 L2 26 H24 Z" fill="#c0182c"/></svg>`

func svgEnvelope(content string) string {
	return `{"name":"pentagram-badge","kind":"svg-icon","notes":"n","files":[{"path":"pentagram.svg","content":` + jsonQuote(content) + `}]}`
}

func jsonQuote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}

	return string(b)
}

func TestParseModelResultAcceptsCleanSVG(t *testing.T) {
	res, err := ParseModelResult([]byte(svgEnvelope(validSVG)), KindSVGIcon)
	if err != nil {
		t.Fatalf("clean svg rejected: %v", err)
	}

	if res.Name != "pentagram-badge" || res.Kind != KindSVGIcon || len(res.Files) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestParseModelResultRejectsHostileSVG(t *testing.T) {
	cases := map[string]string{
		"script":      `<svg xmlns="x" width="1" height="1"><script>alert(1)</script></svg>`,
		"onload":      `<svg xmlns="x" width="1" height="1" onload="alert(1)"><path d="M0 0"/></svg>`,
		"external":    `<svg xmlns="x" width="1" height="1"><image href="https://evil.example/x.png"/></svg>`,
		"javascript":  `<svg xmlns="x" width="1" height="1"><a href="javascript:alert(1)"><path d="M0 0"/></a></svg>`,
		"foreign":     `<svg xmlns="x" width="1" height="1"><foreignObject><body><p>x</p></body></foreignObject></svg>`,
		"notsvg":      `<html><body>x</body></html>`,
		"unbalanced":  `<svg xmlns="x" width="1" height="1"><path d="M0 0"/></svg><svg></svg>`,
		"styleimport": `<svg xmlns="x" width="1" height="1"><style>@import url("https://evil.example/x.css");</style><path d="M0 0"/></svg>`,
		"styleurl":    `<svg xmlns="x" width="1" height="1"><style>rect { fill: url(https://evil.example/x.png); }</style><rect width="1" height="1"/></svg>`,
	}

	for name, svg := range cases {
		if _, err := ParseModelResult([]byte(svgEnvelope(svg)), KindSVGIcon); err == nil {
			t.Errorf("%s: hostile SVG accepted", name)
		}
	}
}

func TestParseModelResultRejectsBadShapes(t *testing.T) {
	_, err := ParseModelResult([]byte(`prose {"name":"x","kind":"svg-icon","files":[]}`), KindSVGIcon)
	if err == nil {
		t.Fatal("trailing prose must be rejected")
	}

	_, err = ParseModelResult([]byte(`{"name":"x","kind":"svg-icon","files":[{"path":"/etc/passwd","content":"x"}],"extra":1}`), KindSVGIcon)
	if err == nil {
		t.Fatal("absolute path + unknown field must be rejected")
	}

	_, err = ParseModelResult([]byte(`{"name":"x","kind":"svg-icon","files":[{"path":"../../etc/passwd","content":"x"}]}`), KindSVGIcon)
	if err == nil {
		t.Fatal("traversal path must be rejected")
	}

	_, err = ParseModelResult([]byte(`{"name":"x","kind":"svg-icon","files":[{"path":"a.txt","content":"x"}]}`), KindSVGIcon)
	if err == nil {
		t.Fatal("wrong extension must be rejected")
	}

	_, err = ParseModelResult([]byte(`{"name":"x","kind":"ui-kit","notes":"n","files":[{"path":"k.html","content":"<b>x</b>"}]}`), KindSVGIcon)
	if err == nil {
		t.Fatal("kind mismatch must be rejected")
	}

	_, err = ParseModelResult([]byte(`{"name":"x","kind":"svg-icon","files":[]}`), KindSVGIcon)
	if err == nil {
		t.Fatal("empty files must be rejected")
	}
}

// --- scene ---------------------------------------------------------------

const validScene = `{"camera":{"fov":50,"position":[4,3,6]},"background":"#10141C","objects":[{"type":"torusKnot","position":[0,1,0],"material":{"color":"#C0182C","metalness":0.4,"roughness":0.3}}],"lights":[{"type":"ambient","color":"#ffffff","intensity":0.6},{"type":"point","position":[4,6,4],"color":"#ff5533","intensity":2}]}`

func TestParseSceneSpecAndComposer(t *testing.T) {
	spec, err := ParseSceneSpec([]byte(validScene))
	if err != nil {
		t.Fatalf("valid scene rejected: %v", err)
	}

	module := ComposeThreeModule(spec)
	for _, want := range []string{
		`import * as THREE from "three"`,
		"TorusKnotGeometry",
		"MeshStandardMaterial",
		`color: "#c0182c"`,
		"export function buildScene()",
		"export const spec =",
	} {
		if !strings.Contains(module, want) {
			t.Errorf("composed module is missing %q", want)
		}
	}

	if strings.Contains(module, "eval(") || strings.Contains(module, "new Function") {
		t.Error("the composer must never emit dynamic evaluation")
	}

	again := ComposeThreeModule(mustScene(t, validScene))
	if again != module {
		t.Error("the composer must be deterministic for the same spec")
	}
}

func TestParseSceneSpecRejectsBadSpecs(t *testing.T) {
	_, err := ParseSceneSpec([]byte(`{"objects":[{"type":"script","material":{"color":"#fff"}}]}`))
	if err == nil {
		t.Fatal("non-allowlisted geometry must be rejected")
	}

	_, err = ParseSceneSpec([]byte(`{"objects":[{"type":"box","material":{"color":"#fff"},"position":[99,0,0]}]}`))
	if err == nil {
		t.Fatal("out-of-range position must be rejected")
	}

	_, err = ParseSceneSpec([]byte(`{"objects":[]}`))
	if err == nil {
		t.Fatal("empty scene must be rejected")
	}

	_, err = ParseSceneSpec([]byte(`{"objects":[{"type":"box","material":{"color":"red"}}]}`))
	if err == nil {
		t.Fatal("non-hex color must be rejected")
	}

	_, err = ParseSceneSpec([]byte(`{"objects":[{"type":"box","material":{"color":"#fff"}}],"camera":{"fov":999}}`))
	if err == nil {
		t.Fatal("absurd fov must be rejected")
	}
}

func mustScene(t *testing.T, raw string) *SceneSpec {
	t.Helper()

	spec, err := ParseSceneSpec([]byte(raw))
	if err != nil {
		t.Fatalf("scene setup: %v", err)
	}

	return spec
}

// --- palette -------------------------------------------------------------

func solidPNG(t *testing.T, c color.RGBA, w, h int) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, w, h))

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}

	return buf.Bytes()
}

func TestExtractPaletteDeterministic(t *testing.T) {
	raw := solidPNG(t, color.RGBA{R: 0xC0, G: 0x18, B: 0x2C, A: 255}, 48, 48)

	info, err := ExtractPalette(raw)
	if err != nil {
		t.Fatalf("palette extraction failed: %v", err)
	}

	if info.Width != 48 || info.Height != 48 {
		t.Fatalf("dimensions wrong: %+v", info)
	}

	if len(info.Palette) == 0 || info.Dominant != info.Palette[0] {
		t.Fatalf("palette shape wrong: %+v", info)
	}

	// The solid color bucket: high nibbles C0/18/2C + center lift 0x08.
	if info.Dominant != "#C81828" {
		t.Fatalf("dominant = %q, want #C81828", info.Dominant)
	}

	again, err := ExtractPalette(raw)
	if err != nil || again.Dominant != info.Dominant {
		t.Fatalf("extraction must be deterministic: %v %+v", err, again)
	}

	if _, err := ExtractPalette([]byte("not an image")); err == nil {
		t.Fatal("undecodable input must be rejected")
	}

	if _, err := ExtractPalette(bytes.Repeat([]byte{0x00}, MaxImageBytes+1)); err != ErrImageTooLarge {
		t.Fatalf("oversized image must be ErrImageTooLarge, got %v", err)
	}
}

// --- export --------------------------------------------------------------

func TestBundleShipsLicenseTagAndZip(t *testing.T) {
	res, err := ParseModelResult([]byte(svgEnvelope(validSVG)), KindSVGIcon)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	data, err := Bundle(res, time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("bundle failed: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip unreadable: %v", err)
	}

	want := map[string]bool{
		"pentagram-badge/pentagram.svg":       true,
		"pentagram-badge/manifest.json":       true,
		"pentagram-badge/README.md":           true,
		"pentagram-badge/LICENSE-SHEYTAN.txt": true,
	}

	found := map[string]bool{}
	for _, f := range zr.File {
		found[f.Name] = true
	}

	for name := range want {
		if !found[name] {
			t.Errorf("zip is missing %q (have %v)", name, found)
		}
	}

	svgEntry := "pentagram-badge/pentagram.svg"
	for _, f := range zr.File {
		if f.Name == svgEntry {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open svg: %v", err)
			}

			var buf bytes.Buffer
			_, _ = buf.ReadFrom(rc)
			_ = rc.Close()

			if !strings.Contains(buf.String(), "SHEYTAN") || !strings.Contains(buf.String(), "Proprietary") {
				t.Error("the exported SVG must carry the SHEYTAN license header and tag")
			}
		}
	}

	if SanitizeName("A/B: C++ Ünïcode!!") != "a-b-c-n-code" {
		t.Fatalf("SanitizeName = %q", SanitizeName("A/B: C++ Ünïcode!!"))
	}

	if SanitizeName("///") != "sheytan-asset" {
		t.Fatalf("SanitizeName empty fallback = %q", SanitizeName("///"))
	}
}

func TestBundleComposesSceneModule(t *testing.T) {
	res := &ModelResult{
		Name: "Demonic Gate",
		Kind: KindThreeScene,
		Files: []OutFile{
			{Path: "scene.json", Language: "json", Content: validScene},
			{Path: "scene.js", Language: "javascript", Content: "the model's answer is REPLACED"},
		},
		Scene: mustScene(t, validScene),
	}

	data, err := Bundle(res, time.Now())
	if err != nil {
		t.Fatalf("bundle failed: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip unreadable: %v", err)
	}

	for _, f := range zr.File {
		if f.Name != "demonic-gate/scene.js" {
			continue
		}

		rc, _ := f.Open()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(rc)
		_ = rc.Close()

		if strings.Contains(buf.String(), "REPLACED") {
			t.Error("the composed module must replace the model-authored scene.js")
		}

		if !strings.Contains(buf.String(), "import * as THREE") {
			t.Error("the composed module must be the Go-composed three.js module")
		}

		return
	}

	t.Fatal("the composed scene.js entry is missing")
}
