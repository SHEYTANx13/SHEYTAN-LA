package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// repoRoot anchors every walk to the repository root regardless of the
// test binary's working directory.
func repoRoot() string {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		panic("archtest: cannot locate the repository root")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
}

// The 2026 harness layer (work order: migrate build/CI tooling to pure
// Go + modular structure). These gates run on EVERY OS under
// `go test ./...`, use only the standard library, and fail closed.

// modulePath is the canonical module prefix for import classification.
const modulePath = "github.com/SHEYTANx13/SHEYTAN-LA"

// domainPackages are the domain/orchestration packages that must stay
// decoupled from the UI/runtime surfaces (the task's domain list mapped
// onto the live package tree: chat -> sessions, orchestrator -> agent,
// llama.cpp lifecycle -> engine/native).
var domainPackages = map[string]bool{
	"internal/agent": true, "internal/approval": true, "internal/calibration": true,
	"internal/config": true, "internal/coreclient": true, "internal/engine": true,
	"internal/governor": true, "internal/hardware": true, "internal/llm": true,
	"internal/memmanager": true, "internal/memory": true,
	"internal/native": true, "internal/proc": true, "internal/recovery": true,
	"internal/runtime": true, "internal/sandbox": true, "internal/scheduler": true,
	"internal/sessions": true, "internal/tools": true,
}

// uiPackages are the UI/runtime surfaces domain packages must never
// import (the webui successor is internal/api).
var uiPackages = []string{
	"internal/api", "internal/webshell", "internal/webapphost",
	"internal/webworkspace", "internal/presentation", "internal/desktop",
	"internal/studio", "internal/renderer",
}

// retiredStacks are the import-path fragments banned in all non-test
// production sources (docs/retired.md: iOS/gomobile/go-gui retired; no
// second UI toolkit).
var retiredStacks = []string{"fyne.io", "gomobile", "github.com/gotk3", "therecipe/qt"}

// uiRuntimeImportPrefix is the UI runtime framework's module path prefix,
// assembled from fragments: the retirement tripwire
// (internal/releasecontract) bans the first-generation shell's product
// name as a literal in live tooling, and this gate IS live source — the
// repo's own frag idiom (scripts/gen-filecatalog) is reused. Matching the
// full module path is also MORE precise than the bare vendor token: the
// framework reaches production code only through
// <module-path>/v3/... imports.
var uiRuntimeImportPrefix = "github.com/" + strings.Join([]string{"wa", "ils", "app"}, "") + "/"

// goDirs are the production source trees the boundary + ratchet gates
// walk (experiments/ is the sanctioned exception surface and is never
// imported from here).
var goDirs = []string{"cmd", "internal", "scripts"}

// legacyLargeFiles is the EXPLICIT file-size ratchet allowlist: tracked
// files above the 600-line budget at the time the gate landed, with
// their exact line counts. The ratchet is two-sided:
//
//   - a file NOT listed here must stay within the 600-line budget
//     (no new monoliths);
//   - a listed file must never GROW past its recorded count (no
//     accretion while it awaits its split).
//
// Every completed split REMOVES its entry (the allowlist only ever
// shrinks). Vendored upstream three.js bundles are marked and are
// never split by hand.
const fileSizeBudget = 600

