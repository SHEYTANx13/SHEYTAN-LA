package releasecontract

// mobile_dependency_contract_test.go — RETIREMENT CONTRACT (2026-11-29,
// owner direction: "Remove Go-GUI and gogpu from the app repo completely").
//
// The former contract pinned the go-gui Android mobile shell
// (cmd/sheytan-mobile + the golang.org/x/mobile runtime + the gomobile
// toolchain lanes). The mobile shell, its go-gui link graph and the
// Android packaging lane were REMOVED from the tree and are recorded in
// docs/retired.md. This contract now pins the REMOVAL so nothing of the
// retired subsystem can drift back in silently — the same fail-closed
// posture the iOS lane retirement introduced (run 45323044820).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMobileShellAndAndroidLaneRetired fails if any part of the retired
// go-gui mobile subsystem reappears in the module, the platform matrix or
// the build scripts.
func TestMobileShellAndAndroidLaneRetired(t *testing.T) {
	t.Chdir(moduleRootDir(t))

	// 1. go.mod must NOT carry the mobile runtime pin anymore.
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}

	for _, banned := range []string{"golang.org/x/mobile", "github.com/go-gui-org/go-gui", "github.com/gogpu/gogpu", "github.com/go-webgpu/goffi"} {
		if strings.Contains(string(mod), banned) {
			t.Errorf("go.mod still references retired module %q — the Go-GUI/gogpu removal (docs/retired.md) must not drift back", banned)
		}
	}

	// 2. The retired trees must stay absent.
	for _, bannedPath := range []string{
		"cmd/sheytan-mobile",
		"cmd/sheytan-renderprobe",
		"ui/gogui",
		"scripts/build/android.sh",
		"experiments/ui-engine-poc/go-gui",
		"experiments/ui-engine-poc/gogpu",
	} {
		if _, err := os.Stat(bannedPath); err == nil {
			t.Errorf("retired path %q exists in the tree — remove it (docs/retired.md)", bannedPath)
		}
	}

	// 3. The platform build must NOT declare the retired android-arm64
	// lane or install the gomobile toolchain.
	workflow, err := os.ReadFile(filepath.Join(".github", "workflows", "build.yml"))
	if err != nil {
		t.Fatalf("read build.yml: %v", err)
	}

	for _, banned := range []string{"android-arm64", "gomobile", "gobind", "cmd/sheytan-mobile"} {
		if strings.Contains(string(workflow), banned) {
			t.Errorf("build.yml still references the retired Android lane token %q — the lane was removed with the go-gui mobile shell (docs/retired.md)", banned)
		}
	}
}
