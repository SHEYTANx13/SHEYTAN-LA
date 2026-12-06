package updater

// resolver_floor_v114_test.go — v1.11.4 (2026-12-05 operator session):
// THE ANTI-DOWNGRADE FLOOR for engine resolution.
//
// The pinned-default preference (DefaultEngineTag = the bundled b10642)
// was the FIRST resolution step on both resolvers. The 2026-12-05
// session proved what that does on a real machine: after the startup
// gate committed b13007, a model-selection boot raced the gate's package
// swap, saw no binary mid-rename, re-provisioned through the resolver —
// and got the pinned b10642 back, silently downgrading the engine one
// minute after the upgrade (a manual update was then needed to restore
// b13007, plus a full redundant engine download).
//
// These tests pin the floor contract on both resolvers:
//
//   - the pinned tag is IGNORED when it is older than the floor (the
//     effectively installed build) — the newest-asset scan wins instead;
//   - an empty floor keeps the cold-start behavior (pinned tag wins);
//   - a floor OLDER than the pinned tag keeps the pinned tag;
//   - incomparable tags never order anything (EngineTagOlderThan);
//   - the strict variant contracts of v1.6.2 stay intact alongside the
//     floor.

import (
	"context"
	"strings"
	"testing"
)

func TestEngineTagBuildNumberAndOrderV114(t *testing.T) {
	cases := []struct {
		tag string
		n   int64
		ok  bool
	}{
		{"b10642", 10642, true},
		{"b13007", 13007, true},
		{"b0", 0, false},     // zero is not a build
		{"b-1", 0, false},    // negative is not a build
		{"b", 0, false},      // no number
		{"", 0, false},       // empty
		{"v1.6.1", 0, false}, // version tags are incomparable
		{"main", 0, false},   // branch names are incomparable
	}

	for _, c := range cases {
		if n, ok := EngineTagBuildNumber(c.tag); ok != c.ok || (ok && n != c.n) {
			t.Fatalf("EngineTagBuildNumber(%q) = (%d, %v), want (%d, %v)", c.tag, n, ok, c.n, c.ok)
		}
	}

	if !EngineTagOlderThan("b10642", "b13007") {
		t.Fatal("b10642 must order older than b13007")
	}
	if EngineTagOlderThan("b13007", "b10642") {
		t.Fatal("b13007 must not order older than b10642")
	}
	if EngineTagOlderThan("b13007", "b13007") {
		t.Fatal("equal tags must not order older")
	}
	// Incomparable tags never order — the floor is advisory only.
	if EngineTagOlderThan("v1.6.1", "b13007") || EngineTagOlderThan("b10642", "v1.6.1") {
		t.Fatal("incomparable tags must never order")
	}
	if EngineTagOlderThan("b10642", "") || EngineTagOlderThan("", "b10642") {
		t.Fatal("an empty floor must never order")
	}
}

// TestResolveURLOlderPinnedIgnoredWhenFloorNewer pins the CPU resolver's
// floor: the pinned b10642 EXISTS (asset probe returns true) and a newer
// build b13007 is recorded installed — the pinned step must be skipped
// and the newest-asset scan win instead. Pre-v1.11.4 this returned
// b10642: the exact silent downgrade of the 2026-12-05 session.
func TestResolveURLOlderPinnedIgnoredWhenFloorNewer(t *testing.T) {
	withPlatform(t, "windows", "amd64")

	prevAsset, prevLatest := assetExistsProbe, latestTagProbe
	SetAssetExistsForTest(func(ctx context.Context, tag string) bool {
		return tag == DefaultEngineTag
	})
	SetLatestTagForTest(func(ctx context.Context) (string, error) {
		return "b13007", nil
	})
	t.Cleanup(func() {
		SetAssetExistsForTest(prevAsset)
		SetLatestTagForTest(prevLatest)
	})

	url, tag, err := ResolveDownloadURLAtLeast(context.Background(), "b13007")
	if err != nil {
		t.Fatalf("floor-newer resolution: %v", err)
	}
	if tag == DefaultEngineTag {
		t.Fatalf("the pinned %s must be IGNORED when the floor %s is newer — got the silent downgrade",
			DefaultEngineTag, "b13007")
	}
	if tag != "b13007" {
		t.Fatalf("tag = %q, want the newest release b13007", tag)
	}
	if !strings.Contains(url, "llama-b13007-bin-win-cpu-x64.zip") {
		t.Fatalf("url = %q, want the b13007 CPU asset", url)
	}
}