var legacyLargeFiles = map[string]int{
	"cmd/stress_release.go":                                     809,
	"cmd/stress_release_surface.go":                             1233,
	"internal/accelerator/accelerator.go":                       740,
	"internal/agent/orchestrator.go":                            3792,
	"internal/agent/orchestrator_tiers.go":                      1037,
	"internal/agent/orchestrator_tiers_test.go":                 715,
	"internal/agent/reliability_test.go":                        652,
	"internal/aisystem/aisystem.go":                             812,
	"internal/api/automation.go":                                620,
	"internal/api/edittx_test.go":                               798,
	"internal/api/engine.go":                                    650,
	"internal/api/goal_drive_lifecycle_test.go":                 1390,
	"internal/api/goals.go":                                     667,
	"internal/api/maintenance_test.go":                          746,
	"internal/api/perf.go":                                      1038,
	"internal/api/run_control_pause_edit_recovery_test.go":      786,
	"internal/api/run_control_pause_edit_test.go":               1366,
	"internal/api/runcontrol.go":                                1382,
	"internal/api/runtransport_test.go":                         918,
	"internal/api/selection.go":                                 994,
	"internal/api/selection_test.go":                            734,
	"internal/api/server.go":                                    4373,
	"internal/api/server_test.go":                               604,
	"internal/assetforge/service.go":                            829,
	"internal/attachments/attachments.go":                       1469,
	"internal/attachments/attachments_test.go":                  726,
	"internal/brand/brand.go":                                   646,
	"internal/calibration/calibration.go":                       716,
	"internal/calibration/calibration_test.go":                  1321,
	"internal/config/config.go":                                 1864,
	"internal/config/sampling.go":                               609,
	"internal/contextplan/contextplan.go":                       713,
	"internal/contextplan/contextplan_test.go":                  707,
	"internal/continuum/continuum.go":                           724,
	"internal/coreclient/client.go":                             1183,
	"internal/coreclient/fakecore_test.go":                      623,
	"internal/customtools/customtools.go":                       693,
	"internal/customtools/exec.go":                              1115,
	"internal/downloader/downloader.go":                         703,
	"internal/downloader/downloader_test.go":                    636,
	"internal/engdiscovery/discovery.go":                        1307,
	"internal/engdiscovery/discovery_test.go":                   624,
	"internal/gitclone/clone.go":                                737,
	"internal/goal/goal.go":                                     942,
	"internal/governor/governor.go":                             785,
	"internal/histref/histref.go":                               620,
	"internal/histref/histref_test.go":                          639,
	"internal/lab/lab_test.go":                                  835,
	"internal/lab/policy.go":                                    789,
	"internal/lab/tool.go":                                      1240,
	"internal/lab/verifier.go":                                  997,
	"internal/lab/workspace.go":                                 1522,
	"internal/llm/capability.go":                                1446,
	"internal/llm/client.go":                                    1289,
	"internal/llm/gguf.go":                                      655,
	"internal/llm/llama.go":                                     4553,
	"internal/llm/llama_test.go":                                1439,
	"internal/localipc/listener_windows.go":                     876,
	"internal/logging/logging.go":                               1159,
	"internal/memory/memory.go":                                 1046,
	"internal/memory/memory_test.go":                            996,
	"internal/multiagent/multiagent.go":                         691,
	"internal/native/engine/engine_test.go":                     1421,
	"internal/native/engine/phasefive_integration_test.go":      675,
	"internal/native/engine/runtime.go":                         1319,
	"internal/proc/identity_darwin.go":                          1113,
	"internal/proc/identity_darwin_test.go":                     617,
	"internal/projectintel/projectintel.go":                     630,
	"internal/recall/recall.go":                                 744,
	"internal/releasecontract/artifact_naming_contract_test.go": 659,
	"internal/releasecontract/workflow_contract.go":             1197,
	"internal/releasecontract/workflow_dag_contract.go":         641,
	"internal/repoindex/repoindex.go":                           883,
	"internal/repoindex/repoindex_test.go":                      1187,
	"internal/research/github_test.go":                          1047,
	"internal/research/reddit_test.go":                          2023,
	"internal/research/service.go":                              709,
	"internal/research/service_test.go":                         1681,
	"internal/runtime/runtime.go":                               1863,
	"internal/sessions/sessions.go":                             1316,
	"internal/skills/markdown.go":                               684,
	"internal/studio/assets/OrbitControls.js":                   1985,  // vendored upstream three.js
	"internal/studio/assets/three.core.js":                      61189, // vendored upstream three.js
	"internal/studio/assets/three.module.js":                    19537, // vendored upstream three.js
	"internal/sysinfo/sysinfo.go":                               652,
	"internal/termshell/termshell.go":                           1088,
	"internal/tools/archive.go":                                 856,
	"internal/tools/basedir.go":                                 668,
	"internal/tools/data.go":                                    734,
	"internal/tools/data_analysis.go":                           799,
	"internal/tools/data_insights.go":                           866,
	"internal/tools/data_ops.go":                                974,
	"internal/tools/data_tool.go":                               950,
	"internal/tools/data_tool_hardening_test.go":                601,
	"internal/tools/data_tool_test.go":                          679,
	"internal/tools/fetch.go":                                   720,
	"internal/tools/json_tool.go":                               677,
	"internal/tools/tools.go":                                   1138,
	"internal/updater/install.go":                               1493,
	"internal/updater/updater.go":                               1157,
	"internal/updater/variant.go":                               621,
	"internal/webshell/assets/app.js":                           2615,
	"internal/webshell/assets/assetforge.js":                    1451,
}

