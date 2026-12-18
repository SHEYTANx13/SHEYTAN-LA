package api

// engine_update_pollcache_test.go — Bug B (2026-12-18), layer two: the
// check surface must serve a stored outcome within engineCheckCacheTTL
// instead of resolving upstream on every poll (the operator's app.log
// recorded ~147 api.github.com attempts at ~1.5s intervals after a 403).
import (
	"context"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/updater"
)

func TestEngineUpdateCheckServesCachedOutcomeWithinTTL(t *testing.T) {
	server, srv := newEngineUpdateTestServer(t, "b12031", []updater.ReleaseListEntryForTest{
		{Tag: "b12032", Assets: []string{hostCPUAsset(t, "b12032")}},
		{Tag: "b12031", Assets: []string{hostCPUAsset(t, "b12031")}},
	})

	first := getEngineUpdateCheck(t, server)
	if first.Status != "update-available" {
		t.Fatalf("first resolution: status = %q, want update-available", first.Status)
	}

	if at := srv.lastEngineCheckAt.Load(); at == 0 {
		t.Fatal("a stored check outcome must stamp the poll-cache clock")
	}

	// Change the release source: a fresh resolution would now report a
	// DIFFERENT outcome. Inside the TTL the cached outcome must be served
	// untouched (that is the anti-storm contract).
	restore := updater.SetReleaseListEntriesForTest([]updater.ReleaseListEntryForTest{
		{Tag: "b12031", Assets: []string{hostCPUAsset(t, "b12031")}},
	})
	defer restore()

	cached := srv.liveEngineUpdateCheck(context.Background())
	if cached.Status != "update-available" || cached.LatestTag != "b12032" {
		t.Fatalf("poll cache must serve the stored outcome inside the TTL, got %q/%q", cached.Status, cached.LatestTag)
	}

	if cached.CheckedAt != first.CheckedAt {
		t.Fatalf("cached outcome must be the stored resolution (checkedAt %q vs %q)", cached.CheckedAt, first.CheckedAt)
	}

	// Outside the TTL the poll cache expires and the fresh resolution
	// (which now sees the changed release list) takes over.
	srv.lastEngineCheckAt.Store(time.Now().Add(-2 * engineCheckCacheTTL).Unix())

	fresh := srv.liveEngineUpdateCheck(context.Background())
	if fresh.Status != "current" {
		t.Fatalf("expired cache must resolve fresh, got %q (want current against the changed list)", fresh.Status)
	}
}
