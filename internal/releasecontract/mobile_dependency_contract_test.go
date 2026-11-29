package releasecontract

// mobile_dependency_contract_test.go — RETIREMENT CONTRACT (2026-11-29,
// owner direction: "Remove Go-GUI and gogpu from the app repo completely").
//
// The former contract pinned the go-gui Android mobile shell
// (cmd/sheytan-mobile + the golang.org/x/mobile runtime + the gomobile
// toolchain lanes). The mobile shell and its go-gui/gogpu link graph
// were REMOVED from the tree and are recorded in docs/retired.md. This
// contract pins the REMOVAL so nothing of the retired SUBSYSTEM can
// drift back in silently — the same fail-closed posture the iOS lane
// retirement introduced (run 45323044820).
//
// 2026-11-29 update (run 46208038529 work order, owner direction): the
// ANDROID BUILD LANE returns as the webworkspace-era target — a pure-Go
// android/arm64 cross-compile of the ONE core binary
// (scripts/build/android.sh, restored with a NEW implementation). What
// stays retired and banned is the go-gui/gomobile PACKAGING subsystem:
// gomobile, gobind, cmd/sheytan-mobile and every retired module pin.
// The lane's return is pinned by build_matrix_contract_test.go and
// workflow_contract.go; this file pins the subsystem ban.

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

	// 2. The retired trees must stay absent. scripts/build/android.sh is
	// NOT in this list anymore: the lane script was restored 2026-11-29
	// (run 46208038529 work order) as the webworkspace-era pure-Go
	// cross-compile implementation — its content is pinned to stay free
	// of the retired subsystem below.
	for _, bannedPath := range []string{
		"cmd/sheytan-mobile",
		"cmd/sheytan-renderprobe",
		"ui/gogui",
		"experiments/ui-engine-poc/go-gui",
		"experiments/ui-engine-poc/gogpu",
	} {
		if _, err := os.Stat(bannedPath); err == nil {
			t.Errorf("retired path %q exists in the tree — remove it (docs/retired.md)", bannedPath)
		}
	}

	// 3. The platform build must NOT install the gomobile toolchain or
	// reference the retired mobile shell — the restored android lane is
	// a pure-Go cross-compile and never the go-gui packaging stack.
	workflow, err := os.ReadFile(filepath.Join(".github", "workflows", "build.yml"))
	if err != nil {
		t.Fatalf("read build.yml: %v", err)
	}

	for _, banned := range []string{"gomobile", "gobind", "cmd/sheytan-mobile"} {
		if strings.Contains(string(workflow), banned) {
			t.Errorf("build.yml references the retired go-gui/gomobile subsystem token %q — the mobile-shell packaging stays retired (docs/retired.md)", banned)
		}
	}

	// 4. The restored lane script itself must stay free of the retired
	// subsystem: it cross-compiles with the Go toolchain, never gomobile.
	lane, err := os.ReadFile("scripts" + string(filepath.Separator) + "build" + string(filepath.Separator) + "android.sh")
	if err != nil {
		t.Fatalf("read scripts/build/android.sh: %v (the restored webworkspace-era lane script is required by the 2026-11-29 work order)", err)
	}
	for _, banned := range []string{"gomobile", "gobind", "sheytan-mobile", "go-gui"} {
		if strings.Contains(string(lane), banned) {
			t.Errorf("scripts/build/android.sh references the retired go-gui/gomobile subsystem token %q — the restored lane is a pure-Go cross-compile (docs/retired.md)", banned)
		}
	}
}
