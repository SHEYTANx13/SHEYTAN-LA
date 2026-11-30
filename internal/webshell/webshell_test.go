package webshell

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"
)

// The shell assets are the product surface: missing or empty assets are a
// broken build, not a degraded one.
func TestAssetsEmbedded(t *testing.T) {
	for _, name := range []string{"index.html", "app.css", "app.js"} {
		data := MustAsset(name)
		if len(data) < 200 {
			t.Fatalf("asset %q is suspiciously small (%d bytes) — the shell is incomplete", name, len(data))
		}
	}

	if len(AssetNames()) < 3 {
		t.Fatalf("AssetNames() = %v, want at least the three shell assets", AssetNames())
	}
}

// TestRegistryIsTheOneIA pins the web shell's workspace registry to the
// ONE canonical IA. Since 2026-11-29 this package IS the only registry
// (the native mirror shell ui/gogui was removed, docs/retired.md), so the
// ids and the order are pinned here EXACTLY — order is the rail order and
// the Ctrl+number shortcut order. The asset payloads mirror-check their
// side in TestShellAssetContract.
func TestRegistryIsTheOneIA(t *testing.T) {
	wantPrimary := []string{
		"chat", "agent", "workspace", "lab", "automation",
		"system", "mesh", "settings", "studio", "assetforge", "engines",
	}
	wantUtility := []string{
		"history", "models", "tools", "blueprint", "logs",
	}

	gotPrimary := Workspaces()
	if len(gotPrimary) != len(wantPrimary) {
		t.Fatalf("primary registry has %d entries (%v), want %d (%v)", len(gotPrimary), gotPrimary, len(wantPrimary), wantPrimary)
	}

	for i, w := range gotPrimary {
		if w.ID != wantPrimary[i] {
			t.Fatalf("primary registry order diverged at %d: got %q, want %q — ONE IA means ONE order", i, w.ID, wantPrimary[i])
		}

		if w.Kind != KindPrimary {
			t.Fatalf("primary entry %q carries kind %q", w.ID, w.Kind)
		}
	}

	gotUtility := Utilities()
	if len(gotUtility) != len(wantUtility) {
		t.Fatalf("utility registry has %d entries (%v), want %d (%v)", len(gotUtility), gotUtility, len(wantUtility), wantUtility)
	}

	for i, w := range gotUtility {
		if w.ID != wantUtility[i] {
			t.Fatalf("utility registry order diverged at %d: got %q, want %q", i, w.ID, wantUtility[i])
		}

		if w.Kind != KindUtility {
			t.Fatalf("utility entry %q carries kind %q", w.ID, w.Kind)
		}
	}
}

// TestResolveClassBands pins the shared width classification (the same
// 600/900/1280 bands the native shells use, named per the adaptive-shell
// blueprint).
func TestResolveClassBands(t *testing.T) {
	cases := []struct {
		width int
		want  string
	}{
		{0, ClassCompact},
		{320, ClassCompact},
		{599, ClassCompact},
		{600, ClassMedium},
		{899, ClassMedium},
		{900, ClassExpanded},
		{1279, ClassExpanded},
		{1280, ClassWide},
		{2560, ClassWide},
	}

	for _, tc := range cases {
		if got := ResolveClass(tc.width); got != tc.want {
			t.Fatalf("ResolveClass(%d) = %q, want %q", tc.width, got, tc.want)
		}
	}
}

// cssElementFiles is the ONE-per-element cascade the shell ships since
// the run 46050871166 update: app.css is the ENTRY (index.html keeps the
// single /app.css reference; the file carries the ordered @import
// cascade), and every element owns its own file under /css/. The order
// mirrors the cascade contract documented in app.css itself.
var cssElementFiles = []string{
	"css/tokens.css",
	"css/base.css",
	"css/layout.css",
	"css/controls.css",
	"css/rail.css",
	"css/views.css",
	"css/chat.css",
	"css/panels.css",
	"css/loading.css",
	"css/assetforge.css",
	"css/blueprint.css",
	"css/system.css",
	"css/mesh.css",
	"css/studio.css",
	"css/adaptive.css",
	"css/motion.css",
}

