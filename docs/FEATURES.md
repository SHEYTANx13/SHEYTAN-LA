# Features

This document is the single feature inventory. A feature is listed under **Implemented** only when its source lives in the tracked tree at HEAD **and** a deterministic test or CI gate in this repository evidences it. Documentation alone never implements a feature. `changelog.md` stays the only release history and `ROADMAP.md` stays the only direction document.

Hardware claims use five distinct classes everywhere: hardware **detected** (a probe found it) ≠ **available** (usable) ≠ **selected** (chosen for a run) ≠ **executed** (a run actually drove it) ≠ **verified** (a hosted green gate proves the outcome).

---

## Implemented features

### Core runtime & agent
- Long-horizon Goal engine — durable checkpointed UNDERSTAND → PLAN → ACT → VERIFY loop with turn budget and bounded replans
- Goal store durability — atomic file store, reload contract, boot recovery (never falsely running)
- Terminal settlement guard — a terminal goal can never be re-classified by a late drive settlement
- Drive registry — atomic single-flight admission, generation-owned cleanup, reservation retention across cancel
- Approval parking — ask-all systems park at the acting boundary with a durable pending call; decisions are one-use and bound to the exact canonical action identity
- Frozen AI-System revision binding — goals run against their frozen system revision; revised systems fail typed instead of silently substituting
- One-authority runtime: single engine lifecycle, run registry, session store, tool registry, scheduler, downloader, memory manager, Runtime Governor

### Open agent surface — API + MCP (local and online agent work combined)
- MCP server support — SHEYTAN-LA is a Model Context Protocol SERVER (`internal/mcpserver`): desktop MCP hosts and online agents connect over JSON-RPC 2.0 on BOTH transports, stdio (`mcp-serve`, line-delimited — the transport local MCP hosts speak) and HTTP (`POST /mcp` on the core mux — the transport online agents speak), with protocol-version negotiation (2024-11-05 baseline, newer dated offers echoed when supported), typed JSON-RPC errors, notifications never answered, a 1 MiB message bound and a 32 KiB tool-result cap identical to the client side
- Deny-by-default MCP tool surface — read-only tools (`core_health`, `sessions_list`, `session_read`, `models_list`, `tools_list`) return REAL core data through the ONE in-process core mux (no second transport, no duplicated validation, path-shaped session ids refused before the core is touched); the ONE mutating tool (`run_prompt`: explicit-session prompt + bounded settle wait, honest run identity on timeout) exists only when the owner allows it (`mcpAllowRunPrompt` / `SHEYTAN_MCP_ALLOW_RUN_PROMPT`) and is invisible AND uncallable otherwise
- Authenticated API surface — `apiToken` (or `SHEYTAN_API_TOKEN`) turns the headless serve mode into a token-authenticated API+MCP endpoint: every `/api`, `/ws` and `/mcp` request must present the token (`Authorization: Bearer` or `X-SHEYTAN-API-Key`), compared in constant time over SHA-256 digests (no length leakage), refusals carry `WWW-Authenticate` and never echo credential material; the desktop localipc endpoint is NEVER wrapped (its identity contract is the per-user pipe/socket + handshake key); the token is redacted from every config API response
- Real tensor facts on every model card — the GGUF tensor-table layer was REWRITTEN from the C++ native engine into Go (`internal/llm/gguf_tensors.go` + the card walk): bounds-checked tensor-table parsing, the exact ggml_nbytes byte estimation for every known GGML type, data-section validation against the file, overflow-checked derived parameter count; `/api/models` now reports `tensorCount` and `weightsBytes` (the on-disk weights alone) alongside file size

