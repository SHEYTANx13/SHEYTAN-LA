# AI Notes — Current Technical Hand-Off

**This is the only file AI agents freely update.** It carries the
current working state an agent needs BEFORE reading code: live
constraints, blockers, known evidence and the next actionable step.
It is a snapshot, not a diary — per-session narratives, per-run recaps
and finished task lists live in git history and
[`changelog.md`](changelog.md). Do not append a new diary entry each
session; rewrite this note so it stays true.

---

## CURRENT HANDOFF — 2026-12-19 run-50263048342 all-lane gate fixed (rate-limit clock skew) + windows-x64 gate-test re-audit (this supersedes the handoffs below)

Branch: local task branch on a clean clone of main HEAD `52614d6` (the run-50263048342 tree); nothing committed or pushed — the staged working tree carries the run. Read this before touching `internal/updater/ratelimit.go`, `internal/updater/ratelimit_test.go`, `internal/updater/updater.go` or `internal/api/selection_gate_wait_test.go` (that test file is contract — never weaken).

**What changed and why (root cause, not symptoms):**
- `TestCheckGitHubRateLimitBlocksBeforeAnyNetworkCall` failed on ALL FOUR run-50263048342 lanes yet "passed in an isolated sandbox" — a time bomb, not an env/shuffle/OS divergence: the test armed the process-wide cooldown on a fixed logical clock (`now = 2026-12-18 08:30 UTC`, no reset headers → 10-min default window) while production's `pageReleasesForAsset` gate and `parseReleaseListResponse` observer read `time.Now()`. Any execution after 08:40 UTC silently expired the window between arm and check; the test's own probe then made a REAL api.github.com call (CI: the shared-runner anonymous-quota 403) and the release-list HTTP error class replaced the typed `errGitHubRateLimit` — all assertions fail from there.
- Fix: ONE injectable clock in `internal/updater/ratelimit.go` — `var githubRateLimitClock = time.Now` — read by BOTH the entry gate (`pageReleasesForAsset`) and the quota observer (`parseReleaseListResponse`); the test pins that clock to its fixed `now` (defer-restored) so arm and check share a time source. Every assertion byte-identical. `go.mod`/`go.sum`, workflows and the test contract untouched.