// cssBundle assembles the presentation language the shell actually
// serves: the entry plus every per-element file, in cascade order.
func cssBundle(t *testing.T) string {
	t.Helper()

	var b strings.Builder

	b.WriteString(string(MustAsset("app.css")))
	b.WriteString("\n")

	for _, name := range cssElementFiles {
		b.WriteString(string(MustAsset(name)))
		b.WriteString("\n")
	}

	return b.String()
}

// shellModuleJS returns whether any compiled TS-layer asset carries the
// needle (the activation/screen events live in the modules, not app.js).
func shellModuleJS(t *testing.T, needle string) bool {
	t.Helper()
	for _, name := range []string{"js/screen.js", "js/mesh.js", "js/studio.js"} {
		if strings.Contains(string(MustAsset(name)), needle) {
			return true
		}
	}

	return false
}

// TestShellTSBuildManifest pins the TypeScript layer: the committed
// compiled outputs (assets/js/*.js) must EXACTLY match the manifest the
// pinned build (internal/webshell/build.mjs) wrote — source digest and
// output digest both. Editing a src/*.ts file without rebuilding fails
// HERE instead of silently shipping stale assets. Node never runs at
// app runtime or in CI; this gate is pure Go over the embedded bytes.
func TestShellTSBuildManifest(t *testing.T) {
	manifestData := MustAsset("js/ts-build.json")

	var manifest struct {
		Tool      string `json:"tool"`
		Typecheck string `json:"typecheck"`
		Format    string `json:"format"`
		Target    string `json:"target"`
		Files     map[string]struct {
			Source       string `json:"source"`
			SourceSha256 string `json:"sourceSha256"`
			OutputSha256 string `json:"outputSha256"`
		} `json:"files"`
	}
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatalf("ts-build.json is not a valid manifest: %v", err)
	}
	if manifest.Tool == "" || manifest.Typecheck == "" || manifest.Format != "esm" || manifest.Target != "es2021" {
		t.Fatalf("ts-build.json is missing its provenance fields: %+v", manifest)
	}
	if len(manifest.Files) < 3 {
		t.Fatalf("ts-build.json lists %d outputs, want at least screen/mesh/studio", len(manifest.Files))
	}

	for outName, rec := range manifest.Files {
		// The EMBEDDED output must byte-match the pinned digest.
		out := MustAsset(outName)
		sum := sha256.Sum256(out)
		if hex.EncodeToString(sum[:]) != rec.OutputSha256 {
			t.Fatalf("embedded %s does not match the manifest digest — rebuild: node internal/webshell/build.mjs", outName)
		}
		// The source digest must match the CURRENT source file: a
		// src/*.ts edit without a rebuild is a stale shell.
		src, err := os.ReadFile(path.Join("src", path.Base(rec.Source)))
		if err != nil {
			t.Fatalf("source %s unreadable: %v", rec.Source, err)
		}
		sum = sha256.Sum256(src)
		if hex.EncodeToString(sum[:]) != rec.SourceSha256 {
			t.Fatalf("src/%s changed since the last build — rebuild: node internal/webshell/build.mjs", path.Base(rec.Source))
		}
	}

	// The screen module carries the SHARED width bands (the one
	// classification with webshell.ResolveClass — same 600/900/1280).
	screen := string(MustAsset("js/screen.js"))
	for _, band := range []string{"600", "900", "1280", "compact", "medium", "expanded", "wide"} {
		if !strings.Contains(screen, band) {
			t.Fatalf("js/screen.js is missing the shared band/class %q", band)
		}
	}

	// Same-origin discipline extends to the TS layer: no remote origin,
	// no integrity attribute (which would imply a remote fetch), and
	// the studio scene may only import the vendored same-origin module.
	for _, name := range []string{"js/screen.js", "js/mesh.js", "js/studio.js", "js/ts-build.json"} {
		body := string(MustAsset(name))
		for _, remote := range []string{"http://", "https://", "//cdn.", "integrity="} {
			if strings.Contains(body, remote) {
				t.Fatalf("%s references %q — the shell CSP is same-origin only", name, remote)
			}
		}
	}
	studio := string(MustAsset("js/studio.js"))
	if !strings.Contains(studio, `"/vendor/three/three.module.js"`) {
		t.Fatalf("js/studio.js must import the ONE vendored Three.js module at /vendor/three")
	}
	if strings.Contains(studio, `import("three")`) || strings.Contains(studio, `from "three"`) {
		t.Fatalf("js/studio.js must not resolve a bare three specifier (that would bundle a SECOND copy)")
	}
}