### Desktop (the adaptive web shell, rendered by the web workspace host)
- ONE production desktop UI: the adaptive web shell (`internal/webshell`) rendered in the primary window by the Wails v3 web workspace host — no second UI toolkit; the registry IA is contract-pinned on both the Go and JS sides (`internal/webshell` contract suite)
- Same-origin CSP shell (`default-src 'self'`, no remote origin anywhere in the assets — pinned by the CSP scan) with security headers beyond the policy, a boot splash that cannot trap the operator (first healthy core read + 6s safety timeout), first-paint skeletons and `aria-busy` in-flight states
- Composer attachments — the paperclip streams picked files through the core's staging pipeline (`internal/api/attachments.go`: validate → safe staging → inspect → chunk → cache), removable chips render name + size, and the staged ids travel on `/api/run` as `attachmentIds`; the association lands in the session context (E2E-verified against a live core, 2026-11-29)
- Model selection from every working surface — composer dropdown (chat), Models header selector, and the Workspace model-files explorer with per-file Select actions; `.gguf` import through the core's native platform picker (`/api/models/import/pick`); all selection flows drive the ONE `/api/models/select` chain (analyze → configure → load → verify)
- LM Studio-style per-model load options — 27 validated knobs across hardware & context (context length, batches, threads, GPU offload layers, flash attention, KV-cache quantization, mlock, cache reuse, batch threads, GPU auto-offload posture, performance mode, projector offload) and sampling (temperature, top-P/K, min-P, max tokens, seed, repeat penalty/last-N, presence/frequency penalties, mirostat trio, stop), every row a real `/api/config` field; the core refuses invalid values with the exact rule (E2E-verified: `repeatPenalty=0` refused, stored value untouched)
- Operator-owned appearance — independent text-size (0.85–1.5) and icon-size (0.85–1.5) scales from Settings → Appearance + the topbar A−/A+ cluster, persisted in `localStorage`, applied before first paint through the `--font-scale`/`--icon-scale` tokens; touch floors and spacing never scale
- Command palette (Ctrl+K) — navigation + global commands over the registry, dialog-modal, Escape closes, arrow-key selection
- Engine truth surface — managed engine state, rediscovery, and the USER-CONTROLLED update check against the official ggml-org/llama.cpp releases with live download progress (read-only check, honest offline/no-asset/error classes)
- Token authority — the WCAG-contrast-gated theme catalog (`internal/theme`) is the ONE token source; the shell's hellish composition mirrors it role-for-role
- Zero-session Send — a usable zero-session state; Send creates and activates a session
- Live streaming that cannot wedge (triple-boundary flush + server-side conflation-aware queue)
- Four-level reasoning-depth control (Low / Mid / High / Ultra) with real numeric thinking-token budgets
- Driver truth + update check — the System surface renders each detected adapter (vendor, name, driver version, VRAM) with its official vendor driver-update surface in the `/api/environment` payload (`gpuView`/`driverUpdateFor`, unit-tested incl. the JSON field-shape contract); the app never installs OS drivers itself
- Quiet background polling — the download progress poll runs only on the Engines surface or while a download is in flight; pollers never toast (failures surface once, on user-initiated actions)
- Screen adaptation system — the shell READS its real presentation environment (`internal/webshell/src/screen.ts` → `/js/screen.js`, build-time compiled): live viewport band, orientation, pointer kind, hover capability, reduced-motion/contrast/color-scheme preferences, device pixel ratio and the on-screen keyboard height, published as `data-*` attributes + the `sheytan:screen` event + the per-tab `data-csize` container band (one width classification with `webshell.ResolveClass`; keyboard lift for the last input on touch devices)
- Mesh Computing workspace — the read-only mesh surface: `/api/mesh` serves the runtime stack's mesh authority (availability, owner enabled/started state, role, sanitized job summary, recent jobs) with job payload/result bytes excluded by construction in the mesh package; the tab leads with an honest lifecycle sentence (mesh is disabled by default — the owner's explicit enable turns anything on), and its 15 s poll runs only while the tab is active AND the document is visible
- In-shell 3D Studio stage — the Studio workspace renders the read-only topology from `GET /api/studio/topology` (same-origin, GET-only, no-store, bounded, `Topology.Validate()` fail-closed) through the ONE vendored Three.js runtime with a STRICT WebGL2 probe (no WebGL1 fallback — unsupported since r163), a complete textual equivalent, bounded render counts, DPR cap 2, render-on-demand (no permanent loop) and full dispose on tab exit / context loss; the loopback browser viewer remains the documented secondary destination
- TypeScript shell layer — `internal/webshell/src` strict TS compiled at BUILD TIME by ONE pinned esbuild (`internal/webshell/build.mjs`), outputs committed and digest-pinned by the webshell contract suite (editing a source without rebuilding fails the Go gate); Node/npm never run at app runtime or in CI; the shell ↔ TS boundary is ONE `sheytan:view` activation event plus the `sheytan:screen` state event
- Optional 3D Studio (standalone viewer) — read-only live system topology map (loopback-only, per-launch token, strict CSP, embedded Three.js) — now the SECONDARY destination beside the in-shell stage; its capability probe requires WebGL2 (corrected from the old `webgl || webgl2` answer that would report success and then throw inside the r187 renderer)
- GUI Asset Creator — model-authored SVG marks, UI kits, web components, 3D scenes and code-only looping video, reviewed through the automatic quality gate, live-editable in the shell and exportable at 4K (the core owns every refusal)
- Builder Blueprint — the 0-to-100 build guide rendered from the core's step registry with progress tracking
- Hybrid presentation contract — versioned, bounded, kind-validated block envelopes (`internal/presentation`) with deterministic surface selection and safe degradation of unknown kinds
- On-demand Web Workspace — browser-hosted read-only rich viewer (`internal/workspace`: markdown/code/diff/table/chart-spec), loopback-only bind, per-launch fragment token, strict CSP, offline embedded assets, zero command endpoints
- Native settled-artifact card (Chat + Agent) — the latest settled rich block surfaces in the native shell with a short excerpt, the truthful Workspace state, and an Open-in-Workspace action; stale references degrade visibly and the entry stays non-actionable until a settled artifact exists