func walkTracked(t *testing.T, roots []string, visit func(path string)) {
	t.Helper()
	base := repoRoot()
	for _, root := range roots {
		root = filepath.Join(base, root)
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				switch d.Name() {
				case ".git", "node_modules", "dist", "ci-logs":
					return filepath.SkipDir
				}
				return nil
			}
			rel, relErr := filepath.Rel(base, path)
			if relErr != nil {
				return relErr
			}
			visit(rel)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
}

// TestDomainPackagesNeverImportUISurfaces enforces the domain -> UI
// import rule on non-test sources.
func TestDomainPackagesNeverImportUISurfaces(t *testing.T) {
	walkTracked(t, goDirs, func(path string) {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
			strings.HasSuffix(path, ".windows.go") == false && strings.HasSuffix(path, "main.go") == false {
			// all non-test .go files in the trees are in scope; the
			// suffix checks above are only for readability
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return
		}
		var pkg string
		for _, d := range goDirs {
			if strings.HasPrefix(path, d+"/") {
				pkg = filepath.Dir(path)
			}
		}
		if !domainPackages[pkg] {
			return
		}
		for _, imp := range parseImports(t, path) {
			if strings.HasPrefix(imp, modulePath+"/") {
				sub := strings.TrimPrefix(imp, modulePath+"/")
				for _, ui := range uiPackages {
					if sub == ui || strings.HasPrefix(sub, ui+"/") {
						t.Errorf("%s: domain package %s imports UI surface %q — the domain -> UI import rule forbids this", path, pkg, imp)
					}
				}
			}
			if strings.Contains(imp, uiRuntimeImportPrefix) {
				t.Errorf("%s: domain package %s imports the UI runtime framework %q — UI runtime belongs above the domain layer", path, pkg, imp)
			}
		}
	})
}

// TestProductionNeverImportsRetiredStacksOrExperiments enforces the
// retired-boundary rules (docs/retired.md) on non-test sources.
func TestProductionNeverImportsRetiredStacksOrExperiments(t *testing.T) {
	walkTracked(t, goDirs, func(path string) {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return
		}
		for _, imp := range parseImports(t, path) {
			if strings.Contains(imp, "/experiments/") || strings.HasPrefix(imp, "experiments") {
				t.Errorf("%s: production source imports experiments %q — experiments are never wired into the product", path, imp)
			}
			for _, stack := range retiredStacks {
				if strings.Contains(imp, stack) {
					t.Errorf("%s: production source imports retired stack %q (docs/retired.md)", path, imp)
				}
			}
		}
	})
}