// TestShellAssetContract pins the structure the blueprint demands: the
// assets reference each other, the JS carries the whole registry and the
// download-progress polling, the CSS bundle carries the four screen
// classes, the touch floor, momentum scrolling and the reduced-motion
// contract — and NOTHING references a remote origin (the CSP is
// same-origin only).
func TestShellAssetContract(t *testing.T) {
	html := string(MustAsset("index.html"))
	entry := string(MustAsset("app.css"))
	css := cssBundle(t)
	js := string(MustAsset("app.js"))

	if !strings.Contains(html, `href="/app.css"`) || !strings.Contains(html, `src="/app.js"`) {
		t.Fatalf("index.html must reference the shell assets self-origin only")
	}

	// The per-element contract: ONE entry, ONE file per element, no
	// element rules left in the entry itself.
	for _, name := range cssElementFiles {
		if len(MustAsset(name)) < 60 {
			t.Fatalf("per-element stylesheet %q is suspiciously small — the element cascade is incomplete", name)
		}

		if !strings.Contains(entry, "@import url(\""+name+"\")") { // run 46050871166: double-quoted needle (byte-identical to the served bytes)
			t.Fatalf("app.css does not import the per-element file %q in its cascade", name)
		}
	}

	for _, w := range append(Workspaces(), Utilities()...) {
		if !strings.Contains(html, `data-view="`+w.ID+`"`) {
			t.Fatalf("index.html has no %q workspace section", w.ID)
		}

		if !strings.Contains(js, `id: "`+w.ID+`"`) {
			t.Fatalf("app.js registry is missing %q — the JS copy must mirror the ONE registry", w.ID)
		}
	}

	// Run 46342626805 UI update: the TypeScript layer loads as module
	// scripts and the shell publishes view activation to it.
	for _, want := range []string{
		`src="/js/screen.js"`, `src="/js/mesh.js"`, `src="/js/studio.js"`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("index.html is missing the TypeScript layer script %q", want)
		}
	}
	for _, want := range []string{"sheytan:view", "sheytan:screen"} {
		if !strings.Contains(js, want) && !shellModuleJS(t, want) {
			t.Fatalf("neither app.js nor the TS layer carries the %q contract", want)
		}
	}

	for _, want := range []string{UpdateCheckPath, "visibilitychange", "humanBytes", "startPolling", "stopPolling"} {
		if !strings.Contains(js, want) {
			t.Fatalf("app.js is missing the %q contract", want)
		}
	}

	if !strings.Contains(html, "aria-valuemax") {
		t.Fatalf("index.html download bar is missing the progressbar ARIA contract")
	}

	for _, want := range []string{
		"max-width: 599.98px", "600px", "899.98px", "900px", "1279.98px", "1280px",
		"--touch-floor: 44px", "-webkit-overflow-scrolling: touch",
		"overscroll-behavior: contain", "prefers-reduced-motion",
		"env(safe-area-inset-top)",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("the css bundle (entry + per-element files) is missing the %q contract (adaptive classes, touch floor, scroll or motion)", want)
		}
	}

	// The entry must stay an entry: rules for elements live in the
	// per-element files, so the entry carries only comments and imports.
	// The scan tracks /* ... */ comment state so multi-line comment text
	// never trips the rule check.
	inComment := false

	for _, line := range strings.Split(entry, "\n") {
		trimmed := strings.TrimSpace(line)

		if inComment {
			if strings.Contains(trimmed, "*/") {
				inComment = false
			}

			continue
		}

		if trimmed == "" {
			continue
		}

		if strings.HasPrefix(trimmed, "/*") {
			if !strings.Contains(trimmed, "*/") {
				inComment = true
			}

			continue
		}

		if strings.HasPrefix(trimmed, "@import") {
			continue
		}

		t.Fatalf("app.css carries a rule outside the @import cascade (%q) — element rules belong in css/", trimmed)
	}

	// CSP conformance: no remote origin anywhere in the shell assets.
	// Navigation anchors (rel="noopener", target="_blank") are the ONE
	// documented exception: an external link the operator clicks loads
	// NOTHING into the shell — it is a browser navigation, not a remote
	// resource — and the run 46208038529 work order requires the
	// developer's GitHub profile link at the end of the page. Every
	// other occurrence of a remote origin stays a hard failure.
	stripNavigation := func(body string) string {
		re := regexp.MustCompile(`(?is)<a\s[^>]*rel="noopener[^"]*"[^>]*>.*?</a>`)
		return re.ReplaceAllString(body, "")
	}

	for name, body := range map[string]string{"index.html": html, "app.css": entry, "app.js": js} {
		for _, remote := range []string{"http://", "https://", "//cdn.", "integrity="} {
			if strings.Contains(stripNavigation(body), remote) {
				t.Fatalf("%s references %q — the shell CSP is same-origin only (external navigation anchors are the only allowed spelling)", name, remote)
			}
		}
	}

	for _, name := range cssElementFiles {
		body := string(MustAsset(name))

		for _, remote := range []string{"http://", "https://", "//cdn.", "integrity="} {
			if strings.Contains(body, remote) {
				t.Fatalf("%s references %q — the shell CSP is same-origin only", name, remote)
			}
		}
	}
}

