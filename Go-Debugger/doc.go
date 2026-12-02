// Package godebug is the Go reliability layer of the SHEYTAN-LA
// Go-Debugger toolkit (development update "Stability, Debugging
// Infrastructure & Feature Foundations", §2).
//
// Scope: practical, idiomatic Go — panic containment for guarded calls
// and background goroutines, bounded stack capture, severity
// classification (warning / recoverable / critical / diagnostic), a
// named-goroutine census with bounded state, timed self-checks, and ONE
// forwarding path into the application's central runtime logger
// (internal/logging). It is an enhancement layer around the language,
// not a language modification: no reflection tricks that break under
// inlining, no reimplementation of standard-library features, and no
// promise that every feature of another language can be reproduced in
// Go.
//
// Every diagnostic flows through the Report* functions into
// logging.Default() — the same sink the API error catcher and the client
// exception catcher already share — so the central runtime log receives
// diagnostics from every layer without a second logging system. The
// reporter is recursion-guarded: a sink fault raised while reporting is
// dropped to a bounded stderr line instead of re-entering the sink.
// Nothing here waits unbounded, nothing grows without a bound, and only
// failure metadata (message, subsystem, operation, bounded stack) is
// forwarded — never secrets or user content.
package godebug
