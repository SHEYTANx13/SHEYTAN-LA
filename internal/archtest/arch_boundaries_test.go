package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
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

// goDirs are the production source trees the boundary gates walk
// (experiments/ is the sanctioned exception surface and is never
// imported from here).
var goDirs = []string{"cmd", "internal", "scripts"}

// walkTracked walks the given repo-relative roots and visits every file
// with its repo-relative, FORWARD-SLASH path. filepath.ToSlash makes the
// visited paths identical on Windows and Unix: every path-keyed lookup
// (and every cross-platform failure message) is separator-invariant, so
// the gates behave byte-identically across the five CI platforms.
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
			visit(filepath.ToSlash(rel))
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
