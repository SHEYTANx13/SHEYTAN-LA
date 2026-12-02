// Package wailsdebug is the Wails reliability layer of the SHEYTAN-LA
// Wails-Debugger toolkit (development update "Stability, Debugging
// Infrastructure & Feature Foundations", §3).
//
// The Wails surface in this repository is deliberately small: the
// managed-secondary-window adapter in internal/webworkspace (build tag
// `webworkspace`) on the pinned v3.1.0 runtime. The toolkit observes and
// guards that surface from OUTSIDE the Wails API — an event-subscription
// ledger, guarded binding/bridge calls, a lifecycle stage recorder and
// bridge health — so the package compiles and tests headlessly and none
// of its guarantees depend on WebView availability. The adapter wires it
// in (panic guard + lifecycle + ledger drain), which also keeps the
// verified API surface limited to symbols the adapter already proves.
//
// Honest limits: WebView-internal console output, compositor/GPU state
// and the native event loop are NOT observable from Go. Frontend
// exceptions reach the central runtime log through the client exception
// catcher (`/api/logs/client`, internal/api + internal/webshell), not
// through this package.
//
// All diagnostics forward through the Go-Debugger reporter
// (github.com/SHEYTANx13/SHEYTAN-LA/Go-Debugger) into the central
// runtime logger — one forwarding layer, the `[wails]` category, no
// second logging system, no unbounded state.
package wailsdebug
