// Package renderer — the engine/renderer catalog (v1.11.1, UX-02/UX-03).
// ONE registry of renderer manifests: identity, pinned dependency version,
// maturity, isolation mode, per-platform verification status, truthful
// capability matrix and known gaps. The Fyne Engine Gallery renders this
// catalog; future engine adapters declare themselves here instead of
// growing a second engine list somewhere in a UI package.
//
// The package is pure Go: no GUI framework may be imported here, so the
// domain layer and every renderer adapter can consume the same catalog.
// The registry states facts with their evidence class — a capability is
// "supported" only where it is verified, "unverified" where it is merely
// plausible, and never inferred from a detection.
package renderer

import (
	"fmt"
	"runtime"
	"strings"
)

// ID is a renderer identity. The spelling is the stable wire/catalog form.
type ID string

// The engines of the v1.11.1 renderer-convergence milestone. GoGui and
// GoGPUUI are RETIRED WITH REMOVAL (2026-11-29 owner direction): the
// go-gui shell, the gogpu render stack, the mobile shell and the combined
// link probe were deleted from the tree — the ids survive as stable
// catalog names only (same treatment as Fyne below); docs/retired.md
// carries the register entry.
const (
	Fyne         ID = "fyne"          // the RETIRED toolkit shell (deleted from the tree; id kept for renderer-name stability)
	GoGui        ID = "gogui"         // RETIRED AND REMOVED (2026-11-29): the go-gui shell + ui/gogui mirror + mobile shell were deleted; id kept for renderer-name stability
	GoGPUUI      ID = "gogpu-ui"      // RETIRED AND REMOVED (2026-11-29): the gogpu render stack and its POC were deleted; id kept for renderer-name stability
	WailsWebView ID = "wails-webview" // Wails v3 WebView Web Workspace — the production shell
)

// Maturity is the promotion vocabulary (the renderer promotion policy).
type Maturity string

const (
	MaturityProduction   Maturity = "production"
	MaturityPreview      Maturity = "preview"
	MaturityExperimental Maturity = "experimental"
	MaturityUnavailable  Maturity = "unavailable"
)

// Isolation is how the renderer is hosted relative to the one Go core.
type Isolation string

const (
	// IsolationInProcess: the renderer IS the production shell process.
	IsolationInProcess Isolation = "in-process"
	// IsolationCompanionWindow: the renderer runs as a managed companion
	// surface/window synchronized through the Go core (the safe boundary
	// for engines that own their event loop).
	IsolationCompanionWindow Isolation = "companion-window"
	// IsolationNotBuilt: no binary of this renderer ships in this package
	// (the POC lives in experiments/ and is not wired into the product).
	IsolationNotBuilt Isolation = "not-built"
)

// State is the runtime availability vocabulary of the Engine Gallery.
type State string

const (
	StateReady    State = "ready"     // the engine runs in this package
	StateNotBuilt State = "not-built" // no binary in this package (with reason)
	StateDisabled State = "disabled"  // present but disabled (with reason)
	StateFailed   State = "crashed"   // started but failed (with reason)
)

// Capability states — the truthful detection vocabulary. "supported" means
// verified; "unverified" means plausible but not demonstrated; nothing
// here upgrades a detection into a capability claim.
const (
	CapSupported   = "supported"
	CapPartial     = "partial"
	CapUnsupported = "unsupported"
	CapUnverified  = "unverified"
)

// Platform status vocabulary.
const (
	PlatformVerified    = "verified"    // tested on this exact target
	PlatformExpected    = "expected"    // plausible, not tested in this run
	PlatformUnsupported = "unsupported" // upstream marks it unsupported
)

// Capability is one named capability with its honest state.
type Capability struct {
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
}

// PlatformSupport is one OS/arch target with its verification status.
type PlatformSupport struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

// Manifest is one renderer's catalog entry.
type Manifest struct {
	ID           ID                    `json:"id"`
	DisplayName  string                `json:"displayName"`
	Version      string                `json:"version"`
	Maturity     Maturity              `json:"maturity"`
	Isolation    Isolation             `json:"isolation"`
	State        State                 `json:"state"`
	StateReason  string                `json:"stateReason,omitempty"`
	Platforms    []PlatformSupport     `json:"platforms"`
	Capabilities map[string]Capability `json:"capabilities"`
	KnownGaps    []string              `json:"knownGaps"`
	PinnedModule string                `json:"pinnedModule,omitempty"`
	ThemeMapping string                `json:"themeMapping"`
	Notes        string                `json:"notes,omitempty"`
}

// Supported reports whether the manifest covers the current GOOS/GOARCH,
// and with which status. An engine without an entry for this platform is
// "expected" at best — never silently claimed.
func (m Manifest) Supported(os, arch string) (string, bool) {
	for _, p := range m.Platforms {
		if p.OS == os && p.Arch == arch {
			return p.Status, true
		}
	}
	return "", false
}

