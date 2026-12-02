package wailsdebug

import "sync"

// The package-level defaults the application adapter uses: ONE ledger,
// ONE binding envelope, ONE lifecycle recorder and ONE bridge-health
// tracker per process, created lazily so no WebView or Wails runtime
// involvement is required at construction. The adapter
// (internal/webworkspace/wails_adapter.go, build tag webworkspace) and
// any future event or binding surface share these instances so the
// diagnostic state stays coherent across the whole integration.

var (
	defaultsOnce     sync.Once
	defaultLedger    *EventLedger
	defaultBinding   *Binding
	defaultLifecycle *Lifecycle
	defaultBridge    *Bridge
)

func initDefaults() {
	defaultsOnce.Do(func() {
		defaultLedger = NewEventLedger()
		defaultBinding = NewBinding()
		defaultLifecycle = NewLifecycle(defaultLedger)
		defaultBridge = NewBridge()
	})
}

// DefaultLedger returns the process-wide event-subscription ledger.
func DefaultLedger() *EventLedger {
	initDefaults()
	return defaultLedger
}

// DefaultBinding returns the process-wide guarded-call envelope.
func DefaultBinding() *Binding {
	initDefaults()
	return defaultBinding
}

// DefaultLifecycle returns the process-wide lifecycle recorder.
func DefaultLifecycle() *Lifecycle {
	initDefaults()
	return defaultLifecycle
}

// DefaultBridge returns the process-wide bridge-health tracker.
func DefaultBridge() *Bridge {
	initDefaults()
	return defaultBridge
}