### Inference & hardware truth
- Managed llama.cpp inference with modern CLI contract and strict numeric-argument validation before spawn
- Native C++ engine path with real generation for validated llama-architecture models and honest fallback (the C++ host builds green and passes its full CTest suite on the current tree; its GGUF tensor layer is now ALSO implemented in Go for the card surface — Go-primary migration in progress, C++ stays the optional supervised compute path)
- Execution/evidence ladder: `detected → backend-available → device-selected → model-loaded → generation-executed → execution-evidence → verified`
- Typed resolution causes — every accelerator resolution reports a stable machine-readable `reasonCode` alongside the human-readable reason; a code never upgrades the evidence state
- AUTO GPU posture contract with honest separation of detection from execution
- Fastest-safe inference preference (default ON, one Settings opt-out) — speed-priority weighting INSIDE the ONE recommendation authority, always within measured memory/GPU limits; MANUAL mode is never overwritten (v1.11.1)
- Engine variant matrix reconciled against official upstream evidence — Windows x64+ARM64 Vulkan ZIP provisioning; Linux/darwin stay honestly CPU-tag-only (upstream .tar.gz not consumed by the ZIP transaction) (v1.11.1)
- Runtime Governor policy loop with resource state, envelope, admission, and self-model

### Data, tools & memory
- Deterministic `dataAnalysis` authority (analyze / aggregate / join / quality / export) — pure Go, in-process, 256 MB bound
- Skills system (JSON + Markdown SKILL.md packages with progressive disclosure)
- Repository indexing and deterministic navigation (`repo_nav`)
- Net Search, browser, sandbox, custom tools, Coding Lab, automations
- Memory, recall, and continuum machinery

### CI & packaging
- ONE platform-build workflow (`.github/workflows/build.yml`) with the FIVE-target matrix — Windows x64, Linux x64, macOS arm64/x64, Android arm64 (the headless cross-compile, a build-evidence lane; no APK, no on-device claim) — plus the consolidated one-file run-log collector and the per-run errors/warnings report artifact
- ONE CodeQL workflow (`.github/workflows/codeql.yml`) — four analyze legs (actions/cpp/go/javascript-typescript), the OPEN-alert report artifact, and open-alert RECOGNITION: an open alert is reported, never a red gate (2026-11-29 owner directive); a broken report still fails closed. The python leg and every python build/CI tool left the repo (pure-Go `scripts/ci/*` tools run the diagnostics and the alert report)
- Portable archives only — no installers are produced
- Consolidated one-file run-log artifact on every CI run (stable artifact names — run-attempt suffixes retired; reruns replace the same name via overwrite; attempt stays report-internal metadata)

---

## Coming features

Only items tracked in [`ROADMAP.md`](ROADMAP.md) at HEAD, in its wording and order, with its evidence labels.

**Current / future boundary (D-planned)**
- Automatic sub-agent fan-out from the goal runner
- Protected-evaluation anti-hack guard
- MCP runtime wiring into the tool registry
- Oversized-output spool handles
- Native-engine forward-pass arithmetic optimization (SIMD batched)

**Future — not implemented**
- Universal Agent / controlled computer-use layer
- AI Learning & Evaluation framework (suites, baselines, promotion by measured evidence only)
- Advanced Model Intelligence (multi-model routing, specialist models, dynamic pools)
- Full SHEYTAN Local AI Platform end-state (scalable workers, mature multi-run orchestration, portable systems)

---

## Verification map and maintenance rule

- **Go evidence**: `go test -race` on critical packages, broad `go test ./internal/...`, `go vet`, `gofmt -l cmd internal scripts` — all green at HEAD.
- **TypeScript evidence**: `tsc --noEmit` (strict) over `internal/webshell/src` plus the pinned esbuild build whose committed outputs and sources are SHA-256-pinned by the webshell contract suite (`TestShellTSBuildManifest`) — the Go gate runs on every `go test ./internal/webshell/` with no Node required.
- **CI evidence**: `.github/workflows/build.yml` and `.github/workflows/codeql.yml` gates; the annotations and accounting line are the anonymous run-page contract.
- **Hardware claims**: the engine pipeline reports detected/available, the config selects, a run executes, and only a hosted green gate verifies.
- **Maintenance rule**: a line moves from “Coming” to “Implemented” only when the source **and** the test/CI evidence exist at HEAD. This file is never a second roadmap and never carries release history.