// TestResolveURLPinnedKeptWithoutFloor pins the cold-start half: with no
// recorded build (empty floor) the pinned default remains the bootstrap
// answer exactly as before — the floor only guards downgrade risk.
func TestResolveURLPinnedKeptWithoutFloor(t *testing.T) {
	withPlatform(t, "windows", "amd64")

	prevAsset, prevLatest := assetExistsProbe, latestTagProbe
	SetAssetExistsForTest(func(ctx context.Context, tag string) bool {
		return tag == DefaultEngineTag
	})
	SetLatestTagForTest(func(ctx context.Context) (string, error) {
		return "b13007", nil
	})
	t.Cleanup(func() {
		SetAssetExistsForTest(prevAsset)
		SetLatestTagForTest(prevLatest)
	})

	_, tag, err := ResolveDownloadURLAtLeast(context.Background(), "")
	if err != nil {
		t.Fatalf("cold-start resolution: %v", err)
	}
	if tag != DefaultEngineTag {
		t.Fatalf("cold start must keep the pinned %s, got %q", DefaultEngineTag, tag)
	}
}

// TestResolveURLPinnedKeptWhenFloorOlder pins the benign half: a floor
// OLDER than the pinned tag (e.g. a legacy b10000 install) keeps the
// pinned answer — the pinned default is then an upgrade, not a
// downgrade.
func TestResolveURLPinnedKeptWhenFloorOlder(t *testing.T) {
	withPlatform(t, "windows", "amd64")

	prevAsset, prevLatest := assetExistsProbe, latestTagProbe
	SetAssetExistsForTest(func(ctx context.Context, tag string) bool {
		return tag == DefaultEngineTag
	})
	SetLatestTagForTest(func(ctx context.Context) (string, error) {
		return "b13007", nil
	})
	t.Cleanup(func() {
		SetAssetExistsForTest(prevAsset)
		SetLatestTagForTest(prevLatest)
	})

	_, tag, err := ResolveDownloadURLAtLeast(context.Background(), "b10000")
	if err != nil {
		t.Fatalf("floor-older resolution: %v", err)
	}
	if tag != DefaultEngineTag {
		t.Fatalf("an older floor must keep the pinned %s, got %q", DefaultEngineTag, tag)
	}
}

// TestResolveVariantOlderPinnedIgnoredWhenFloorNewer pins the VARIANT
// resolver's floor: the pinned b10642 serves the Vulkan asset, but a
// newer b13007 build is recorded installed — the pinned step must be
// skipped and the newest-with-variant scan win instead.
func TestResolveVariantOlderPinnedIgnoredWhenFloorNewer(t *testing.T) {
	withPlatform(t, "windows", "amd64")
	installResolverFixture(t, resolverFixture{
		exists: func(ctx context.Context, tag string, v AssetVariant) bool {
			return tag == DefaultEngineTag && v == VariantVulkan
		},
		list: func(ctx context.Context) ([]ghRelease, error) {
			return []ghRelease{{TagName: "b13007", Assets: winAssets("b13007")}}, nil
		},
	})

	url, tag, err := ResolveDownloadURLForVariantAtLeast(context.Background(), VariantVulkan, "b13007")
	if err != nil {
		t.Fatalf("floor-newer variant resolution: %v", err)
	}
	if tag == DefaultEngineTag {
		t.Fatalf("the pinned %s must be IGNORED when the floor %s is newer — the variant swap would silently downgrade the release",
			DefaultEngineTag, "b13007")
	}
	if tag != "b13007" {
		t.Fatalf("tag = %q, want the newest Vulkan-serving release b13007", tag)
	}
	if !strings.Contains(url, "llama-b13007-bin-win-vulkan-x64.zip") {
		t.Fatalf("url = %q, want the b13007 vulkan asset", url)
	}
}

// TestResolveVariantPinnedKeptWithoutFloor pins the variant cold start:
// no recorded build → the pinned tag still wins when it serves the
// variant (the pre-v1.11.4 behavior preserved by the wrapper).
func TestResolveVariantPinnedKeptWithoutFloor(t *testing.T) {
	withPlatform(t, "windows", "amd64")
	installResolverFixture(t, resolverFixture{
		exists: func(ctx context.Context, tag string, v AssetVariant) bool {
			return tag == DefaultEngineTag && v == VariantVulkan
		},
		list: func(ctx context.Context) ([]ghRelease, error) {
			return []ghRelease{{TagName: "b99999", Assets: winAssets("b99999")}}, nil
		},
	})

	_, tag, err := ResolveDownloadURLForVariantAtLeast(context.Background(), VariantVulkan, "")
	if err != nil {
		t.Fatalf("cold-start variant resolution: %v", err)
	}
	if tag != DefaultEngineTag {
		t.Fatalf("variant cold start must keep the pinned %s, got %q", DefaultEngineTag, tag)
	}
}
