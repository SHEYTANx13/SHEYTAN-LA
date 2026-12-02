package godebug

import (
	"sync"
	"time"
)

// censusLiveCap bounds the named-goroutine registry. Under a spawn
// storm the registry stays bounded: surplus registrations are counted
// (DroppedRegistrations) and the census stays honest about its own
// coverage instead of growing without limit.
const censusLiveCap = 4096

type censusHandle struct {
	op      string
	started time.Time
}

var (
	censusMu      sync.Mutex
	censusNext    int64
	censusLive    = map[int64]censusHandle{}
	censusDropped int64
)

// censusStart registers a guarded goroutine under its operation name.
// A negative handle means "registry full — untracked" and censusEnd is
// a no-op for it.
func censusStart(op string) int64 {
	censusMu.Lock()
	defer censusMu.Unlock()

	id := censusNext
	censusNext++

	if len(censusLive) >= censusLiveCap {
		censusDropped++
		return -1
	}

	censusLive[id] = censusHandle{op: op, started: time.Now()}
	return id
}

// censusEnd deregisters one guarded goroutine (deferred by GoSafe).
func censusEnd(id int64) {
	if id < 0 {
		return
	}
	censusMu.Lock()
	delete(censusLive, id)
	censusMu.Unlock()
}

// Census snapshots the live guarded-goroutine set: operation name ->
// count. Only goroutines started through GoSafe appear — the census
// measures the toolchain's own coverage, not the whole process.
func Census() map[string]int {
	censusMu.Lock()
	defer censusMu.Unlock()

	out := make(map[string]int, len(censusLive))
	for _, h := range censusLive {
		out[h.op]++
	}
	return out
}

// LiveCount reports how many guarded goroutines are currently registered.
func LiveCount() int {
	censusMu.Lock()
	defer censusMu.Unlock()
	return len(censusLive)
}

// DroppedRegistrations reports how many GoSafe goroutines exceeded the
// census bound and run untracked (coverage honesty, not a leak metric —
// the goroutines themselves run normally).
func DroppedRegistrations() int64 {
	censusMu.Lock()
	defer censusMu.Unlock()
	return censusDropped
}
