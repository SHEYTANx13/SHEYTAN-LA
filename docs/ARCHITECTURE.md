# Architecture

This document states the architecture that **is** implemented and verified in this repository. Future work is owned exclusively by `ROADMAP.md`.

Motto: **“The model proposes. The tools execute. The laboratory verifies.”**

---

## 1. One process, one runtime stack

One Go process owns the runtime (`internal/runtime.Stack`). Every authority is constructed exactly once:

| Authority | Package | Responsibility |
|-----------|---------|----------------|
| Engine lifecycle | `internal/llm` | Managed llama.cpp + native C++ backend under one `llm.Backend` contract |
| Run lifecycle | `internal/api` | Single registry, hub and authoritative state per session; pause/resume keeps one runId |
| Session store | `internal/sessions` | Durable sessions + hot cache bounded by memory manager; v1.11.1: deletion is RECOVERABLE (trash + tombstone → restore; purge is the only permanent destroy, two-step) — see [`architecture/CONTENT-INTEGRITY.md`](architecture/CONTENT-INTEGRITY.md) |
| Tool registry | `internal/tools` | Generation-aware schema cache; custom tools sync into the same registry |
| Scheduler | `internal/scheduler` | Automations and timed tasks |
| Downloader / updater | `internal/updater` | Single download authority + transactional engine install |
| Memory | `internal/memmanager` | Trimmers, run-boundary tracking, cooperative cleanup |
| Policy | `internal/governor` | Resource state, admission envelope, self-model (policy only) |
| AI Systems | `internal/aisystem` | Durable user-owned systems with frozen execution binding |
| Goals | `internal/goal` | Long-horizon UNDERSTAND → PLAN → ACT → VERIFY loop |
| Approvals | `internal/approval` | Deterministic risk classification + one-use decisions |
| Presentation blocks | `internal/presentation` | Versioned block envelope + bounded store; the ONE contract the native shell and the Web Workspace both render from |
| Company data plane (foundation) | `internal/dataplane` | Content-addressed object store + catalog ports for the company-data workstream — library code only, NOT yet constructed by the runtime and without a config flag; the SQL catalog, ingest and search land in the next phase — see [`architecture/DATA-PLANE-FOUNDATION.md`](architecture/DATA-PLANE-FOUNDATION.md) |

---

## 2. Engine & backend

- **Reference backend**: managed llama.cpp server with modern CLI contract (`--cache-type-k/v`, `--flash-attn on|off|auto`) and strict numeric validation that fails *before* process spawn.
- **Native C++ engine** (`native/engine`): supervised alternative path with real generation for validated llama-architecture models and honest incapability fallback. Forward pass uses a resolved weight table built once per model binding; prefill is chunked and cancellation-aware; numerical parity with the serial path is pinned by tests.
- **Transactional updates**: identity manifest + committed state; two-boot idempotency; rollback restores both binary and recorded tag.
- **Typed resolution causes** (v1.11.0): every accelerator resolution carries a machine-readable `reasonCode` (requested-cpu / npu-benchmark-verified / gpu-execution-verified / gpu-selected-pending-verify / backend-unsupported / no-matching-device / no-accelerator-evidence-cpu) next to the human-readable reason — a code never upgrades the evidence state.
- **Execution/evidence ladder** (one shared structure on `/api/engine`):
  ```
  detected → backend-available → device-selected → model-loaded
  → generation-executed → execution-evidence → verified
  ```
  Device enumeration never equals verified execution. GPU claims obey the strict separation: detected ≠ available ≠ selected ≠ executed ≠ verified.

---

## 3. Desktop (one-Go-UI)

The product desktop is a **single Go executable**:

