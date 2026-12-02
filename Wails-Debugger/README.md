# Wails-Debugger

The Wails reliability layer of the SHEYTAN-LA debugging toolchain
(development update "Stability, Debugging Infrastructure & Feature
Foundations", §3). Package `wailsdebug` — imported as
`github.com/SHEYTANx13/SHEYTAN-LA/Wails-Debugger`.

## What it provides

| Capability | File | Contract |
|---|---|---|
| Event-subscription ledger | `events.go` | Every Wails event subscription is tracked with name + owner + age. `Leaks` finds listeners that stayed registered too long, `Drain` releases one owner's set at teardown, the registry is bounded (512) with counted evictions. Double-unregister is observable, never a panic. |
| Guarded bridge calls | `bindings.go` | `Binding.Call` wraps Go-frontend operations: pre-cancelled contexts fail fast, panicking callees are contained (through the Go-Debugger Guard), outcomes are timed and kept in a bounded history, failures are classified and forwarded. |
| Lifecycle recorder | `lifecycle.go` | Stage transitions (startup, window open/close, shutdown) are timed and recorded; failing stages and slow stages are classified and forwarded; `ShutdownDrain` releases subscriptions and warns (bounded) about leaks. |
| Bridge health | `bridge.go` | Consecutive-failure tracking with ONE deduplicated warning per failure streak — a failing bridge cannot flood the log it reports through. |
| Process defaults | `defaults.go` | One ledger / envelope / recorder / health tracker per process, created lazily without any Wails runtime involvement. |

All diagnostics forward through the Go-Debugger reporter into the
central runtime logger (`internal/logging`), logged with the `[wails]`
category — one forwarding layer, no second logging system.

## Honest limits

- The package observes the Wails integration from OUTSIDE the Wails
  API (the pinned v3.1.0 runtime's verified adapter surface in
  `internal/webworkspace`), so it compiles and tests headlessly.
- WebView-internal console output, compositor/GPU state and the native
  event loop are not observable from Go. Frontend exceptions reach the
  central log through the client exception catcher
  (`/api/logs/client`, `internal/api` + `internal/webshell`).
- Runtime verification of the actual window lifecycle requires the
  hosted desktop lanes (WebView2 / WebKit / WKWebView); the local runs
  cover the toolchain contracts and the Windows cross-build type-check
  of the adapter wiring.

## Integration points

- `internal/webworkspace/wails_adapter.go` (build tag `webworkspace`):
  the secondary-window open path runs under the lifecycle recorder and
  the Go-Debugger panic guard; the adapter's ledger owner drains at
  shutdown; bridge health tracks the open/close outcomes.

## Tests

`go test ./Wails-Debugger/` covers: ledger lifecycle, leak detection
with an injected clock, the eviction bound, drain semantics, guarded
call outcomes (success, error, pre-cancelled context, contained panic),
history bounds, slow-stage reporting with an explicit budget, shutdown
drain warnings, bridge dedup semantics, and the process-default
identity. Forwarding is pinned against a real `logging.Manager` over a
TempDir closed via `t.Cleanup` — the run-46785222957 Windows
sharing-violation rule.
