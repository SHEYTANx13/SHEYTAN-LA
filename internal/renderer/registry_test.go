package renderer

import (
	"runtime"
	"testing"
)

// TestCatalogValidates: every manifest satisfies the contract —
// vocabulary, reasons for reduced states, documented degradations.
func TestCatalogValidates(t *testing.T) {
	if err := ValidateCatalog(); err != nil {
		t.Fatalf("renderer catalog validation failed: %v", err)
	}
}

// TestProductionIsWailsOnly: the promotion policy pins the Wails Web
// Workspace as the ONE production renderer (the adaptive web shell is the
// product UI on every desktop platform); nothing else is production until
// its gate passes. Fyne is retired and unavailable.
func TestProductionIsWailsOnly(t *testing.T) {
	prod := ProductionIDs()
	if len(prod) != 1 || prod[0] != WailsWebView {
		t.Fatalf("production renderers = %v, want [wails-webview] only (a renderer is promoted ONLY through the promotion gate)", prod)
	}
	wails, ok := Get(WailsWebView)
	if !ok {
		t.Fatal("the wails-webview manifest is missing")
	}
	if wails.State != StateReady {
		t.Fatalf("wails-webview runtime state is %q, want ready (the production shell)", wails.State)
	}
	if wails.Isolation != IsolationInProcess {
		t.Fatalf("wails-webview isolation is %q, want in-process (the ONE Go core hosts the shell)", wails.Isolation)
	}
}

// TestGoGuiAndGogpuRemoved (2026-11-29 owner direction: remove Go-GUI and
// GoGPU completely): the retired manifests must NOT be in the catalog, and
// their stable ids must resolve to NOTHING — reintroducing either engine
// requires a new promotion pass, not a silent manifest re-add.
func TestGoGuiAndGogpuRemoved(t *testing.T) {
	for _, id := range []ID{GoGui, GoGPUUI} {
		if _, ok := Get(id); ok {
			t.Errorf("renderer %q is retired AND REMOVED — its manifest must not be in the catalog (docs/retired.md)", id)
		}
	}
	for _, m := range Catalog() {
		if m.ID == GoGui || m.ID == GoGPUUI {
			t.Errorf("renderer %q found in the catalog walk", m.ID)
		}
	}
}

// TestNoEngineClaimsMobileFromDesktop: desktop evidence never promotes a
// renderer to mobile support — every manifest marks android/ios
// unsupported, unverified or upstream-experimental, never "verified".
func TestNoEngineClaimsMobileFromDesktop(t *testing.T) {
	for _, m := range Catalog() {
		for _, p := range m.Platforms {
			if p.OS != "android" && p.OS != "ios" {
				continue
			}
			if p.Status == PlatformVerified {
				t.Errorf("renderer %q claims VERIFIED %s/%s — mobile parity must never be claimed from desktop work", m.ID, p.OS, p.Arch)
			}
		}
	}
}

// TestWailsNeverClaimsUniversalWebParity: the WebView renderer must
// document host-engine variance and feature detection — never universal
// browser parity.
func TestWailsNeverClaimsUniversalWebParity(t *testing.T) {
	m, ok := Get(WailsWebView)
	if !ok {
		t.Fatal("the wails-webview manifest is missing")
	}
	joined := joinGaps(m.KnownGaps) + " " + m.Capabilities["webview"].Detail
	for _, required := range []string{"feature detection", "not equivalent"} {
		if !contains(joined, required) {
			t.Errorf("wails manifest must document %q — got %q", required, joined)
		}
	}
}

// TestEveryNonReadyStateHasReason: not-built/disabled/crashed states carry
// an operator-facing reason (the gallery renders it).
func TestEveryNonReadyStateHasReason(t *testing.T) {
	for _, m := range Catalog() {
		if m.State == StateReady {
			if m.StateReason != "" {
				t.Errorf("renderer %q: a ready state needs no reason", m.ID)
			}
			continue
		}
		if m.StateReason == "" {
			t.Errorf("renderer %q: state %q without a reason (the gallery would show an unexplained disabled control)", m.ID, m.State)
		}
	}
}

// TestCatalogCoversTheLivingEngines: the catalog carries exactly the two
// living renderer identities — the retired Fyne record (truthful history)
// and the production Wails Web Workspace.
func TestCatalogCoversTheLivingEngines(t *testing.T) {
	for _, id := range []ID{Fyne, WailsWebView} {
		if _, ok := Get(id); !ok {
			t.Errorf("engine %q missing from the catalog", id)
		}
	}
	if got := len(Catalog()); got != 2 {
		t.Fatalf("catalog carries %d manifests, want exactly 2 (fyne history + wails production)", got)
	}
}