// currentPlatformStatus resolves the manifest's status on the running
// platform.
func (m Manifest) currentPlatformStatus() (string, bool) {
	return m.Supported(runtime.GOOS, runtime.GOARCH)
}

// StatusLine is the gallery's one-line summary for a manifest on this
// machine: maturity, runtime state and platform verification in one
// honest sentence.
func (m Manifest) StatusLine() string {
	platform, known := m.currentPlatformStatus()
	if !known {
		platform = PlatformExpected
	}
	line := fmt.Sprintf("%s · %s · this platform: %s", m.Maturity, m.State, platform)
	return line
}

var maturityVocabulary = map[Maturity]bool{
	MaturityProduction:   true,
	MaturityPreview:      true,
	MaturityExperimental: true,
	MaturityUnavailable:  true,
}

var isolationVocabulary = map[Isolation]bool{
	IsolationInProcess:       true,
	IsolationCompanionWindow: true,
	IsolationNotBuilt:        true,
}

var stateVocabulary = map[State]bool{
	StateReady:    true,
	StateNotBuilt: true,
	StateDisabled: true,
	StateFailed:   true,
}

var capVocabulary = map[string]bool{
	CapSupported:   true,
	CapPartial:     true,
	CapUnsupported: true,
	CapUnverified:  true,
}

var platformVocabulary = map[string]bool{
	PlatformVerified:    true,
	PlatformExpected:    true,
	PlatformUnsupported: true,
}

// Validate checks one manifest: vocabulary, uniqueness of capability
// keys, a reason for every not-built/disabled/crashed state, and a
// non-empty known-gaps list whenever a capability is reduced below
// supported (no silent degradation).
func (m Manifest) Validate() error {
	if strings.TrimSpace(string(m.ID)) == "" || strings.TrimSpace(m.DisplayName) == "" {
		return fmt.Errorf("renderer %q: id and display name are required", m.ID)
	}
	if !maturityVocabulary[m.Maturity] {
		return fmt.Errorf("renderer %q: unknown maturity %q", m.ID, m.Maturity)
	}
	if !isolationVocabulary[m.Isolation] {
		return fmt.Errorf("renderer %q: unknown isolation %q", m.ID, m.Isolation)
	}
	if !stateVocabulary[m.State] {
		return fmt.Errorf("renderer %q: unknown state %q", m.ID, m.State)
	}
	if m.State != StateReady && strings.TrimSpace(m.StateReason) == "" {
		return fmt.Errorf("renderer %q: state %q requires a stateReason", m.ID, m.State)
	}
	seen := map[string]bool{}
	for name, cap := range m.Capabilities {
		if seen[name] {
			return fmt.Errorf("renderer %q: duplicate capability %q", m.ID, name)
		}
		seen[name] = true
		if !capVocabulary[cap.State] {
			return fmt.Errorf("renderer %q: capability %q has unknown state %q", m.ID, name, cap.State)
		}
		if cap.State != CapSupported && strings.TrimSpace(cap.Detail) == "" {
			return fmt.Errorf("renderer %q: capability %q below supported requires a detail", m.ID, name)
		}
	}
	for _, p := range m.Platforms {
		if !platformVocabulary[p.Status] {
			return fmt.Errorf("renderer %q: platform %s/%s has unknown status %q", m.ID, p.OS, p.Arch, p.Status)
		}
	}
	reduced := false
	for _, cap := range m.Capabilities {
		if cap.State != CapSupported {
			reduced = true
		}
	}
	if reduced && len(m.KnownGaps) == 0 {
		return fmt.Errorf("renderer %q: capabilities are reduced but knownGaps is empty — degradations must be documented", m.ID)
	}
	if strings.TrimSpace(m.ThemeMapping) == "" {
		return fmt.Errorf("renderer %q: themeMapping is required (full/partial/none + note)", m.ID)
	}
	return nil
}