- Core (policy/orchestration authority) + the adaptive web shell (`internal/webshell`) rendered in the primary window by the Wails v3 web workspace host (`internal/webworkspace`, run 45634345922 update). The packaged desktop shell dials NO named pipe: the shell and the core's HTTP API share ONE loopback origin through the served asset+API handler (`transport=same-origin-http`), under the shell's same-origin CSP. The Fyne shell (`ui/fyne`) is RETIRED — see [`retired.md`](retired.md); passages below that name it describe the retired surface.
- Transports: (1) the desktop shell uses the ONE same-origin served handler (no extra port, no second IPC layer); (2) the auxiliary per-user local IPC channel `internal/localipc` — Unix domain socket (SO_PEERCRED) on Linux/macOS, named pipe (current-user DACL + post-connect SID check) on Windows, authenticated versioned handshake — remains the dial for command-line and headless clients (`internal/localipc.DialContext` is the ONE canonical client dial; integration tests drive the production CoreClient against the real `localipc.Serve` endpoint on both platforms). Browser/headless serving modes bind the HTTP/WebSocket API to 127.0.0.1 only.
- Handshake: strict `sheytan-ipc/1` + ephemeral key header on every request; a wrong key or mismatched protocol is a typed refusal, never a fallback.
- IPC observability (v1.11.1 maintenance): the desktop bootstrap writes STRUCTURED handshake records to app.log — success names the protocol, core version and transport (`windows-named-pipe` / `unix-domain-socket`); failure and first-refresh errors are logged with the transport identity. The endpoint path (account-derived on Windows) and the key are never logged. The shell status surface shows Connecting / Connected / Disconnected with the actionable error and a single-flight Retry action.
- No TCP listener, no embedded web frontend, no Qt runtime, no React/Vite.
- Launcher (`internal/desktop`) owns the full lifecycle: bind IPC → render the web-shell window → clean teardown on close/signal.
- **One shutdown coordinator** (v1.11.1 maintenance pass, run 43008361835): the user's window close, SIGINT/SIGTERM and programmatic closes all funnel through one idempotent running→closing→closed coordinator; teardown is bounded (deadline-bounded activity-pump drain, workspace listener release) and a deadline-exceeded teardown is recorded INCOMPLETE — never graceful. The core/IPC servers close in reverse order after the UI closes.
- **Startup phase telemetry** (`internal/startup`): one monotonic recorder measures every bootstrap phase (config, migrations, logging, core, IPC, UI shell, first view, first-interactive, handshake, sessions, background readiness, shutdown) with sanitized stable fields only; the summary lands on stderr even when no data root is ever created. Controlled diagnostic mode `SHEYTAN_STARTUP_DIAGNOSTICS=1` adds JSON records to stdout (CI smoke capture).
- **Responsive size-class policy** (v1.11.1 maintenance pass): one `sizeClassFor` function resolves compact <600 / medium 600–899 / desktop 900–1279 / wide ≥1280 logical canvas units; navigation derives from it (top strip + More menu / compact rail / persistent wide rail). The full logical-size matrix and five structural goldens are pinned by tests; a real-window resize smoke walks the matrix under Xvfb in CI.
- Behavioral contracts (zero-session send, session-list generation guard, live streaming that cannot wedge, reasoning ladder, settings IA) are pinned by Go tests — the shell contract suite under `internal/webshell`, the headless API suites under `internal/api`, and the desktop lifecycle tests under `internal/desktop` (the retired Fyne suite moved to git history with the `ui/fyne` tree, 2026-11-29).
- Linux desktop smoke runs the real binary under Xvfb in CI (launch/soak/SIGTERM smoke plus the resize-matrix smoke).
- **Button-fit + one-column compact layout** (v1.11.1 maintenance): every action label is short with its explanatory detail in an adjacent wrapped caption; card captions wrap inside the cards (`cardFit` — `widget.NewCard` subtitles never wrap and clipped at compact widths); the chat/agent views use an adaptive dual pane that stacks the session/goal list above the conversation below the 600-unit breakpoint (the documented compact one-column contract). `TestButtonFitMatrix` walks every destination at every representative logical size asserting no compressed buttons, no out-of-bounds rigid controls and no unreachable actions.
- **Windows gate semantics** (v1.11.1 maintenance): a hosted Windows pass requires the named-pipe CoreClient integration test AND a launch smoke that observes the window AND the successful-handshake record AND a real core read AND logging persistence AND a graceful close; force-termination is a failure, never a pass.
- **Renderer convergence → the ONE web shell (2026-11-29 state):** the shared design-token catalog `internal/theme` (six WCAG-contrast-gated themes incl. Hellish as the premium default; JSON form for web surfaces) is the ONE theme authority, mirrored as CSS custom properties by the adaptive web shell (`internal/webshell`) — the production UI rendered by the Wails v3 web workspace host on every desktop platform. The renderer registry `internal/renderer` (truthful manifests, maturity, per-platform verification, capability truths) now carries exactly two identities: the retired Fyne record (truthful history) and the production Wails Web Workspace; the Go-Gui and GoGPU-UI engines were REMOVED from the tree in the 2026-11-29 owner-directed removal (`retired.md`) and their ids survive only as stable names. The workspace registry carries the eleven primary destinations (Chat, Multi-Agent, Workspace, Coding Lab, Automation, System, **Mesh Computing**, Settings, 3D Studio, **GUI Asset Creator**, Engines) plus the utility surfaces (History, Models, My Tools, **Builder Blueprint**, Logs); the shell contract test pins the ids AND the order on both sides. Since the run-46342626805 UI update the shell also carries a build-time TypeScript layer (`internal/webshell/src`, strict `tsc` + pinned esbuild, compiled outputs committed and digest-pinned by the contract suite — Node never runs at app runtime or in CI), the **screen adaptation system** (`js/screen.js`: the shell reads the live viewport band, orientation, pointer kind, hover capability, reduced-motion/contrast/color-scheme preferences, device pixel ratio and on-screen keyboard height from the actual WebView and publishes them as `data-*` attributes plus the per-tab `data-csize` container band and the `sheytan:screen` event — one width classification with `webshell.ResolveClass`), the **Mesh Computing workspace** (read-only `/api/mesh` over the runtime stack's mesh authority — payload/result bytes excluded by construction), and the **in-shell 3D Studio stage** (read-only `/api/studio/topology`, same-origin, rendered through the ONE vendored Three.js runtime with a strict WebGL2 probe and a complete textual equivalent).

### 3.1 Hybrid presentation: on-demand Web Workspace

The native shell remains the primary surface for navigation, forms, approvals, run controls and diagnostics. Content kinds that benefit from browser-grade rendering (markdown, code, diffs, tables, chart specifications) can additionally be opened in the **Web Workspace** (`internal/workspace`) — an on-demand, browser-hosted read-only viewer:

- **One contract**: the runtime issues versioned `presentation.Block` envelopes (kinds: text, status, markdown, code, diff, table, chart-spec, artifact, 3d) into ONE bounded Go-owned store. One block ID maps to one logical artifact; invalid payloads are refused with typed errors and the native rendering is unaffected.
- **Deterministic selection**: `presentation.SelectSurface` is a pure function of the kind — never model-directed, never re-decided per token. The primary shell (the adaptive web shell) ALWAYS renders first; the Workspace is additive.
- **Safe degradation**: unknown kinds are accepted flagged with a typed degrade record and render as raw data — never a blank or crashed session.
- **Security boundary** (same family as the 3D Studio): 127.0.0.1 ephemeral bind, per-launch 256-bit fragment token (never logged, never in page HTML), strict CSP, allow-listed embedded offline assets, GET-only read endpoints, all DOM text via `textContent` — model output is data, never trusted HTML.
- **No second authority**: the Workspace is a viewer over the presentation store, like the Studio is a viewer over the topology. It holds no session store, no tool registry, no permission system, and (in this slice) exposes zero command endpoints.
- The desktop shell deliberately does not embed a web runtime; an embedded webview was not verifiable on both desktop targets in the shipping timebox. The browser the user already trusts hosts the page — a documented decision, not a hidden limitation.

---

### 3.2 Log catcher (observability)

`internal/logging` owns every sink under `<data-root>/logs/` (`app.log`, `tools.jsonl`, `llm.jsonl`, `crashes/`):

- Boot order: bootstrap logger (stderr + bounded memory) → runtime-data migrations → canonical sinks open → session banner → one startup record naming the resolved log directory and active sinks → bootstrap replay.
- Sink health is observable (`Manager.Health`): a failed or nil app sink never silently discards events — lines are preserved in a bounded emergency ring, surfaced on rate-limited/deduplicated stderr, and reported through `/api/logs` (`dir` + `sinkHealth`) so the Logs panel and Settings diagnostics show the resolved directory, fallback state and sink problems honestly.
- Partial sink opens roll back (every opened handle closed, errors joined); rotation and JSONL write failures are reported; `Close` writes its own outcome record and returns joined errors from every sink.
- If the configured logs directory cannot be opened, a documented per-user private fallback (`os.UserCacheDir()/SHEYTAN-LA/logs`) is used after the primary failure is recorded — the fallback is announced in the startup record, never presented as the canonical sink. The bootstrap stderr + memory logger remains the last resort.

## 4. Session & run lifecycle

```
POST /api/run → register (one registry entry + hub + runLive)
→ phases: preparing → thinking → generating → finalising
→ terminal: done | error | aborted → registry release
```

- Publisher stamps every activity with a monotonic per-run sequence and folds it into `runLive` before broadcast.
- Engine variant transactions refuse an active run at two points: early read-only check (claim-free) and the destructive boundary (atomic claim + live-run verdict).

---

## 5. Runtime Governor

Fed by the single live-pressure monitor (one sampler, one cadence).

- **Resource state** — measurable reality with explicit unknowns, including current inference workload footprint.
- **Envelope** — what may be admitted / what should be reduced.
- **Admission** — model loads and heavyweight work are gated against a resident budget; unknown facts refuse conservatively.
- **Self-model** — verified facts with provenance, exposed on `/api/governor`.

Critical pressure → cooperative cancellation of active runs (never process killing).

---

## 6. Data, tools & skills

- **dataAnalysis** — single pure-Go authority: load (CSV/TSV/JSON + type inference), analyze, aggregate, join, quality, export. Byte-for-byte deterministic; 256 MB input bound; no external engine or SQL surface.
- **Skills** — JSON store + Markdown SKILL.md packages with progressive disclosure and token-budgeted injection.
- **Tools** — one registry; custom tools, Coding Lab, sandbox, browser, Net Search, repository navigation (`repo_nav`) all share the same path-safety and approval authority.

---

## 7. AI System Builder & Goal engine

- **AI System** — durable, user-owned object (CRUD, clone, export/import, activation). Execution binding is frozen at run start; mid-run edits cannot mutate a running configuration.
- **Goal engine** — checkpointed UNDERSTAND → PLAN → ACT → VERIFY loop with turn budget, bounded replans, terminal goals that stay terminal, and boot recovery that never falsely marks a goal running.
- **Approvals** — deterministic risk classification from tool identity + normalized arguments; one-use decisions bound to exact call identity.

---

## 8. Optional 3D Studio

Read-only live topology viewer (host, engine, Governor, sessions, tools). Loopback-only server, per-launch 256-bit fragment token, strict CSP, embedded Three.js, zero commands. Full contract: `docs/3dstudio.md`.

---

## 9. Engineering invariants

- One authority per concern.
- No sleep-based correctness; tests synchronize on authoritative state.
- Build success ≠ runtime proof; CI ≠ physical-host proof.
- Hardware detection is never reported as execution evidence.
- Numeric/unsupported engine arguments fail before process spawn.
- Codename-removal gate stays enabled.
- Performance claims require measurements made on this codebase.

## 10. Engineering harness (2026 layer)

- **100% pure-Go build/CI tooling** — every repository-owned build, CI, diagnostic, catalog and packaging step runs on the Go toolchain only. The two retired interpreter tools (`scripts/ci/go-build-jsonl-diagnose.py`, the native-engine fixture generator) and the two inline interpreter steps in `codeql.yml`/`diagnostics-index.sh` were converted to the stdlib-only Go tools `scripts/ci/gobuildjsonl`, `scripts/ci/codeqlalertreport`, `scripts/ci/citool` and `scripts/gen-testfixtures`, each with golden-parity tests captured from the retired implementations (the fixture generator pins BYTE parity with the committed fixtures). `internal/archtest` enforces the contract under `go test ./...`: zero `.py` files, zero interpreter invocations in `.github/ scripts/ build/ packaging/ native/`.
- **Agent harness** — root `AGENTS.md` (verified commands, boundaries, canonical-doc links, ≤80 lines) plus nested harness files only where local rules differ (`internal/webshell/`, `native/engine/`); an optional `Taskfile.yml` exists strictly as a thin wrapper over the documented pure-Go commands (the `task` binary is never required by CI or AGENTS.md).
- **Architecture gates** (`internal/archtest`, stdlib-only, cross-platform): domain packages never import UI surfaces or Wails; production sources never import `experiments/` or retired stacks (docs/retired.md). All path matching is separator-invariant (`filepath.ToSlash`), so the gates behave identically on Windows and Unix (the five CI platforms). File-size discipline is advisory (no mechanical line-count budget).

---

*Living architecture truth table. Describes only what is implemented and verified. Direction → `ROADMAP.md`. Release history → `changelog.md`.*