// TestCurrentPlatformResolvable: every manifest resolves SOME status on
// the running platform (unknown platforms resolve as expected-not-known,
// never as a silently supported claim).
func TestCurrentPlatformResolvable(t *testing.T) {
	for _, m := range Catalog() {
		status, known := m.Supported(runtime.GOOS, runtime.GOARCH)
		if !known {
			t.Errorf("renderer %q has no platform entry for %s/%s — the gallery needs a truthful line for the running host", m.ID, runtime.GOOS, runtime.GOARCH)
			continue
		}
		if status == "" {
			t.Errorf("renderer %q: empty platform status for %s/%s", m.ID, runtime.GOOS, runtime.GOARCH)
		}
		if s := m.StatusLine(); s == "" {
			t.Errorf("renderer %q: StatusLine produced nothing", m.ID)
		}
	}
}

// TestMatrixCoversEverySupportedPlatformPair (work order §4.8.1): the
// matrix must contain an explicit record for every supported OS/arch
// pair for EACH renderer — omission is never a truthful representation,
// and each record carries its evidence boundary in the Note.
func TestMatrixCoversEverySupportedPlatformPair(t *testing.T) {
	pairs := []struct{ os, arch string }{
		{"windows", "amd64"}, {"windows", "arm64"},
		{"linux", "amd64"}, {"linux", "arm64"},
		{"darwin", "amd64"}, {"darwin", "arm64"},
		{"android", "arm64"},
		{"ios", "arm64"},
	}
	validStatus := map[string]bool{
		PlatformVerified:    true,
		PlatformExpected:    true,
		PlatformUnsupported: true,
	}

	for _, m := range Catalog() {
		for _, pair := range pairs {
			status, known := m.Supported(pair.os, pair.arch)
			if !known {
				t.Errorf("renderer %q: no platform record for %s/%s — missing records are forbidden (§4.8)", m.ID, pair.os, pair.arch)
				continue
			}
			if !validStatus[status] {
				t.Errorf("renderer %q: %s/%s has invalid status %q", m.ID, pair.os, pair.arch, status)
			}
			if status != PlatformVerified {
				for _, p := range m.Platforms {
					if p.OS == pair.os && p.Arch == pair.arch && p.Note == "" {
						t.Errorf("renderer %q: %s/%s non-verified record needs a truthful limitation/reason", m.ID, pair.os, pair.arch)
					}
				}
			}
		}
	}
}

// TestValidateRejectsBrokenManifests: fail-closed manifest validation.
func TestValidateRejectsBrokenManifests(t *testing.T) {
	base, _ := Get(Fyne)

	noReason := base
	noReason.State = StateNotBuilt
	noReason.StateReason = ""
	if err := noReason.Validate(); err == nil {
		t.Error("a not-built manifest without a reason must be rejected")
	}

	badMaturity := base
	badMaturity.Maturity = "almost-ready"
	if err := badMaturity.Validate(); err == nil {
		t.Error("an unknown maturity must be rejected")
	}

	badCap := base
	badCap.Capabilities["gpu"] = Capability{State: "turbo", Detail: ""}
	if err := badCap.Validate(); err == nil {
		t.Error("an unknown capability state must be rejected")
	}

	silentReduction := Manifest{
		ID: "x", DisplayName: "X", Maturity: MaturityExperimental,
		Isolation: IsolationNotBuilt, State: StateNotBuilt, StateReason: "poc",
		Capabilities: map[string]Capability{
			"touch": {State: CapUnverified, Detail: "no evidence"},
		},
		ThemeMapping: "none",
	}
	if err := silentReduction.Validate(); err == nil {
		t.Error("a manifest with reduced capabilities and empty knownGaps must be rejected")
	}
}

func contains(haystack, needle string) bool {
	return len(needle) > 0 && len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0
}

func indexOf(h, n string) int {
	for i := 0; i+len(n) <= len(h); i++ {
		if h[i:i+len(n)] == n {
			return i
		}
	}
	return -1
}

func joinGaps(gaps []string) string {
	out := ""
	for i, g := range gaps {
		if i > 0 {
			out += "; "
		}
		out += g
	}
	return out
}