// catalog — the ONE renderer registry. Facts pinned by the v1.11.1
// renderer-convergence run; every reduced claim carries its evidence
// boundary in Detail/Note/KnownGaps.
var catalog = []Manifest{
	{
		ID:          Fyne,
		DisplayName: "Fyne (retired)",
		Version:     "v2.8.2 (removed from the tree)",
		Maturity:    MaturityUnavailable,
		Isolation:   IsolationNotBuilt,
		State:       StateNotBuilt,
		StateReason: "the Fyne shell was retired and deleted (fyne retirement, run 45634345922); the id survives only as a stable renderer name",
		Platforms: []PlatformSupport{
			{OS: "windows", Arch: "amd64", Status: PlatformUnsupported, Note: "retired shell - no binary ships"},
			{OS: "windows", Arch: "arm64", Status: PlatformUnsupported, Note: "retired shell - no binary ships"},
			{OS: "linux", Arch: "amd64", Status: PlatformUnsupported, Note: "retired shell - no binary ships"},
			{OS: "linux", Arch: "arm64", Status: PlatformUnsupported, Note: "retired shell - no binary ships"},
			{OS: "darwin", Arch: "amd64", Status: PlatformUnsupported, Note: "retired shell - no binary ships"},
			{OS: "darwin", Arch: "arm64", Status: PlatformUnsupported, Note: "retired shell - no binary ships"},
			{OS: "android", Arch: "arm64", Status: PlatformUnsupported, Note: "retired shell - no binary ships"},
			{OS: "ios", Arch: "arm64", Status: PlatformUnsupported, Note: "retired shell - no binary ships"},
		},
		Capabilities: map[string]Capability{
			"touch":   {State: CapUnsupported, Detail: "retired with the shell"},
			"webview": {State: CapUnsupported, Detail: "retired with the shell"},
		},
		KnownGaps: []string{
			"retired mechanism - never reintroduce (docs/retired.md)",
		},
		ThemeMapping: "retired with the fyne shell - the web shell carries the token authority (internal/theme)",
		Notes:        "Historical production shell of earlier milestones; history stays in git and docs/retired.md.",
	},
	{
		ID:          WailsWebView,
		DisplayName: "Wails Web Workspace (production shell)",
		Version:     "v3.1.0 (pinned in go.mod)",
		Maturity:    MaturityProduction,
		Isolation:   IsolationInProcess,
		State:       StateReady,
		Platforms: []PlatformSupport{
			{OS: "windows", Arch: "amd64", Status: PlatformVerified, Note: "WebView2 runtime; hosted lane builds and smoke-launches the shell (window + IPC handshake + graceful close)"},
			{OS: "windows", Arch: "arm64", Status: PlatformExpected, Note: "WebView2 publishes arm64; not built or tested in this run"},
			{OS: "linux", Arch: "amd64", Status: PlatformExpected, Note: "GTK/WebKitGTK required (linux lane build); Xvfb smoke on the lane host"},
			{OS: "linux", Arch: "arm64", Status: PlatformExpected, Note: "WebKitGTK arm64; not built or tested in this run"},
			{OS: "darwin", Arch: "amd64", Status: PlatformExpected, Note: "WebKit; hosted lane builds; runtime not verified in this run"},
			{OS: "darwin", Arch: "arm64", Status: PlatformExpected, Note: "WebKit arm64; hosted lane builds; runtime not verified in this run"},
			{OS: "android", Arch: "arm64", Status: PlatformUnsupported, Note: "Wails mobile support is experimental upstream and outside the stable desktop contract"},
			{OS: "ios", Arch: "arm64", Status: PlatformUnsupported, Note: "Wails mobile support is experimental upstream and outside the stable desktop contract"},
		},
		Capabilities: map[string]Capability{
			"webview":  {State: CapPartial, Detail: "real browser APIs inside the platform WebView; feature detection with an 'Open in system browser' fallback is mandatory"},
			"touch":    {State: CapPartial, Detail: "coarse-pointer 44px floors enforced in the shell CSS; physical touch hardware unverified"},
			"keyboard": {State: CapSupported, Detail: "shortcuts + focus navigation in the shell"},
			"a11y":     {State: CapPartial, Detail: "semantic labels, focus order and aria-live regions in the shell; screen-reader verification pending"},
			"gpu":      {State: CapUnverified, Detail: "WebGL/WebGPU depend on the host engine; never claimed from detection"},
		},
		KnownGaps: []string{
			"WebView is not equivalent to shipping the newest Chrome/Edge/Safari on every OS",
			"untrusted origins must never receive the privileged bridge (docs/architecture/WEBVIEW-SECURITY.md)",
		},
		ThemeMapping: "full - the shell mirrors the internal/theme token authority as CSS custom properties",
		Notes:        "The ONE production shell: HTML/CSS/JS presentation only; permissions, approvals and state transitions stay in Go.",
	},
}

// Catalog returns the renderer registry (a defensive copy).
func Catalog() []Manifest {
	out := make([]Manifest, len(catalog))
	copy(out, catalog)
	return out
}

// Get resolves one manifest by ID.
func Get(id ID) (Manifest, bool) {
	for _, m := range catalog {
		if m.ID == id {
			return m, true
		}
	}
	return Manifest{}, false
}

// ValidateCatalog validates every manifest and rejects duplicate IDs.
func ValidateCatalog() error {
	seen := map[ID]bool{}
	for _, m := range catalog {
		if seen[m.ID] {
			return fmt.Errorf("duplicate renderer id %q", m.ID)
		}
		seen[m.ID] = true
		if err := m.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// ProductionIDs returns the engines with production maturity (the
// promotion policy's single source of truth for "which renderer is
// production").
func ProductionIDs() []ID {
	var out []ID
	for _, m := range catalog {
		if m.Maturity == MaturityProduction {
			out = append(out, m.ID)
		}
	}
	return out
}