// TestHandlerServesAndSecures exercises the serving contract: API
// passthrough, shell assets with the security policy, the SPA fallback
// and the traversal-proof path resolution.
func TestHandlerServesAndSecures(t *testing.T) {
	var apiHits int

	api := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		apiHits++
		w.WriteHeader(http.StatusTeapot)
	})

	h := Handler(api)

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

		return rec
	}

	if rec := get("/api/engine/update/check"); rec.Code != http.StatusTeapot || apiHits != 1 {
		t.Fatalf("/api/* must pass through untouched, got %d after %d hits", rec.Code, apiHits)
	}

	if rec := get("/healthz"); rec.Code != http.StatusTeapot || apiHits != 2 {
		t.Fatalf("/healthz must pass through untouched, got %d", rec.Code)
	}

	rec := get("/")
	if rec.Code != http.StatusOK {
		t.Fatalf("/ must serve the shell, got %d", rec.Code)
	}

	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("the shell must be text/html, got %q", ct)
	}

	for _, header := range []string{"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy"} {
		if rec.Header().Get(header) == "" {
			t.Fatalf("the shell answer is missing the %q security header", header)
		}
	}

	if !strings.Contains(rec.Body.String(), "SHEYTAN") {
		t.Fatalf("the served shell is not the product shell")
	}

	if rec := get("/engines/deep/link"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "SHEYTAN") {
		t.Fatalf("a deep route must fall back to the shell (SPA hash routing), got %d", rec.Code)
	}

	rec = get("/app.js")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("app.js must serve as javascript, got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Traversal-proof: the embedded FS has no files outside the shell, and
	// a hostile path must never escape the root.
	for _, hostile := range []string{"/../go.mod", "/../../internal/proc/identity.go", "/app.js/../../../go.sum"} {
		rec := get(hostile)
		if strings.Contains(rec.Body.String(), "module github.com/") {
			t.Fatalf("path %q escaped the shell asset root", hostile)
		}
	}

	// Without an API handler the shell still serves (browser/web mode
	// without a mounted core must not crash).
	if rec := (Handler(nil)).ServeHTTP; false {
		_ = rec
	}

	rec2 := httptest.NewRecorder()
	Handler(nil).ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("nil-API mode must still serve the shell, got %d", rec2.Code)
	}

	// The vendored three.js mount: exact-name allowlist, same origin, no
	// path oracle, honest 404.
	rec = get("/vendor/three/three.module.js")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("/vendor/three/three.module.js must serve as javascript, got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	if len(rec.Body.String()) < 100000 {
		t.Fatalf("the vendored three.module.js is suspiciously small (%d bytes)", rec.Body.Len())
	}

	if rec := get("/vendor/three/OrbitControls.js"); rec.Code != http.StatusOK {
		t.Fatalf("/vendor/three/OrbitControls.js must serve, got %d", rec.Code)
	}

	if rec := get("/vendor/three/../go.mod"); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "module github.com/") {
		t.Fatalf("the vendor mount must not be a path oracle, got %d", rec.Code)
	}

	if rec := get("/vendor/three/not-a-file.js"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown vendor names must answer 404, got %d", rec.Code)
	}
}