**windows-x64 `TestModelSelectionDoesNotStartEngineWhileGateHeld` (AC-02 evidence state):** the exact runner output is STILL unobtainable — the job-logs endpoint answered 403 "Must have admin rights to Repository" (unauthenticated), the anonymous REST API is quota-exhausted from this shared IP, and the `ci-logs/win-go-test-headless.log` artifact was not attached. Re-audit on this tree found no provable Windows-only defect (the fixture pins `LlamaBinPath` to the test binary; per-test TempDirs isolate caches and the lease dir; the gate is armed before the HTTP surface exists; prewarm and selection start serialize on `switchMu`; the free-port helper reserves a connection-less listener, so no TIME_WAIT source of its own). Local proof on this tree: `CI=true GITHUB_TOKEN=dummy GH_TOKEN=dummy` ×3, `-race -shuffle=on -count=20` (the work order's stress class), gate-wait pair `-race` ×3 — all green linux/amd64; the windows/amd64 test binary compiles clean. NO production change against a guessed symptom. The five t.Fatal sites in `selection_gate_wait_test.go` (one of these is the windows failure): booted-while-held / never-completed (POST error) / status≠200-with-body / 60-s select timeout / never-booted-after-release.

**Verification truth (final tree, linux/amd64, go1.27.5):** CI-exact `go test ./internal/... -tags headless -json -count=1` exit 0 with ZERO fail events; CI race gate (api/agent/sessions/contextplan/histref/runtime/localipc) exit 0; updater battery green (count=1 / CI-env / `-race -shuffle=on -count=3` / focused `-race -count=10`); gofmt clean repo-wide; `go vet ./...` + windows vet exit 0; fast core green (`scripts/...`, archtest incl. `TestNoCppInRepo`, releasecontract incl. the catalog contract — NO tracked file added/removed, regen intentionally skipped); cross-compiles windows/amd64 (+ api/updater test binaries), darwin amd64/arm64, android arm64 CGO_ENABLED=0 green; `node internal/webshell/build.mjs` exit 0 zero asset drift. NOT RUN (honest): hosted five-lane matrix + CodeQL on this exact state (`PENDING_OPERATOR_PUSH` — never claimed executed), windows-x64 runtime of the gate test, Stage 2/3/4 scope.

**NEXT-RUN START HERE:** (1) reconcile this tree (`git status` / `git diff --cached` vs `52614d6`; exactly 3 modified files under `internal/updater/`); (2) NEXT-001 — obtain the windows-x64 step log (operator supplies `ci-logs/win-go-test-headless.log` from run 50263048342/50226885714 via authenticated API/artifact, or run `go test -tags headless -count=1 ./internal/api -run TestModelSelectionDoesNotStartEngineWhileGateHeld` on a Windows host), read the ONE failing t.Fatal, root-cause in PRODUCTION code only; (3) NEXT-002 — Stage 2 C++→pure-Go engine conversion (full-run slice: inventory `native/engine/` first, port reader → kernels → parity tests → delete → `TestNoCppInRepo` wiring, verify after every step); (4) NEXT-003 Stage 3 backend chain (options schema, online providers, MCP tool studio, LM-Studio selector/presets); NEXT-004 Stage 4 UI overhaul (needs a browser-capable host for chromedp/smoke); (5) operator push decision → hosted five-lane + CodeQL evidence on the exact SHA → STEM re-archive.

---

## CURRENT HANDOFF (SUPERSEDED 2026-12-19 by the rate-limit gate clock handoff above) — 2026-12-18 CodeQL #372–#376 remediation (verified-archive cache path safety) + windows-x64 gate-test audit

Branch: `run/20261218-stage1-windows-gate-codeql` (local, on a clean clone of main HEAD `7a77d56`; nothing committed or pushed — the staged working tree carries the run). Read this before touching `internal/updater/download_idempotency.go` or `internal/api/selection_gate_wait_test.go`.

**What changed and why (root causes, not symptoms):**
- `internal/updater/download_idempotency.go` — CodeQL `go/path-injection` #372–#375: the idempotent cache named files with EXTERNAL data (asset name from a GitHub release tag; the ledger's on-disk `CachedPath`). Now: the cache file is named `sha256(cacheKey)` hex (`.archive` suffix) so NO external string enters the cache join; the asset segment must pass `safeLocalFileName` (single component; `..`, `/`, `\`, `:`, NUL, dot-leading, volume/UNC/ADS all refused) and fails CLOSED to the raw download (which re-validates the tag via `checkEngineTag`); every sink goes through `containedJoin`/`requireInside` (filepath.Abs both sides + `strings.HasPrefix(absTarget, absBase+os.PathSeparator)` — CodeQL's exact containment recognizer); the ledger `CachedPath` is ADVISORY only (reuse derives from the key hash; the ledger path is removed only after its own containment proof). Legacy asset-named cache entries miss once and migrate on the next verified write — do NOT "restore" the asset-named cache file name.
- `linkOrCopy` — CodeQL `go/unhandled-writable-file-close` #376: the writable file's Close is EXPLICIT (copy error wins; Close error surfaces on a clean copy). Keep this shape for every new writable `*os.File`.
- `TestModelSelectionDoesNotStartEngineWhileGateHeld` (windows-x64, run 50226885714) — audited, NOT changed, and NOT "fixed" by guesswork: the exact runner assertion never reached this environment (step log not attached; Actions API rate-limited from this sandbox IP). Every Windows-divergent candidate was traced clean: no path normalization on the model path anywhere in the select→launch→verify chain; no `.exe` lookup (the fixture pins `LlamaBinPath` to the test binary); the gate is armed before the HTTP surface and the selection parks on `gate.Done()` (3-min bound); prewarm and selection-start serialize on `switchMu`; per-test TempDirs isolate caches and the lease dir; the Bug-B poll cache never touches this flow; the AUTO Vulkan probe is refused by the fixture's `Accelerator="cpu"` at the FIRST eligibility gate. Local evidence: 10/10 `-race -count=10` on linux/amd64; `GOOS=windows go test -c ./internal/api` compiles clean. The FIRST evidence step for any future attempt is the runner's `ci-logs/win-go-test-headless.log` JSON stream — the failing assertion is one of exactly four t.Fatal sites in `selection_gate_wait_test.go` (booted-while-held / never-completed / status≠200-with-body / never-booted-after-release).

**Verification truth (local linux/amd64, go1.27.5):** gofmt clean, `go vet ./...` 0 (+ `GOOS=windows` vet on the touched package), fast core + contracts green (catalog contract satisfied — only existing tracked files changed, no regen needed), updater suite green `-count=1` and `-race` (86 s), gate-wait pair green 10/10 `-race -count=10`, cross-compiles green (windows/amd64 full `./...` + api test-binary compile, darwin amd64/arm64, android arm64 CGO_ENABLED=0). RED naming: no hosted evidence exists for this tree (push not authorized).

**NOT done this run (carried — do not assume):** Stage 2 C++→pure-Go engine conversion (`native/engine/` C++/CMake tree still present; the port, the fixture re-plumbing and `TestNoCppInRepo` are a full-run slice — do not start destructively), Stage 3 LM-Studio selector/presets + online providers + options schema + tool studio, Stage 4 UI overhaul, and the windows-x64 runtime evidence for the gate test (NEXT-001).

**NEXT-RUN START HERE:** (1) reconcile this tree (`git status`/`git diff` vs `7a77d56` on the branch); (2) NEXT-001 — obtain the run-50226885714 windows-x64 `win-go-test-headless.log` step log (operator artifact) or reproduce on a Windows host, root-cause the ONE failing t.Fatal, fix production code (never the test), re-run `go test -race -count=10 ./internal/api -run TestModelSelectionDoesNotStartEngineWhileGateHeld`; (3) operator push decision for hosted evidence (until then every run stays RED); (4) Stage 2/3 slices in dependency order per the work order.

---

## CURRENT HANDOFF (SUPERSEDED 2026-12-18 by the CodeQL #372–#376 handoff above) — 2026-12-18 engine/updater bug fixes + connect-time SSRF netguard + search/fetch hardening

Branch: `run/20261218-engine-net-tools` (local, on a clean clone of main HEAD `79c87fd`; nothing committed or pushed — the working tree carries the run). Read this before touching `internal/llm/devices.go`, `internal/updater/{ratelimit,download_idempotency}.go`, `internal/netguard`, `internal/research/duckduckgo.go`, or `internal/tools/fetch.go`.

**What changed and why (root causes, not symptoms):**
- `internal/llm/devices.go` `ParseOffloadLine` — the b13408 Vulkan false rollback was an EVIDENCE-PARSER gap, not a launch-args bug (the probe boot does pass `-ngl 99`, both streams feed `ObserveEngineLine`, capture is sticky per boot): a literal-`gpu` requirement rejected real device-attributed offload lines. Non-zero GPU-device attribution is now accepted across the three modern shapes (offload line to Vulkan0/CUDA0/Metal, `llama_params_fit_impl` fit plans, `load_tensors` aggregate assignments); every honesty invariant (0-count, CPU, per-index, per-tensor-no-aggregate) still refuses.
- `internal/updater/ratelimit.go` (new) — the ~147-call api.github.com storm was a poll-driven retry storm with no quota circuit breaker: one cooldown gate at `pageReleasesForAsset` entry (typed non-`errNoAsset` error → Atom feed, max 1 API attempt per window) + a 45 s positive-outcome poll cache in `internal/api/engine_update.go` (error classes keep re-resolving — the check contract demands prompt re-classification; do NOT cache errors).
- `internal/updater/download_idempotency.go` (new) — the triple b13408 download was the transaction's scratch-delete defeating the downloader cache; reuse now flows through a re-hashed persistent verified-archive ledger + singleflight. The scratch path the transaction consumes is a HARD LINK — do not "simplify" it back to returning the cache file.
- `internal/netguard` (new package) — THE shared outbound-web client authority: connect-time `Dialer.Control` verdict with IPv4-mapped normalization (Go 1.27 `Control` signature takes a `syscall.RawConn` third param — keep it). `internal/tools/fetch.go` and all four research providers route through it; production passes nil `AllowPrivateHook` (loopback relaxation is test-only, re-evaluated per connect).
- `internal/research/duckduckgo.go` — browser UA for scraping surfaces, ONE-shot Lite fallback, single-decode `uddg` unwrap (the old double-decode corrupted `%XX` destinations), challenge-vs-empty classification (the `no results` marker guard keeps honest empties in `ErrNoResults` — `TestDuckDuckGoProviderEmptyResults` pins this).
- `internal/tools/fetch.go` — UNTRUSTED fences (source + fetchedAt) wrap every body; nav/footer/aside stripped; latin-family charsets decode stdlib-only (`golang.org/x/text` was deliberately NOT added — the stdlib-only rule beats charset completeness).

**Verification truth (local linux/amd64, go1.27.5):** gofmt clean, vet 0, fast core + contracts green, catalog regenerated+staged (1021 entries / 110 subsystems), `-race` green on every touched package, full headless 82 packages 0 FAIL, cross-compiles green (windows/amd64, darwin/amd64, darwin/arm64, android/arm64 CGO_ENABLED=0). RED naming: no hosted evidence exists for this tree (push not authorized).

**NOT done this run (the work order's Stage 2/3 scope — carried, do not assume):** online AI provider integrations (`/api/providers` surface, OpenAI/Anthropic/Gemini clients), MCP-style custom tool studio backend routes, the declarative options schema + strict validation, and the entire Stage-3 UI overhaul (AI Studio chat, typography/layout tokens, Options controls, Tool Studio view). None of it was started — zero half-finished UI/backend slices. Stage 1 is the completed vertical slice.

**NEXT-RUN START HERE:** (1) reconcile this tree (`git status`/`git diff` on the branch; the new files are STAGED but uncommitted); (2) operator push decision for hosted evidence (until then every run stays RED); (3) then Stage 2 in dependency order: options schema (`internal/config/options_schema.go` + `GET /api/options/schema` + strict PUT validation) → online providers (dedicated files in `internal/llm` + `internal/api/routes_providers.go`, masked keys, `internal/governor` policy on remote calls) → custom tool studio (`internal/tools/custom_store.go` + routes). Stage 3 UI needs the `node internal/webshell/build.mjs` rebuild + chromedp class — budget it on a browser-capable host.

---

## CURRENT HANDOFF (SUPERSEDED 2026-12-18 by the engine/netguard/search handoff handoff below) — 2026-12-17 run-49987943986 gate repairs: catalog coverage root cause, CodeQL integer narrowing, 600-line ratchet removed, llama.go split (this supersedes the handoffs below)

Branch: none (work in an uncommitted tree on a clean clone of main HEAD `b8ecb54` — the operator-pushed pure-Go tooling/harness tree; nothing committed or pushed, no tags). Read this before touching `scripts/gen-filecatalog`, `docs/architecture/FILE_CATALOG.*`, `internal/archtest`, `scripts/ci/codeqlalertreport`, or the `internal/llm` server lifecycle.

**Catalog coverage — the actual root cause of run 49987943986's five-lane `TestFileCatalogCoversEveryTrackedFile` failure:** the generator enumerated `git ls-files --cached --others --exclude-standard`, so on a developer host untracked machine-local artifacts enter the checked-in catalog. The prior run's regeneration catalogued two compiled tool binaries (`codeqlalertreport`, `gen-testfixtures`) and a leftover scratch `Taskfile.yml` that were never committed — three ghost rows on CI — while the tracked `.github/Taskfile.yml` (moved after that regeneration) was missing. `scripts/gen-filecatalog` now enumerates the TRACKED universe only (`git ls-files --cached`) — exactly what a hosted CI checkout contains — so ghost rows are structurally impossible. The coverage contract keeps its stricter developer-host universe: a brand-new file still fails the contract until it is STAGED (`git add`) and the catalog regenerated — stage + regenerate are one operation now.

**CodeQL integer-conversion alert (`scripts/ci/codeqlalertreport/main.go`, `jsonInt`):** the int64 parse result was narrowed to `int` unguarded (silent wrap on 32-bit hosts). Now guarded by explicit CONSTANT bounds (`math.MinInt`/`math.MaxInt`): behavior identical on 64-bit, fail-closed on 32-bit. Pinned by `TestJsonIntConstantBoundNarrowing` (negative/zero/max-bound/overflow/float-truncation/garbage). Sibling CLI tools audited — no other narrowing-into-smaller-type sites exist.

**The 600-line file-size ratchet is REMOVED** (work order): `TestFileSizeRatchet`, the `legacyLargeFiles` exact-count allowlist and every doc reference (root AGENTS.md, ARCHITECTURE §10, CONTENT-INTEGRITY §7, internal/webshell/AGENTS.md) are gone; file-size discipline is advisory. The kept `internal/archtest` gates (domain→UI, retired stacks, zero-Python) now walk `filepath.ToSlash` paths — separator-invariant on all five CI platforms (before, the domain-package classification silently matched nothing on Windows).

**llama.go split (the top unfinished item, DONE):** `internal/llm/llama.go` (4553) → 8 cohesive same-package files with ZERO API changes: llama.go (core type/events/state/admission, 535), llama_launch.go (binary acquisition + Start/startLocked, 807), llama_vision.go (105), llama_probe.go (health/args/launch-verify/exit-explain, 1063), llama_gpu.go (239), llama_testhooks.go (62), llama_lifecycle.go (198), llama_engineupdate.go (staged engine updates/variants, 860), llama_state.go (state/episodes/watchdog/download/model-resolve, 808). Pure declaration moves; package unit tests + `-race` green after the split.

**Still open:** hosted five-lane CI + CodeQL on THIS exact tree — BLOCKED without the operator push (RED naming without it); the Windows UCRT64 CGO lane, macOS lanes, live chromedp automation, desktop WebView runtime (environment classes, NOT_RUN); remaining NEXT items: same-package splits of internal/api/server.go (4373) and internal/agent/orchestrator.go (3792), the webshell UI chunking (needs a browser/TS environment), the hosted proof of the pure-Go CI tools.

---

## CURRENT HANDOFF (SUPERSEDED 2026-12-17 by the run-49987943986 gate-repair handoff above) — 2026-12-17 pure-Go build/CI migration + 2026 harness layer

Branch: none (work in an uncommitted tree on a clean clone of main HEAD `5a10a15` — the operator-pushed deps/gates tree; nothing committed or pushed, no tags). Read this before touching `.github/workflows/`, `scripts/`, the native-engine fixtures, or any build/CI/catalog/diagnostic tooling.

**The repo is 100% interpreter-free in its build/CI/catalog/diagnostic/packaging tooling.** Both former `.py` tools and all four inline interpreter steps are gone, replaced by stdlib-only Go tools whose tests carry goldens captured from the retired implementations on the same inputs: `scripts/ci/gobuildjsonl` (go build -json JSONL failure parser — byte-identical reports, exit-0 report contract), `scripts/ci/codeqlalertreport` (the Code Scanning alert report — byte-identical with the wall-clock line masked; the `export-alert-report` job now has checkout+setup-go and `go run`s it with `env -u GOOS -u GOARCH -u CGO_ENABLED`), `scripts/ci/citool` (json-escape + fail-closed `check-diagnostics-index`, consumed by diagnostics-index.sh), and `scripts/gen-testfixtures` (the native-engine fixture generator — ALL FIVE fixtures regenerate BYTE-IDENTICAL to the committed ones; the committed fixtures were first proven byte-stable across two machines with the retired generator). The CodeQL matrix dropped the `language: python` leg (the contract only requires go+actions). If you need to change a diagnostics/alert/fixture behavior, change the GO tool and its goldens — never reintroduce an interpreter step; `internal/archtest` `TestNoPythonInBuildAndCITooling` will fail the tree otherwise (zero .py files; no interpreter invocations in .github/ scripts/ build/ packaging/ native/; the product's runtime sandbox allowlists in internal/* are deliberately out of scope).

**The 2026 harness layer:** root `AGENTS.md` (verified commands first, ≤80 lines) + nested `internal/webshell/AGENTS.md` and `native/engine/AGENTS.md` (only where local rules differ) + optional `Taskfile.yml` (thin wrapper; `task` is never required). `internal/archtest` gates run on every OS: domain packages (agent/approval/calibration/config/coreclient/engine/governor/hardware/llm/memmanager/memory/native/proc/recovery/runtime/sandbox/scheduler/sessions/tools) must never import UI surfaces (api/webshell/webapphost/webworkspace/presentation/desktop/studio/renderer) or Wails; production never imports experiments/ or fyne/gomobile/qt/gotk3; the 600-line file-size ratchet pins 103 legacy files with exact counts (allowlist only shrinks — split a file, remove its entry; the three.js vendor bundles are marked never-split). If the ratchet fails on YOUR new file: split it into cohesive same-package files. Known open splits (all ratchet-locked, NEXT-class): internal/llm/llama.go (4553), internal/api/server.go (4373), internal/agent/orchestrator.go (3792), internal/webshell/assets/app.js (2615) — the work order's Stage-4/5 split list named packages that no longer exist at those paths; these four are the live successors.

**Still open:** hosted five-lane CI + CodeQL on THIS exact tree — BLOCKED without the operator push (RED naming without it); the Windows UCRT64 CGO lane + named-pipe gate, macOS lanes, live chromedp automation, desktop WebView runtime (environment classes, NOT_RUN this run); the C++ ctest lane will consume the byte-identical fixtures; Stage-4/5 monolith splits are carried as the ratchet-locked NEXT items above.

---

## CURRENT HANDOFF (SUPERSEDED 2026-12-17 by the pure-Go tooling/harness handoff above) — 2026-12-17 deps/gates work order (the recurring Windows named-pipe attach stall made resilient + toolchain/dependency stable updates + yaml continuation migration)

Branch: none (work was performed in an uncommitted tree on a clean clone of main HEAD `3500bd8`; the operator pushed it as `5a10a15`). Read this before touching the coreclient attach path, the localipc transport, go.mod, or the CI toolchain pins.

**The recurring Windows named-pipe attach stall (work order Phase 3 — the ONE failing hosted gate):** run 48403193467 BLOCKED the windows-x64 lane on `TestCoreClientWebSocketCallerCancelWindows` (20.04s, `attach pump ended before the attach frame: i/o timeout`). This is the SAME stall run 46295590658 hit — masked then by a blind frame-only wait; the 46295590658 repair shipped diagnosability (honest terminal-error drain + HandshakeTimeout 10s→20s) but never fixed the underlying event. Full evidence analysis (in changelog 2026-12-17): the client deadline machinery works correctly (`os.ErrDeadlineExceeded` at exactly the 20s gorilla handshake cap), the upgrade request reaches the kernel buffer, the 101 response never arrives; sibling attach flows in the SAME gate process succeed seconds earlier; NO transport/listener/handler code changed between the green base `791b8fb` and the failing `3500bd8`; the unix twins are green every run. Verdict: a one-off, load/scan-sensitive hosted-runner stall class in servicing an already-connected client — NOT provable to a specific syscall without a Windows environment (honest limit, do not invent a deeper cause). The repair (`dialActivityWS` in coreclient/client.go): ONE bounded re-dial under `attachRetryHandshakeBudget` (10s = the documented busy-dial budget parity) when the first attempt fails timeout-class AND the caller context is live; refusals (`websocket.ErrBadHandshake`, typed 4xx), caller cancellation/deadline and unclassified errors surface untouched (`errors.Is(err, context.Canceled)` stays true for the cancel gate); 20s+10s stays inside the 30s gate frame window (pinned by `TestAttachRetryBudgetKeepsGateWindows`). Transport identity untouched (same DialContext, endpoint, key; no TCP fallback). `ErrBusyDialBudgetExhausted` moved to the platform-shared dial.go so the sentinel exists on every GOOS. The server-side listener/accept path was reviewed end-to-end and deliberately LEFT UNCHANGED — battle-hardened across six hosted repairs; no defect there is provable without Windows evidence. Pinned by `attach_dial_retry_test.go` (classifier ×3 + budget arithmetic). The repair's proof of repair lands on the next hosted run of the pushed tree — until then this surface stays an honest RED evidence class.

**Toolchain + dependencies (work order Phase 2):** toolchain go1.27.4→go1.27.5; gofmt re-run under 1.27.5 (the preflight formatting gate matches the pinned toolchain); CI pins aligned (build.yml GO_VERSION, codeql.yml setup-go, diagnostics self-test fixture). Direct: chromedp v0.24.8, cdproto v0.161.9 (≥v0.161.4 floor of chromedp v0.24.8), x/net v0.65.0, x/sys v0.51.0, x/image v0.49.0. Indirect: coder/websocket v1.8.16, x/term v0.49.0, go-json-experiment/json tagged v1.27.2. Migrated: `gopkg.in/yaml.v3` → `go.yaml.in/yaml/v3` v3.0.6 (the maintained continuation; ONE import site, `releasecontract/workflow_contract.go`); tidy consolidated the require blocks (wails v3.1.0 in the direct block) and pruned the `go.yaml.in/yaml/v3 v3.0.5` ghost + the old module's test chain. **Recorded work-order conflict:** winres v0.3.3 does not exist upstream (proxy + tags top out at v0.3.1) — v0.3.1 stays; do not "fix" this by inventing a version. Kept: wails v3.1.0 (never nightly), bild, gorilla/websocket, testify, purego, dbus, go-ole. govulncheck on the final graph: no vulnerabilities.

**Still open:** hosted five-lane CI + CodeQL on THIS exact tree — BLOCKED without the operator push (the standing pattern; the attach-repair proof lands on that run); the physical Windows session (WebView2 picker flow with a selected model, real Vulkan execution evidence on the Intel Arc); NEXT-001 (multi-agent workspace) and NEXT-003 (message editing/branching, markdown/code-block rendering with per-block copy, AI-Systems preset UI) from the prior handoffs stand unchanged.

---

## CURRENT HANDOFF (SUPERSEDED 2026-12-17 by the deps/gates handoff above) — 2026-12-09 attachment/engine work order (attachment-only sends end-to-end + AUTO Vulkan re-arm after model selection + Playground-style run-settings panel)

Branch: none (work in an uncommitted tree on a clean clone of main HEAD `791b8fb` — the operator-pushed 2026-12-06 work-order tree; nothing committed or pushed, no tags). Read this before touching the composer, the run handler's admission, the AUTO probe, or the chat layout.

**Attachment-only sends (work order §B — the concrete composer defect, FIXED end-to-end):** the composer returned early when the text field was empty even with staged files (`app.js` setupComposer), AND the core mirrored the refusal at admission (`server.go` handleRun: `message required (or regenerate=true)`) — an attachment-only send was silently discarded at both boundaries and never reached the model. The 2026-12-08 runtime log (`app(20261208-153036).log`) proves NEITHER an attachment failure NOR a Vulkan failure — it contains no attachment trace at all; its only refusal is the user-flow one (run with `model=` empty). The fix composes a REAL turn from the staged files: composer submits when text OR staged files exist; admission accepts message OR staged attachment ids (OR regenerate); the user turn is appended even with an empty caption (this ALSO rescues staged images — the image-routing pass attaches to the freshest user turn, which never existed for attachment-only sends) and a first attachment-only send titles the conversation from the staged file name. The transcript renders the send as attachment chips. Pinned by `internal/api/attachment_only_send_test.go` (200 acceptance via capturing engine, staged content in the engine request, user turn + name persisted, title derived, empty-prompt-no-attachments still 400). The upload contract is untouched (browser multipart boundary, field `files`, core-owned per-file refusals). Physical Windows picker flow (paperclip → WebView2 picker → chip → send → model) remains NOT_RUN evidence class.

**AUTO Vulkan re-arm (§C):** the same log proved the starvation class the bounded in-boot retry did not cover — the candidate deferred at 04:30:16 because no model was selected (an honest NON-transient skip in `gpu_autoprobe.go`), models were imported at 04:30:57, and the probe never re-ran that boot. The no-model deferral now records the hunger (`autoProbeStarvedNoModel`); the model-selection authority consumes it exactly once after a successful `applySelectionConfig` (`rearmAutoProbeAfterModelSelection` in gpu_autoprobe.go) and re-runs the SAME bounded bootstrap — every eligibility gate re-evaluated, ≤3 transactions per invocation, identity-bounded failure state untouched, no restart loops. Pinned by three re-arm regressions in `gpu_autoprobe_retry_test.go`. The full candidate transaction still needs the Windows/Vulkan environment (physical-runtime class). SYCL stays research-only (upstream documents Intel Arc SYCL support, but the full download/dependency/packaging/regression contract cannot be verified on hardware this run — adding it without evidence would be a fake backend); the third-party OpenGL compute fork stays OUT (research-only per the work order; not upstream, untested on Intel Arc).

**Playground chat workspace (§A):** the chat view recomposes as a three-zone workspace (conversations rail / transcript + persistent composer / collapsible Run settings panel, `.chat-grid.playground`). The panel carries ONLY the core's real per-request surface — model picker (moved from the composer row; same `#chat-model` id), thinking depth (real four-level ladder `low/mid/high/ultra`, orchestrator_tiers.go budgets; "" = the core's balanced default mid), tool mode (auto/manual), per-request net search — read at send time, riding the SAME `/api/run` body (`runSettingsForRun()`). Nothing decorative; the collapse toggle manages `aria-expanded`; narrow viewports stack the panel below the transcript. `ui-contract.md` §4 amended in place (1a/1b/1d).

**Still open:** hosted CI + CodeQL on THIS exact tree — BLOCKED without the operator push (RED delivery naming); the physical Windows session (WebView2 attachment flow with a selected model, real Vulkan execution evidence on the Intel Arc, re-probed driver — the old "Vulkan unsupported" report must not be trusted); NEXT-001 (multi-agent workspace) and NEXT-003 (message editing/branching, markdown/code-block rendering with per-block copy, AI-Systems preset UI) from the prior handoff stand.

---

## CURRENT HANDOFF (SUPERSEDED 2026-12-09 by the attachment/engine work-order handoff above) — 2026-12-06 work order #2 (run 47657075088 Windows CI failure + test-source naming + status-strip truthfulness): the Windows-only selection verify failure ROOTED (fake-engine JSON, not a race)

Branch: none (work in an uncommitted tree on a clean clone of main HEAD `2c30e9a` — the run-47657075088 commit; nothing committed or pushed, no tags). Read this before touching the fake engine fixture, test filenames, or the chat status strip.

**Run 47657075088 windows-x64 headless failure — root cause (FIXED):** `TestModelSelectionDoesNotStartEngineWhileGateHeld` died with `engine did not reach verified ready (state ready)` (selection 500) on the Windows lane ONLY. NOT a race, NOT a gate defect: the v1.11.4 fake engine interpolated the raw `--model` argument into its `/v1/models` JSON literal — a Windows model path carries backslashes, which are INVALID raw JSON escapes (`\U`, `\A`...), so `LlamaServer.verifyStartupState`'s `json.Unmarshal` honestly failed, `verifiedModel` stayed empty, and `VerifiedReady()` was false while the process was genuinely ready. Linux/macOS never see it (POSIX paths). The fixture now serializes through `encoding/json` (`v181ModelsListJSON` — exactly what the real llama-server does; the id VALUE is byte-identical), pinned by `TestFakeEngineModelsJSONSurvivesWindowsPaths` in `internal/api/fakellama_models_payload_test.go`. The single-shot verify probe design in `verifyStartupState` was reviewed and LEFT AS IS: the evidence shows a deterministic fixture defect, not a transient-probe failure, and the bounded non-fatal verification contract is intentional.

**Test-source naming contract (work order §5):** all 82 first-party test source filenames that carried digits are renamed digit-free (version suffixes dropped or replaced by behavior names — e.g. `run_control_v174/v175/v180` → `run_control_pause_edit` / `run_control_pause_edit_recovery` / `run_control_resumed_evidence`; `e2e` spelled out as `endtoend`; native `phase4/5/7` → `phasefour/phasefive/phaseseven`), `_test.go` discovery preserved, all stale filename references updated (scripts, docs, cross-test comments; FILE_CATALOG regenerated; worklog/changelog history rows intentionally untouched as history). `internal/releasecontract/test_filename_contract_test.go` (`TestTestSourceFilenamesContainNoDigits`) now fails the gate on any future digit-bearing test filename. No fixture-generator tooling was renamed.

**Attachments (work order §3) — already resolved in-tree:** the "files report empty" defect is the v1.11.2 zero-overlap retrieval defect, fixed in the current tree (`attachments.go` zero-overlap delivery + normalized-coordinate slicing) and pinned by `TestRetrieveZeroOverlapDeliversContent` + the coordinate/UTF-16 regressions + the endtoend attachment test. Verified green on this run; do not re-fix it.

**Chat status strip truthfulness (work order §4):** `tool_start` keeps the Pause control available through tool activity (the orchestrator honors pause at the next safe boundary — "Paused before the next tool call"), and `tool_end` restores the phase the run actually returns to (Thinking/Generating) instead of unconditionally claiming "Generating…".

**Still open:** the multi-agent workspace (NEXT-001); the operator Windows verification session incl. real Vulkan execution evidence (NEXT-002); hosted CI + CodeQL on THIS exact tree — BLOCKED without the operator push (NEXT-004 pattern), so the delivery stays RED-named; the package gate's Windows deliverable verification rides that hosted run (the upstream test gate now passes locally; the package contract check is the hosted lane's).

---

## Prior handoff (superseded 2026-12-06, run 47657075088 repair) — 2026-12-06 work order (chat experience, inference performance, runtime stabilization): the silent engine downgrade FIXED (resolver floor + selection gate wait + install-locked re-stat), AUTO GPU candidate starvation FIXED (bounded in-boot retry), settle metrics made honest (genMs / isolated persistMs), chat gains pause/resume + copy + AI instructions
 (resolver floor + selection gate wait + install-locked re-stat), AUTO GPU candidate starvation FIXED (bounded in-boot retry), settle metrics made honest (genMs / isolated persistMs), chat gains pause/resume + copy + AI instructions — supersedes all handoffs below

Branch: none (work in an uncommitted tree on a clean clone of main HEAD `42ae573` — the operator-pushed run-47442486123 tree; nothing committed or pushed, no tags). Read this before touching the engine resolvers, the model-selection start path, the AUTO Vulkan probe, the run-settle summary, or the chat shell.

**The 2026-12-05 session's engine flip-flop — root cause (three cooperating defects, all fixed and regression-pinned):** after the startup gate committed b13007, a model-selection boot raced the gate's package swap, saw no binary mid-rename, re-provisioned through the pinned `DefaultEngineTag` and silently committed b10642 one minute after the upgrade (a manual update was then needed to restore b13007). (1) The pinned-default preference in BOTH release resolvers could hand back an older build than effectively installed — now floored (`ResolveDownloadURLAtLeast` / `ResolveDownloadURLForVariantAtLeast` + `EngineTagOlderThan`; incomparable tags never order; cold start with no recorded build is unchanged). (2) `startEngineForSelection` never waited for the maintenance gate — now bounded (3 minutes, the same v1.6.0 ordering invariant the run path enforces). (3) `ensureBinary`'s unlocked stat could land in a concurrent swap's rename-aside window — it now re-checks under the process-wide install lock (`WithInstallLock`), so a re-download only happens on a genuine cold start. The fake engine now reports its real `--model` id on /v1/models, so the full select→start→verify chain is testable end to end.

**AUTO GPU candidate starvation — fixed:** the one-shot probe was deferred on every boot (the engine auto-starts and a run becomes active before the candidate is ever tested), so the AUTO Vulkan candidate could never be proven. `maybeAutoProvisionVulkan` now runs a bounded in-boot retry (≤3 transactions, 15 s idle poll, 30 s window) that re-arms ONLY on transient blockers (a live run, an in-flight calibration; every other skip reason stays terminal), re-evaluates every eligibility gate per attempt, and still never interrupts a live generation (the transaction's run-admission claim refuses at its destructive boundary and records `GPUProbeOutcome.Deferred`). REAL Vulkan execution evidence on the operator's Intel Arc remains a Windows-session item — never claim GPU acceleration without it.

**Run metrics — honest:** `persistMs` was gateReady→persisted, a window that swallows the ENTIRE generation — every log read as "persistence consumed the whole run" (355285 ms on the worst run; the real transcript write is milliseconds). The settle summary now carries `genMs` (gate ready → generation done) and `persistMs` re-bound to the isolated durability tail; error settles keep `persistMs=0`. If you touch the run timeline, keep the boundaries named in the v1.9.4/v1.11.4 metric-contract comment block in server.go.

**Chat shell (v1.11.4):** the session list no longer shows a message-count label; the status strip has Pause/Resume beside Stop (`/api/run/pause` + `/api/run/resume` with the CAS revision from the frames — the REAL backend controls, the shell only renders the authoritative phase); every message bubble has a Copy action (full content); a live run blocks duplicate submits locally; each conversation has an AI-instructions editor (`sessions.Context.systemPrompt`, saved with the chat, applied from the next request; new-conversation instructions ride the session the first message creates). Message editing, per-code-block copy and reusable instruction presets (the AI Systems surface) are the recorded next work — they need transcript branching and markdown rendering respectively.

**Still open (unchanged from the prior handoff):** the multi-agent workspace (NEXT-001), the Windows operator verification session (NEXT-002 — now with the rebuild-from-`42ae573` note: the 2026-12-05 17:48 session ran a binary that included the previous run's fixes), and hosted CI on this exact tree (the operator push, NEXT-004 pattern).

## Prior handoff (superseded 2026-12-06) — run 47442486123 work order: the 2026-12-05 operator log rooted (stale-binary diagnosis + settle-reason logging shipped), file-attachment e2e pinned, chat-reliability work reconciled as PUSHED (2026-12-05)

Branch: none (work done directly in the clone of main, base commit `0646f33` — see "Delivery" in notela.md; nothing committed or pushed, no tags). Read this before touching the run lifecycle or attachments.

**Reconciliation first (important):** the prior handoff's branch `task/chat-reliability-alpha` was PUSHED BY THE OPERATOR as main commit `0646f33` (2026-12-05 02:25 +0330); hosted run #34 (`runs/47442486123`'s matrix base, build.yml) is GREEN on that exact commit. The prior handoff's "NEXT-A" (push for hosted evidence) is CLOSED. What it did NOT close: the operator's installed desktop binary still predates the fix (below).

**The 2026-12-05 operator app.log (this work order's evidence) — root-caused, no product chat defect remained open:**
- The session's failing run (`run settled: outcome=error … totalMs=10840 … events=0`, engine admitted 26 ms after run accept) matches the PRE-`0646f33` signature exactly: on the fixed tree the gate (`waitBootingLLama`) polls the authoritative state for up to 3 minutes, and EVERY concluded boot logs an ERROR/WARN line (`startup attempt failed (compat …)` / `engine exited unexpectedly` / deliberate-stop INFO). Today's app.log has ZERO engine lines in the failure window and settles at ~10.8 s — the fixed tree cannot produce that combination (a sub-3-minute error settle requires a concluded boot, which always logs; `Debug/Info/Warn/Error log to app.log with a category` regardless of tag). Also absent: every `[llm] retry N after …` WARN the client's 4-attempt ladder emits — the failing binary failed before/without the current ladder. Disposition: STALE DEPLOYMENT — the operator must rebuild/redeploy from main `0646f33`; if the failure persists on the rebuilt binary, attach `llm.jsonl` + the build's commit id (the missing evidence for pinning the old binary's internal ~10.8 s mechanism).
- `[paths] malformed runtime root migration: detected=1 merged=0 …` — BENIGN by design: `MigrateAppRootDirectData` unconditionally "detects" (scans) the app root on every default-layout boot; `merged=0` means every foldable entry already lives in the canonical `<AppRoot>\data` root. No defect; no change.
- `[assetforge] … the generation engine is not running` — the honest typed `ErrEngineNotReady` refusal (shipped by run 46937940834), working as designed.

**Shipped in THIS run (v1.11.3):**
1. **Settle-reason logging (work order §7)** — every error settle now leaves ONE bounded, single-line WARN in app.log (`run settled error: <reason>`): the fresh-run settle (server.go), the resume settle (runcontrol.go, covers `p.settle` via `pauseResumedRun`), helper `settleErrorLogLine` (runregistry.go — collapse multi-line engine tails to one ≤240-rune line, honest `(no reason recorded)` when empty). Captions at all nine error-settle sites are system-generated (gate refusals / persistence / orchestrator errors); user reply text never reaches the log; the v1.9.5 counts-only settle line is unchanged; identifier redaction applies at the single write point as before. Pinned by `run_settle_reason_log_test.go` (e2e: the no-model refusal leaves its reason in app.log; unit: flatten/bound/empty).
2. **File-attachment e2e (work order §5)** — `attachment_endtoend_test.go`: upload → run with `attachmentIds` → the extracted content (marker) and the `[staged attachments relevant to this turn]` block REALLY reach the engine request; turn two WITHOUT attachmentIds still retrieves (the persisted association). Note: this pins the API-level contract only — the desktop file-picker/UX layer needs a Windows WebView session.
- Test-harness pitfall re-pinned while writing it: `waitForRunSettled` crosses on the PREVIOUS run's stale outcome; sequential-run tests must use `waitForRunSettledFor` with the POST-returned runId (the helper's own doc says so — follow it).

**Verification status (linux/amd64, go1.27.4):** see notela.md of this run for the full matrix (fmt/vet/builds/full internal suite/race on the touched paths/catalog gate all green locally; hosted CI on THIS tree impossible without push authorization — RED naming; Windows desktop runtime NOT RUN).

**NEXT RUN:** (1) operator: rebuild + redeploy main `0646f33`+ (the stale binary is the last open P0-class risk), verify Scenario 1–8 on the desktop, attach `llm.jsonl` if anything fails; (2) the work order's Priority B (user-configurable multi-agent workspace: per-agent model/settings/instructions/tools in ONE unified timeline) is a REAL, unstarted product feature — the existing `internal/multiagent` package is the internal orchestration loop (planner/critic/specialists), NOT the user-facing workspace; needs its own design+slices run; (3) Priority D (ChatGPT-style chat polish) needs the desktop WebView session; (4) Priority C UX surfaces (picker/paste/retry) need the same session.

---

## Prior handoff (superseded 2026-12-05) — run 47247596066 work order: chat reliability repaired at the run gate, macOS x64 lane failures rooted and fixed, updater release-list classification typed, operator-log API defects fixed, workspace-focused rail shipped (2026-12-04)

Branch `task/chat-reliability-alpha` (base commit == main HEAD `bb816d0`, clean tree; NOTHING committed or pushed). Read this before touching the run lifecycle.

**The P0 chain (operator report: imported model, chat stuck on Preparing).** Two production defects were proven and fixed:
1. `LlamaServer.Start()` returns `nil` when a boot is already in flight (`startLocked`'s `StateStarting` passthrough is a concurrency guard, NOT a readiness proof). `Stack.EnsureLLMContext` treated that nil as "ready" and opened the run gate against a still-loading engine — the orchestrator then raced the model load. FIX: `waitBootingLLama` (runtime.go) — after Start() returns nil, the gate polls the authoritative state (150 ms, bounded by the caller's 3-minute gateCtx) and admits generation only on ready/running/busy; a boot that dies or never concludes surfaces as an honest gate error.
2. The frontend terminal lifecycle: an `error` activity frame updated the strip label but NEVER ended the live-status lifecycle (elapsed timer kept running, socket stayed open, transcript never reloaded) and `aborted` frames were ignored entirely. FIX (app.js): `finishChatTerminalStrip()` — error/aborted/done all end the lifecycle identically (timer stop, socket release bound to THIS run's socket, transcript refresh after the 2.5 s readability grace).
3. Defense in depth: a settle with ZERO previously published frames now carries its own terminal frames in the standard vocabulary (server.go, inside `settle`) — a frameless settle can never leave a connected client without a terminal state. NOTE: the settle log line's `events=0` reads "zero frames at settle time"; the gate error paths publish their error frame AFTER settle increments nothing in that line.

**macOS x64 lane failures (run 47247596066) — root causes proven, not guessed:**
- `TestRepeatedCrashesExhaustBoundedBudget` failed bare ("llama.cpp exited during startup"): the fake engine ignored `ListenAndServe`'s bind error and fell through to `os.Exit(0)` — empirically verified (occupied port → exit 0, empty stderr → `cmd.Wait()==nil` → the bare message). The fixture releases the engine port, then the parent runs preflight/capability probes before the child spawns; on the loaded macOS x64 runner a parallel process won the port inside that window (the documented run #41415240891 fixture-port class). FIX (llama_test.go): the fake retries the bind for a bounded 5 s window (bridging the handoff gap; a genuinely foreign holder still fails), then fails LOUDLY — stderr line + exit 1, mirroring real llama-server. Crash mode now exits 1 deterministically (the old Close-then-exit raced main's exit-0 fallback).
- `TestOversizeResultRefusedBeforeDecoding` failed with `mcp error -1: EOF`: three harness fragilities could each kill the fake MCP server mid-test — a 5 s idle timeout shorter than the test's own deadlines, a 20 s child lifetime racing slow spawn+handshake, and one-byte-per-syscall stdin reads. FIX (mcp_test.go): 60 s idle deadline, `t.Context()` child lifetime, chunked reads. PRODUCT fix (mcp.go): `readLine` no longer swallows a mid-line EOF as a "complete" partial line — a truncated frame is a typed error (`connection ended mid-frame after N bytes`), so a server that dies mid-response can never replace the contractual pre-decode refusal with an unattributable EOF.

**Also shipped:** NEXT-004 (prior handoff) — `parseReleaseListResponse` (updater.go) classifies the GitHub release-list response honestly (status first, then body shape): rate-limit/error objects are typed errors carrying the API's own message, never "cannot unmarshal object into []updater.ghRelease"; atom-feed fallback unchanged; 5 fixture cases pin it. Operator-log API defects fixed in the shell: `/api/engine/update` is posted WITH `{"tag":…}` now (the bodyless POST was the logged 400 EOF) and Automation's artifact card fetches per-task (`?task=<id>`, degrade-to-hint) instead of the guaranteed-400 bare call. P2 §6: the workspace-focused rail (chat/agent auto-collapse into the SAME compact icon rail the medium band renders, `#rail-shade` desktop manual control, title/aria-label tooltips, resize re-sync, drawer band untouched). SECURITY.md rewritten for the Wails v3 web-shell era (same-origin transport, workspace navigation allow-list + exact CSP, localipc unchanged, package-integrity vs runtime-verification distinction stated honestly — the old "committed only after the engine actually starts" claim was stronger than the implementation). build.yml + releasecontract wording corrected to the real FIVE-target matrix (the echoed "FOUR-target … retired Android lane stayed removed" line contradicted the matrix that actually runs).

**Verification status (linux/amd64, go1.27.4):** gofmt clean; `go vet ./...` green; builds green (linux + GOOS=windows + GOOS=darwin); headless suite green; mcp/llm/api/runtime/updater/webshell/releasecontract suites green individually; the two new api e2e regressions (run_gate_readiness_test.go: slow-boot 26 s chat completes via the gate wait; loader-fail doomed boot settles a captioned error frame) green; the frameless-settle path is exercised by the api suite. NOT verified here (RED archive naming): hosted Actions/CodeQL on this exact tree (no push authorization), Windows desktop runtime, GPU hardware, native-engine benchmark work (§7 — NOT RUN this run; the engine was left untouched).

**NEXT RUN:** (1) operator push + hosted 5-lane matrix + CodeQL on this exact tree (the only path to STEM); (2) Windows desktop verification of the chat lifecycle end-to-end (import → boot wait → streamed reply → second reply → Stop mid-run → aborted-frame cleanup); (3) native C++ engine optimization (§7) with the recorded baseline; (4) Vulkan/OpenGL Windows GPU-backend work (§5.B/5.C) on real hardware.

---

## Prior handoff (superseded 2026-12-04) — run 46937940834 work order: CI verdict policy fixed, dependencies bumped, GUI Asset Creator root-caused, engines/chat/UI surfaces upgraded (2026-12-03)

The decisive facts:

1. **The collector's exit code answers ONE question: did collection and
   report generation succeed for THIS run** (2026-12-03 policy, run
   46937940834). A missing individual job log (HTTP 503 on GitHub's
   signed-URL service — every lane in run 46937940834) is a bounded
   transient-retry case (3 attempts, 2s/4s backoff, fresh signed URL per
   attempt) and then a MISSING LOG SOURCES row + `coverage: INCOMPLETE`
   in the report — NEVER a collection failure and never a verdict input.
   Fail-closed classes are unchanged: unavailable jobs metadata,
   non-terminal non-self job, empty/unwritable report, run-identity
   mismatch (`verify_run_identity` in `scripts/ci/consolidate-run-log.sh`
   checks run.json id/run_attempt against the invocation arguments).
   Gate truth stays with `final-verdict` (`platform-build` +
   `collect-errors` results); the verdict step is now named
   "Collector verdict (fail the job on collection defects)" — the
   release-contract anchors and the clause-O fixture pin the new name.
2. **A queued assetforge generation's lifetime belongs to the SERVICE,
   never to a caller's request context.** `Generate(brief, imageData)`
   takes NO context (compile-level guarantee); the old
   `Generate(ctx, ...)` threaded the HTTP handler's request context into
   the queued job, and Go cancels that context when the handler returns —
   every queued generation died with `Post "http://127.0.0.1:8080/...":
   context canceled` (THE GUI Asset Creator always-error defect, run
   46937940834 app.log evidence). The worker now also runs a readiness
   preflight (`backend.ModelInfo(...).Loaded`) and refuses with the
   actionable `ErrEngineNotReady` when the engine is wired but not
   running (no model selected). Operator cancellation is the explicit
   `Cancel(id)` path (`POST /api/assets/job/{id}/cancel`) and lands as
   typed `ErrCancelled`, never an opaque engine error.
3. **The chat live status renders ONLY core-published truth**: the
   composer attaches the ONE `/ws/activity` socket per conversation
   (run_snapshot replay + Activity frames), renders
   phase/elapsed/cumulative response+reasoning bubbles, attributes every
   frame by runId (a stale run can never overwrite a newer conversation),
   closes socket+timers on terminal/session switch, and never labels an
   idle connection "Thinking" (`CHAT_PHASE_LABEL` maps the core's
   preparing|thinking|generating|pausing|paused|resuming phases). The 2s
   session poll stays the fallback renderer.
4. **Structured backend data is never dumped as inline raw JSON**
   (§7): `renderKV` collapses object values into developer-only
   `<details class="raw-json">` disclosures; the Engines tab renders the
   context-cache counters as a "Cache statistics" card (binary byte
   units via `humanBytesBin`, utilization/hit-rate percentages) plus a
   collapsed raw-snapshot diagnostic.
5. **Dependencies**: `github/codeql-action/init|analyze` pinned at
   `915412ff23e8b7659517e607487dbeae018f2934` (v4.39.5 — the annotated
   tag dereferenced via the authenticated API and cross-validated against
   the prior v4.39.4 pin `1bd86f2fdb4b86187fa4059f16f31a3202acc9ea`);
   `github.com/chromedp/cdproto` v0.160.13 (go.mod/go.sum, tidy clean).
   Smart Context's ceiling formula `min(model, engine, user/session)`
   was verified end-to-end and pinned by
   `TestResolveSessionContextCompositeCeiling`.
6. **Run 46785222957's TempDir lesson stands** (below): a
   `logging.Manager` over `t.TempDir()` must be closed via `t.Cleanup`
   registered AFTER TempDir is created (LIFO). Full contract, evidence
   and next-run items: the delivery `notela.md`.

---

## Prior handoff (superseded 2026-12-03) — run 46785222957 repaired (windows TempDir-vs-open-log-sink) + the debugger toolchains shipped (2026-12-02)

The decisive facts:

1. **A `logging.Manager` over `t.TempDir()` must be closed via
   `t.Cleanup` BEFORE the TempDir cleanup runs** (register the close
   AFTER TempDir is created — cleanups run LIFO). Windows cannot unlink
   open files: run 46785222957 failed all three v1.11.3 runtime-log
   catcher tests on windows/amd64 with `unlinkat ... app.log: The
   process cannot access the file because it is being used by another
   process`, while Linux unlinked open files and hid the handle leak.
   The shared helper is `newDefaultLogManager` in
   `internal/api/errorlog_test.go` — copy that pattern; never leave a
   bare `logging.New(t.TempDir())` without a close cleanup.
2. **The debugger toolchains live at the repo root**: `Go-Debugger/`
   (package `godebug`) and `Wails-Debugger/` (package `wailsdebug`).
   Both forward into the central runtime logger (`internal/logging`) —
   no second logging system. The Wails adapter's window-open path runs
   under the panic guard + lifecycle + bridge health
   (`internal/webworkspace/wails_adapter.go`, build tag `webworkspace`;
   the wiring type-checks via `GOOS=windows go build -tags webworkspace
   ./internal/webworkspace/`). `recover()` must be called DIRECTLY by
   the deferred function — `godebug.Capture(sub, op, recover())` exists
   for exactly that shape.
3. **Run 46785222957's 13 reported errors reduce to ONE root cause**
   (item 1): the package gate reported BLOCKED_BY_UPSTREAM_TEST_FAILURE
   against the headless suite and never produced a package. Full
   contract, evidence and the next-run items: the delivery `notela.md`.

---

## Prior handoff (superseded 2026-12-02) — run 46245169979 repaired (CodeQL #369/#370, open-alert recognition, THE desktop-UI root cause) + the operator's desktop surface shipped (attachments, model selection everywhere, LM Studio-style load options, text/icon scales, driver-update truth) (2026-11-29)

Read this BEFORE touching the shell assets, the CodeQL workflow or the
Models surface again. The decisive facts:

1. **ICON SIZES BELONG TO THE CASCADE — `icon()` must NEVER set inline
  width/height.** The inline `width/height:100%` on every SVG overrode
  `.rail-item svg`/`.iconbtn svg`; indefinite containers then resolved
  the replaced element to 300×150 (rail icons ~200px, palette button
  612px) — THE reported "desktop UI is still broken". If you add an
  icon context, size it in CSS (`--icon-*` tokens), never inline.
2. **The CodeQL run goes GREEN by RECOGNIZING alerts** (owner directive,
  run 46245169979): the export job's "Open-alert recognition" step
  verifies the report's `SUMMARY BY STATE` (missing = fail closed — a
  broken report, not an alert), warns with the count, exits 0. Do NOT
  reintroduce exit-1-on-open; also do NOT touch the query suites. The
  prior verdict step carried a malformed unterminated `echo` that broke
  at zero alerts — keep the final line quoted.
3. **Frame tracks are `minmax(0, 1fr)`** (layout.css + adaptive.css). A
  bare `1fr` track's auto minimum is the widest min-content; the nowrap
  statusbar text pushed the whole grid to 546px at 390px. Keep the
  ellipsis truncation on `.brand-name` / `#core-state` / statusbar
  spans — they are load-bearing, verified at 390px exactly.
4. **The shell's load-options panel is DATA-DRIVEN** (`LOAD_OPTION_SPEC`
  in app.js): rows and the patch builder come from ONE spec keyed to
  real `/api/config` fields; numbers are coerced to the stored field
  type (the core's json decoder rejects string-into-int). The sampling
  gate answers invalid values with the exact rule — rendered on
  `#opt-state`, not only a toast.
5. **Attachments flow through the core's staging pipeline only**: the
  composer uploads multipart to `/api/attachments?sessionId=`, chips
  render `{id,name,size}`, ids ride `/api/run` as `attachmentIds`, the
  association lands in the session context. Never touch staging paths
  in the UI.
6. **Background pollers are QUIET** (`api(path, {quiet:true})` never
  toasts) and the download poll runs only on the Engines surface or
  while a download is in flight (`downloadPollNeeded()`).
7. **Driver-update truth ships in `/api/environment`** (`gpuView` embeds
  `hardware.GPU` + `driverUpdate{url,note}`; `driverUpdateFor` maps
  vendor → official page; Apple/unknown = guidance only, no invented
  URL; the JSON shape is pinned by `TestGPUViewJSONKeepsFieldShape`).
8. The two CodeQL alerts on that commit (#369 unused `res` @1033, #370
  unused `editedJob` @1188) are closed by removal; the icon cascade fix
  + the feature block are verified live (headless Chrome + a real core
  through a same-origin bridge). Hosted CI on the candidate: NOT RUN
  (no push authorized) — RED naming applies to this candidate.

## CURRENT HANDOFF (SUPERSEDED 2026-11-29 by the run 46245169979 handoff above) — run 46208038529 repaired (gofmt scope, alert #368, open-only alert report), the Android lane restored as the webworkspace-era cross-compile, the code-only video engine + live editing + merging shipped (2026-11-29) — supersedes all handoffs below

Read this BEFORE touching the asset surface, the platform matrix or the
CodeQL workflow again. The decisive facts:

1. **THE GOFMT GATE SCOPE IS `cmd internal scripts` — NEVER re-list a
  retired directory.** Run 46208038529 failed all four lanes because the
  scope still carried `ui` after the tree deletion: gofmt exits 2 at
  INVOCATION (`lstat ui: no such file or directory`), which reads as
  "gofmt invocation failed", not as a formatting violation. Every lane
  script (linux.sh, macos.sh, windows.ps1) and the Builder Blueprint's
  checkpoint text carry the corrected scope; keep them in parity.
2. **CODEQL #368 (js/xss-through-dom) — the barrier is `encodeURI` at the
  sink.** The query (XssThroughDomQuery.qll) taints the RESULT of
  `URL.createObjectURL(file)` from its threat-model source (file input)
  via an EXPLICIT additional flow step, and `thumb.src` is a
  WriteUrlSink; the ignore-pair only covers `.src`-read sources. The
  query's own sanitizer set (UriEncodingSanitizer) is
  `encodeURI`/`encodeURIComponent`/`escape` — the shell assigns
  `thumb.src = encodeURI(afImageURL)` (a byte-for-byte no-op on blob:
  URLs). Do not remove the wrapper and do not assign DOM-derived values
  to URL sinks raw anywhere else.
3. **THE ALERT REPORT LISTS OPEN ISSUES ONLY** (owner directive, 2026-11-29).
  The fetch stays unfiltered so SUMMARY BY STATE proves completeness; the
  ALERT INVENTORY section and the severity summary describe state=open
  alerts only. The open-alert verdict step still fails the job on any
  open alert — do not weaken it.
4. **THE PLATFORM MATRIX IS FIVE TARGETS AGAIN** — windows-x64,
  linux-x64, macos-arm64, macos-x64 and android-arm64 (run 46208038529
  work order). The android lane is the webworkspace-era pure-Go
  cross-compile (`scripts/build/android.sh`: GOOS=android GOARCH=arm64,
  CGO disabled, headless tags; portable DEVELOPMENT/TEST tar.gz with
  BUILD-INFO + honest README). It is NOT the retired mobile-shell
  packaging: gomobile/gobind/cmd/sheytan-mobile stay banned
  (mobile_dependency_contract_test.go pins those tokens and paths), and
  the iOS lanes stay banned. Never claim APK or on-device runtime for
  the android artifact — the lane's README states the boundary.
5. **THE CREATOR'S NEW CORE SURFACES.** motion.go is the code-only video
  engine: a validated spec (hard bounds, DisallowUnknownFields) renders
  DETERMINISTIC frames into a seamlessly looping GIF (loop count 0;
  every primitive is periodic with period 2π). quality.go is the
  automatic low-quality gate — ReviewQuality runs inside
  ParseModelResult AND ExportCustom AND Merge; a rejected result is
  typed ErrLowQuality, never sticker-warned. service.go drains ONE
  bounded queue (64) with a FIXED 2-worker pool; jobs are
  queued/running/done/failed with observable positions and a bounded
  event trace; Delete refuses in-flight jobs; Clear keeps them.
  ExportCustom re-validates operator edits through ValidateEditedFiles
  — the presentation never validates, the core owns every refusal.
  The shell records video through MediaRecorder with honest capability
  detection (MP4 only when truly produced, else WebM, said as such).
6. **THE SHELL CSP SCAN ALLOWS ONE EXTERNAL SPELLING**: navigation anchors
  with rel="noopener" (the footer GitHub link,
  https://github.com/SHEYTANx13). Everything else remote stays a hard
  test failure (webshell_test.go TestShellAssetContract). Keep new
  external references inside that exact shape.

## CURRENT HANDOFF — CodeQL #366 provably closed, the CodeQL evidence surface fixed, Go-GUI/GoGPU removed, GUI Asset Creator + Builder Blueprint shipped (2026-11-29) (superseded)

Read this BEFORE touching the web shell, the CodeQL workflow, the renderer
registry or the asset surface again. The decisive facts:

1. **CODEQL #366 — THE QUERY SOURCE DECIDES.** The alert reopened because
  the earlier "typed Map.get" claim was wrong: the taint configuration
  (github/codeql, javascript/ql/lib/semmle/javascript/security/dataflow/)
  explicitly tracks a user-controlled key through `Map.get(key)` into the
  `maybe-non-function` state, and `CalleeAsSink` covers BARE variable
  invocations (`not invk.getCallee() instanceof DotExpr`), excluding only
  `foo.bar()` forms. The barrier that works is `FunctionCheck` — the
  `typeof loader === "function"` guard now at app.js `show()`. Do NOT
  replace it with a truthiness check, and do not route user-controlled
  ids into bare calls anywhere else.
2. **THE CODEQL RUN IS NOW A GATE ON OPEN ALERTS.** export-alert-report
  ends with an open-alert verdict step (reads `SUMMARY BY STATE` from
  reports/code-scanning-alerts.txt; any `open:` count > 0 fails the job;
  a missing summary fails closed). The collector artifact is uploaded
  with `archive: false` (ONE plain .txt) and mirrored into the step
  summary. If the run goes red with an open alert, FIX THE SOURCE — do
  not weaken the verdict.
3. **GO-GUI / GoGPU ARE GONE — AND CONTRACT-PINNED GONE.** No `ui/gogui`,
  `cmd/sheytan-mobile`, `cmd/sheytan-renderprobe`, `internal/render`,
  `internal/renderstate`, `internal/renderboot`,
  `internal/platform/providers_gogui.go`, no go-gui/gogpu/goffi/purego
  module graph, no Android lane. releasecontract now FAILS on
  reappearance; renderer registry test pins the removal; the webshell
  registry contract pins the exact 10 primary + 5 utility IA (Go registry
  == index.html sections == app.js REGISTRY — the ONE IA).
4. **THE GUI ASSET CREATOR (`internal/assetforge` + view `assetforge`).**
  The model proposes, the core validates: strict envelope
  (DisallowUnknownFields + whole-payload), per-kind extensions, safe
  paths, hard bounds, fail-closed SVG review (REJECT, never rewrite), a
  validated 3D spec, and a deterministic three.js composer — model code
  is NEVER executed. Grounding: Go palette extraction from a reference
  picture (+ optional message-images vision path). Export: Go-composed
  zip with the SHEYTAN license header + tag on every human-readable file.
  The shell serves the vendored three.js at /vendor/three from the SAME
  embedded pin the 3D Studio uses (no CDN, no import maps; the preview
  orbit is first-party).
5. **THE BUILDER BLUEPRINT (view `blueprint`).** The 0-to-100 guide lives
  as first-party data in asset-adjacent module blueprint.js (prompt + Go
  code + checkpoint per step, progress persisted). Keep steps aligned
  with the repo's real architecture when the architecture changes.
6. **THE LOADING LANGUAGE.** Boot splash + generation overlay share the
  sigil stage (CSS 3D rings + pentagram); motion.css kills it under
  prefers-reduced-motion. Do not add a second loading spinner.

Wails stays pinned at v3.1.0 and Go at the go.mod toolchain (go1.27.4 ==
the CI setup-go pin) — unchanged, version-matched. Hosted verification on
this candidate is NOT RUN (no push authorized): the status-naming policy
therefore keeps the delivery RED until a hosted platform build + CodeQL
run lands green on the exact final commit.

---

## Historical context (still true)

- The 45634345922 flip made the web shell the product UI on every
  packaged desktop (`-tags webworkspace` everywhere, `SHEYTAN_UI=fyne`
  retired typed, ui/fyne deleted, client cluster moved verbatim to
  `internal/coreclient`, artifacts upload unpacked portable trees,
  gen-syso writes the .syso into the app package directory).
- `ui/gogui` survives as the ANDROID mobile shell (cmd/sheytan-mobile)
  and the native IA mirror the webshell contract test pins against —
  it is NOT dead code; desktops never boot it (SHEYTAN_UI=auto
  resolves to the web host).
- The 45716559459 pass fixed the darwin cgo type contract
  (`count := int(n)`), the linux `gtk3` backend tag, the stale windows
  gate path (`internal/coreclient`) and the nested android APK
  directory; its shell upgrades (splash, skeletons, Multi-Agent
  surface, live model load options, GPU & drivers card,
  Permissions-Policy/COOP/CORP hardening) are all on main via that commit.
- CodeQL #366 (unvalidated dynamic method call) and #367 (unused
  variable) are closed at the root on main: the loader table is a
  `Map` with a typed `loaders.get(id)` call (see item 11 above).
- The darwin walk has TWO enumeration sources (proc_listallpids, then
  BSD sysctl KERN_PROC_ALL), fails typed only when both refuse, and
  front-loads the walk-diag inside the evidence window. Do NOT re-apply
  errno-only patches.
- The stress gate follows the workflow forward: accepted SHAs track the
  dependabot pins; the Linux dependency contract is the web-shell era
  (GTK3 + WebKit2GTK-4.1 REQUIRED; GTK4/WebKitGTK6 and Qt banned).
- LESSON (45716559459): `CGO_ENABLED=0 go vet` on darwin EXCLUDES every
  cgo file — the hosted darwin lanes are the only compile authority for
  `identity_darwin.go`; review C-int/Go-int mixing line-by-line.
- LESSON (46050871166, this sandbox): after writing files via tools,
  RE-RUN the touched suite before trusting a pass — one stale-compile
  artifact made a byte-identical needle check fail until the test file
  itself was content-changed; gofmt -w everything edited.