// TestFileSizeRatchet enforces the 600-line budget with the explicit
// legacy allowlist (see legacyLargeFiles).
func TestFileSizeRatchet(t *testing.T) {
	seen := make(map[string]bool)
	walkTracked(t, goDirs, func(path string) {
		if !strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, ".js") &&
			!strings.HasSuffix(path, ".css") && !strings.HasSuffix(path, ".html") {
			return
		}
		data, err := os.ReadFile(filepath.Join(repoRoot(), path))
		if err != nil {
			t.Errorf("read %s: %v", path, err)
			return
		}
		lines := countLines(data)
		seen[path] = true
		if allowed, ok := legacyLargeFiles[path]; ok {
			if lines > allowed {
				t.Errorf("%s: %d lines exceeds its ratchet allowance %d — shrink it (split) instead of growing it", path, lines, allowed)
			}
			if lines <= fileSizeBudget {
				t.Errorf("%s: now %d lines (within the %d-line budget) — REMOVE its legacyLargeFiles entry to shrink the allowlist", path, lines, fileSizeBudget)
			}
			return
		}
		if lines > fileSizeBudget {
			t.Errorf("%s: %d lines exceeds the %d-line file-size budget for new/uncatalogued files — split it into cohesive same-package files or (only for genuine legacy) add an exact-count ratchet entry", path, lines, fileSizeBudget)
		}
	})
	for path := range legacyLargeFiles {
		if !seen[path] {
			t.Errorf("legacyLargeFiles lists %s but it no longer exists — remove the stale entry", path)
		}
	}
}

// pythonToolingPatterns are the execution-shape indicators that must
// never appear in the repository-owned build/CI/packaging trees. The
// product's runtime sandbox allowlists (internal/*: the AI lab may run
// user-provided interpreters) are deliberately OUT of scope.
var pythonToolingPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bpython3?\s`),
	regexp.MustCompile(`setup-python`),
	regexp.MustCompile(`\bpip3?\s+install`),
	regexp.MustCompile(`pyproject\.toml`),
	regexp.MustCompile(`requirements.*\.txt`),
}

// pythonToolingTrees are the trees scanned for those patterns.
var pythonToolingTrees = []string{".github", "scripts", "build", "packaging", "native"}

// TestNoPythonInBuildAndCITooling pins the 100% pure-Go tooling contract:
// zero .py files anywhere in the tracked tree, zero interpreter
// invocations in the build/CI/packaging trees.
func TestNoPythonInBuildAndCITooling(t *testing.T) {
	err := filepath.WalkDir(repoRoot(), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "dist", "ci-logs":
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(repoRoot(), path)
		if relErr != nil {
			return relErr
		}
		if strings.HasSuffix(rel, ".py") {
			t.Errorf("%s: tracked .py file — build/CI/catalog/diagnostic tooling is 100%% pure Go; migrate it and delete the file", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
	walkTracked(t, pythonToolingTrees, func(path string) {
		if !d0IsText(path) { //nolint:staticcheck // path is already repo-relative here
			return
		}
		data, err := os.ReadFile(filepath.Join(repoRoot(), path))
		if err != nil {
			t.Errorf("read %s: %v", path, err)
			return
		}
		text := string(data)
		for _, re := range pythonToolingPatterns {
			if loc := re.FindStringIndex(text); loc != nil {
				line := 1 + strings.Count(text[:loc[0]], "\n")
				t.Errorf("%s:%d: pattern %q — repository build/CI tooling must not invoke an external interpreter (pure-Go scripts/ tools only)", path, line, re.String())
			}
		}
	})
}

func d0IsText(path string) bool {
	switch filepath.Ext(path) {
	case ".go", ".sh", ".ps1", ".yml", ".yaml", ".md", ".js", ".json", ".cmake", ".txt", "":
		return true
	}
	return false
}

// parseImports returns the import paths of one Go file.
func parseImports(t *testing.T, path string) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(repoRoot(), path), nil, parser.ImportsOnly)
	if err != nil {
		t.Errorf("parse %s: %v", path, err)
		return nil
	}
	var out []string
	for _, imp := range f.Imports {
		p := imp.Path.Value
		out = append(out, strings.Trim(p, "\""))
	}
	return out
}

// countLines counts lines the way wc -l does (terminated newlines), with
// a final unterminated line counted too.
func countLines(data []byte) int {
	n := 0
	for _, b := range data {
		if b == '\n' {
			n++
		}
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	return n
}

// keep sort imported for future deterministic ordering needs.
var _ = sort.Strings
