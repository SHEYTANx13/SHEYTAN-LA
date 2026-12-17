# AGENTS.md — SHEYTAN-LA engineering harness (verified commands first, zero bloat)

Product: local-first AI engineering laboratory — "The model proposes. The tools execute. The laboratory verifies."
One Go runtime authority. UI = adaptive HTML/CSS/vanilla-JS web shell (internal/webshell) served via Wails v3. No second UI toolkit, no Node/npm/TypeScript build pipeline, **no Python anywhere in build/CI/catalog/diagnostic/packaging tooling** (enforced by `internal/archtest`).

## Verified commands (pure Go, zero extra dependencies)

- `gofmt -l cmd internal scripts` — formatting must be empty (pinned toolchain: go1.27.5 per go.mod).
- `go vet ./...` — static analysis.
- `go test ./scripts/... ./internal/archtest/ ./internal/releasecontract/` — fast core: pure-Go CI tools (golden-parity), architecture gates, release contracts.
- `go test -tags headless -count=1 ./internal/...` — full headless suite (Linux/CI default).
- `go test -race -count=1 <changed packages>` — race coverage for every touched package.
- `go run ./scripts/gen-filecatalog` — regenerate docs/architecture/FILE_CATALOG.{md,json} after ANY tracked-file change (freshness gate: TestDocumentationAndCatalogGates).
- `go run ./scripts/gen-testfixtures` — regenerate native/engine/tests/fixtures (byte-parity pinned by its test).
- `govulncheck ./...` — when available.

## Hard boundaries (enforced by internal/archtest, fail closed)

- Domain packages (internal/{agent,approval,calibration,config,coreclient,engine,governor,hardware,llm,memmanager,memory,native,proc,recovery,runtime,sandbox,scheduler,sessions,tools}) NEVER import UI surfaces (internal/{api,webshell,webapphost,webworkspace,presentation,desktop,studio,renderer}) or Wails.
- Production sources NEVER import `experiments/` or retired stacks (fyne/gomobile/qt/go-gui — docs/retired.md; iOS retired; Android arm64 = CGO_ENABLED=0 headless build evidence only).
- File-size ratchet: any .go/.js/.css/.html in cmd/|internal/|scripts/ over 600 lines must be listed in `internal/archtest` `legacyLargeFiles` with its exact count; listed files never grow; the allowlist only ever shrinks (split = remove the entry).
- Zero `.py` files; zero interpreter invocations in `.github/ scripts/ build/ packaging/ native/` (product runtime sandbox allowlists in internal/* are out of scope).
- Security (CSP, loopback, tokens, approvals, path/command safety) is Go-owned; frontend state and model output are never a security boundary.
- Cross-compile rule: when running Go build/CI tools where GOOS/GOARCH/CGO are set for a cross target, clear them for the host tool (`env -u GOOS -u GOARCH -u CGO_ENABLED go run ...`) — scripts/ci/diagnostics-index.sh does this.

## Canonical docs (read, don't duplicate)

README.md — product identity, boot, CLI. docs/ARCHITECTURE.md — layers, boundaries, the ONE UI surface. docs/architecture/CONTENT-INTEGRITY.md — doc/catalog lifecycle contract. docs/architecture/FILE_CATALOG.md — generated file map. docs/TROUBLESHOOTING.md — known failure classes. docs/retired.md — banned stacks/lanes. docs/changelog.md + docs/worklog.md — append-only history (never rewrite history rows).

Local rules that differ: internal/webshell/AGENTS.md (embedded UI assets), native/engine/AGENTS.md (C++/CMake subtree).

Non-negotiables: never weaken/skip a test to pass; never push/PR/tag/release without explicit authorization; never upload notela.md, build evidence or secrets as artifacts; verify every claim on the exact final state.
