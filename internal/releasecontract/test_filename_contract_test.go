package releasecontract

// test_filename_contract_test.go — the test-source naming contract (the
// 2026-12-06 work order §5): no first-party test source filename may
// contain a digit.
//
// Why: version-suffixed test filenames (fakellama_v181_test.go and 81
// siblings) encoded the run that created them, not the behavior they
// pin. Every digit is removed from the descriptive portion while each
// language's discovery convention is preserved VERBATIM — `go test`
// discovers `*_test.go` (cmd/go/internal/test), and the frontend keeps
// its `.test.*` / `.spec.*` convention. Discovery-parity is proven by
// the full suite (the renamed files still run), and this contract makes
// a digit-bearing test filename a gate failure instead of a regression.
//
// Scope guard: only FIRST-PARTY test SOURCES are checked. Third-party,
// generated, build-output and fixture trees are excluded; fixture
// GENERATOR utilities (e.g. native/engine/tests/reference/make_fixture.py)
// are tooling, not test sources a runner discovers, and keep their names.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// namingExcludedDirs — third-party, generated, build-output, dependency
// and fixture trees whose filenames this contract never judges.
var namingExcludedDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"bin":          true,
	"testdata":     true,
	"testresults":  true,
	"coverage":     true,
	"tmp":          true,
	"build-out":    true,
}

// isTestSourceName reports whether a base filename is a first-party test
// source under the repository's conventions: Go's `*_test.go` and the
// frontend `.test.*` / `.spec.*` forms.
func isTestSourceName(base string) bool {
	if strings.HasSuffix(base, "_test.go") {
		return true
	}

	for _, marker := range []string{".test.", ".spec."} {
		if idx := strings.LastIndex(base, marker); idx > 0 {
			// The marker must sit between a stem and a real extension
			// (foo.test.js) — not in a directory-ish stem (a.test.go is
			// already covered by the Go rule above).
			ext := base[idx+len(marker):]
			if ext != "" && !strings.Contains(ext, ".") && !strings.ContainsAny(ext, "/\\") {
				return true
			}
		}
	}

	return false
}

// TestTestSourceFilenamesContainNoDigits pins the naming contract over
// the live tree: every first-party test source file's base name must be
// digit-free, discovery conventions preserved.
func TestTestSourceFilenamesContainNoDigits(t *testing.T) {
	root := repoRoot(t)

	var checked int

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}

		if d.IsDir() {
			if namingExcludedDirs[d.Name()] || rel == "." {
				if rel != "." {
					return filepath.SkipDir
				}
				return nil
			}
			return nil
		}

		base := d.Name()
		if !isTestSourceName(base) {
			return nil
		}

		checked++

		if strings.ContainsAny(base, "0123456789") {
			t.Errorf("test source filename %q contains a digit — name it by the behavior it pins (the `_test.go` / `.test.*` discovery conventions stay intact)", rel)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("tree walk failed: %v", err)
	}

	if checked == 0 {
		t.Fatal("no test source files discovered — the walk is broken, the contract proved nothing")
	}
}
