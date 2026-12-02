# Go-Debugger

The Go reliability layer of the SHEYTAN-LA debugging toolchain
(development update "Stability, Debugging Infrastructure & Feature
Foundations", §2). Package `godebug` — imported as
`github.com/SHEYTANx13/SHEYTAN-LA/Go-Debugger`.

## What it provides

| Capability | File | Contract |
|---|---|---|
| Panic containment | `panic.go` | `Guard` converts a recovered panic into a typed error; `GoSafe` runs named background goroutines whose panics cannot kill the process; `Capture` + `BoundedStack` bound every record (16 KiB stack cap, explicit truncation marker). |
| Severity classification | `classify.go` | `ClassifyError` / `ClassifyPanic` map failures onto the four diagnostic classes (warning / recoverable / critical / diagnostic). Cancellation and the explicit `ErrControlledAbort` sentinel are recoverable; unexpected panics are critical — fail-closed. |
| Central-log forwarding | `report.go` | `ReportWarning` / `ReportRecoverable` / `ReportCritical` / `ReportDiagnostic` / `ReportPanic` forward into the central runtime logger (`internal/logging`) — the ONE shared sink. `ReportPanic` routes through the logger's crash catcher (`data/logs/crashes/crash-*.log` + the app.log ERROR line) without duplicate records. Recursion-guarded: a sink fault while reporting falls to one bounded stderr line. |
| Goroutine census | `goroutine.go` | Every `GoSafe` goroutine registers under its operation name; `Census` / `LiveCount` expose the live set; the registry is bounded (4096) and overflows are counted, never hidden. |
| Timed self-checks | `checks.go` | `RunChecks` runs named checks concurrently under one budget; hung checks fail explicitly with a stated goroutine abandonment; results are deterministic (name-ordered). |

## What it does not do

- No modification of the Go language or runtime, no reflection tricks.
- No second logging system — diagnostics only travel through
  `internal/logging`; the central logger keeps its redaction, rotation,
  sink-health and crash-file contracts.
- No unbounded buffers, retries, or waits anywhere in the package.

## Integration points

- `internal/webworkspace` (`wails_adapter.go`): the Wails secondary-window
  open path runs under `godebug.Guard` — a panic in the WebView window
  creation path is contained, classified and forwarded to the central log
  instead of taking the desktop host down.
- `cmd/diagnostics.go`: the `diagnostics` command runs the toolkit's
  self-checks (`RunChecks`) and includes the JSON result in the exported
  diagnostics bundle.
- `Wails-Debugger/`: the Wails toolkit forwards its diagnostics through
  this package's reporter — one forwarding layer, no duplicate plumbing.

## Tests

`go test ./Go-Debugger/` covers: panic capture and containment, severity
classification (table-driven), stack bounding, reporter forwarding and
level mapping (pinned against a real `logging.Manager` over a TempDir,
closed via `t.Cleanup` — the run-46785222957 Windows sharing-violation
rule), the recursion guard, the census lifecycle and bound, and
`RunChecks` pass/fail/timeout behavior.
