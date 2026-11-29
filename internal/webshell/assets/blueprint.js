/* SHEYTAN-LA Builder Blueprint — the 0-to-100 guide for building a
   laboratory like this one with your desired AI. First-party content:
   every step carries the PROMPT to send to your AI, the Go code that
   should come out of it, and the CHECKPOINT that proves it. All text
   enters the DOM via textContent — the guide never interprets content
   as markup. Progress persists per origin (best effort, guarded). */

const BP_STEPS = [
  {
    id: "foundations",
    title: "0. Foundations — decide the shape before the first file",
    goal: "One Go core, one web shell, one WebView host. Write the three non-negotiables down: the model proposes and Go validates; the frontend is never a security boundary; every claim carries evidence.",
    prompt: "You are the principal engineer of a local-first AI laboratory. Architecture: Go owns ALL logic, state, security and OS integration; Wails v3 hosts a web shell (HTML/CSS/vanilla JS) as the presentation; there is no second UI toolkit and no network listener. Produce: (1) the module layout, (2) the package boundaries, (3) the ten things the frontend may NEVER own.",
    code: `module github.com/you/your-lab

require github.com/wailsapp/wails/v3 v3.1.0

// internal/        the core: llm, api, webshell, webworkspace, ...
// cmd/<app>        the single entrypoint
// internal/webshell/assets  the ONE presentation surface`,
    checkpoint: "`go build ./...` compiles an empty-but-real core; the layout document names every package's single responsibility.",
  },
  {
    id: "toolchain",
    title: "1. Toolchain — pin everything, trust nothing mutable",
    goal: "One Go toolchain version everywhere (go.mod toolchain directive), one formatter, action pins as immutable commit SHAs, and no @latest installs in any script.",
    prompt: "Pin my Go toolchain in go.mod (toolchain go1.27.4), make CI use exactly that version, and give me the policy: every GitHub Action referenced by immutable commit SHA with a version comment, every CLI tool installed at an exact recorded version. Output the go.mod block and the CI policy comments.",
    code: `// go.mod
go 1.26.0
toolchain go1.27.4

// CI: actions/checkout@<40-hex-sha> # v7  — never a mutable tag`,
    checkpoint: "`gofmt -l cmd internal ui scripts` is empty on a fresh clone, and a grep for @latest in scripts/ finds nothing.",
  },
  {
    id: "core-config",
    title: "2. The core: configuration and atomic persistence",
    goal: "Configuration is one typed document the core owns. Saves are atomic (temp file + rename), redacted on read, and merged field-wise — a patch never erases fields the UI does not mention.",
    prompt: "Write a Go config package: one Config struct with json tags, Load/Save with atomic write (write temp, fsync, rename), a deep-merge Patch function that only touches provided fields, and redaction for secret fields. Include table-driven tests for merge and redaction.",
    code: `func (c *Config) Patch(in map[string]any) error {
    // deep-merge ONLY the provided fields; typed per-field validation
    // happens here, never in the frontend.
}

func Save(path string, cfg *Config) error {
    tmp := path + ".tmp"
    // write, fsync, close, os.Rename — a crash never truncates the file.
}`,
    checkpoint: "A test kills the process mid-save and the old config still loads; a patch with one field leaves the other nine untouched.",
  },
  {
    id: "process-safety",
    title: "3. Process safety — every subprocess spawn goes through ONE seam",
    goal: "One helper owns spawn hygiene (console-less windows, process groups, cancellation, bounded logs). A console flash on Windows is a defect; a shell window is only ever opened when the user asks for it.",
    prompt: "Write a Go proc package with Hide(cmd) that sets Windows CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP and hides the window, is a no-op elsewhere, and with helpers for bounded-output command runs. Give me the rule: every exec.Command in the app must route through this package, and audit my tree for violations.",
    code: `func Hide(cmd *exec.Cmd) {
    if runtime.GOOS == "windows" {
        cmd.SysProcAttr = &syscall.SysProcAttr{
            CreationFlags: CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP,
            HideWindow:    true,
        }
    }
}`,
    checkpoint: "A grep finds zero raw exec.Command sites outside the proc package, and the UI never flashes a console window on Windows.",
  },
  {
    id: "engine-layer",
    title: "4. The engine layer — discover, adopt, update, verify",
    goal: "Treat the inference engine as a managed binary: discover an existing compatible install first (no double downloads), stage downloads as .part files with resume, verify identity before adoption, and serialize installs behind a process-wide lock.",
    prompt: "Design a Go engine manager with: tiered discovery (quick paths, then bounded parallel full scan), adoption of an existing compatible binary BEFORE any download, staged .part downloads with HTTP-Range resume and bounded retries, byte-identity checks, and a cross-process install lease. Every state transition is logged and testable.",
    code: `type EngineManager struct { /* discovery, updater, installer, lease */ }

// tryImportDiscoveredEngine: an existing compatible binary is adopted
// BEFORE any download — "downloading" twice is a defect, not a feature.`,
    checkpoint: "A second update check with an unchanged installed tag performs zero transfers, and the logs show ONE staged download per update.",
  },
  {
    id: "generation",
    title: "5. Generation — one Backend interface, typed and cancelable",
    goal: "All model traffic flows through one interface: Generate (non-streaming) and StreamGenerate (streaming), both honoring context cancellation. Backends are adapters over real engines — never a wrapper that fakes responses.",
    prompt: "Write a Go llm.Backend interface: Name, Start/Stop, Health, LoadModel, Generate, StreamGenerate, Cancel, ModelInfo, Metrics. Implement a llama.cpp adapter over the OpenAI-compatible endpoint with strict response decoding, and a selection layer that honors the user's backend choice and reports its fallback reason instead of silently swapping.",
    code: `type Backend interface {
    Generate(ctx context.Context, req *ChatRequest) (*ChatResponse, error)
    StreamGenerate(ctx context.Context, req *ChatRequest,
        onEvent func(StreamEvent) error) (PerfStats, error)
    // Cancel: cooperative; context-based engines return ErrCancelContextBased.
}`,
    checkpoint: "Cancelling a stream stops the request promptly, and a forced fallback logs WHO fell back and WHY — never a silent swap.",
  },
  {
    id: "shell",
    title: "6. The shell — one origin, one CSP, zero frameworks",
    goal: "The web shell is served by the core on ONE origin with a strict CSP (script-src 'self', no inline). Views are sections driven by one registry; the same bytes serve the desktop window and the browser.",
    prompt: "Build a Go webshell package: //go:embed assets, an http.Handler that sets nosniff, frame-deny, referrer-policy, a strict same-origin CSP and Permissions-Policy, serves embedded assets with exact MIME types, passes /api/* to the core handler, and falls back to index.html for deep links (hash routing owns navigation). Include traversal and header tests.",
    code: `h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; "+
    "style-src 'self'; img-src 'self' data:; connect-src 'self'; "+
    "object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
name := path.Clean("/" + r.URL.Path) // no traversal escape`,
    checkpoint: "The contract test walks the embedded tree, pins every workspace id, and a hostile path answers with the shell — never a file.",
  },
  {
    id: "registry",
    title: "7. Registry and adaptive layout — ONE IA, two compositions",
    goal: "One ordered registry is the whole information architecture. Wide and narrow are recompositions of the same views (never a second mobile app); width classes come from real content width, and touch floors are enforced in CSS.",
    prompt: "Give me the shell registry pattern: a Go registry (id, title, kind) mirrored by the JS router, screen classes compact/medium/expanded/wide from shared width bands, coarse-pointer 44px touch floors, safe-area insets, and reduced-motion support. Include the contract test that fails when the Go registry and the JS registry diverge.",
    code: `@media (pointer: coarse) {
  .btn { min-height: var(--touch-floor); }   /* --touch-floor: 44px */
  input, textarea, select { min-height: var(--touch-floor); font-size: 16px; }
}`,
    checkpoint: "The contract test fails when an id exists on one side only, and a 360px window shows the narrow composition without horizontal scroll.",
  },
  {
    id: "api",
    title: "8. The API surface — typed errors, method-strict routes",
    goal: "Every route is method-strict, validates input at the boundary, and answers failures with actionable typed errors. The frontend renders the error text; it never invents one.",
    prompt: "Write my api package conventions: a Server with one mux, handlers that switch on method and answer 405 otherwise, MaxBytesReader on every body, json decoding with explicit error mapping, and a writeErr helper that wraps typed sentinel errors. Show the pattern for async jobs: accept -> jobId -> observe.",
    code: `func writeErr(w http.ResponseWriter, code int, err error) {
    framedJSON(w, code, map[string]string{"error": err.Error()})
}

// Async contract: POST returns {jobId}; GET /api/.../job/{id} observes
// running -> done | failed with the typed error text verbatim.`,
    checkpoint: "Every handler answers 405 on the wrong method, and every failure carries a sentence an operator can act on.",
  },
  {
    id: "assets",
    title: "9. An asset pipeline the model cannot corrupt",
    goal: "When the AI produces artifacts, Go validates everything: one strict JSON envelope, bounded sizes, traversal-proof paths, extension allowlists, and a fail-closed safety review (SVG: no scripts, no handlers, no external refs). Export is composed by Go.",
    prompt: "Write a Go assetforge package: a strict JSON envelope parser with DisallowUnknownFields and whole-payload consumption, per-kind extension allowlists, path rules (no traversal, no absolutes, no dotfiles), an XML-token SVG review that REJECTS script/on*/external refs instead of rewriting, and a deterministic three.js scene composer from a validated spec. Table-driven tests for every refusal.",
    code: `dec := json.NewDecoder(bytes.NewReader(raw))
dec.DisallowUnknownFields()
if dec.More() {
    return nil, fmt.Errorf("%w: trailing content after the JSON object", ErrBadOutput)
}`,
    checkpoint: "Hostile fixtures (script SVG, traversal path, wrong kind, prose answer) all fail with typed errors — and the tests pin it.",
  },
  {
    id: "security",
    title: "10. Security boundaries — fail closed, everywhere",
    goal: "Validate at every trust boundary: transport limits before decode, path safety before any file touches disk, approvals for destructive operations in Go, and no capability the frontend can grant itself.",
    prompt: "Audit my design for the boundary classes: file paths, subprocess execution, archive extraction, downloads, untrusted model output, the WebView bridge and secrets in logs. For each, give me the fail-closed rule and the test that proves it. No new dependencies unless a rule cannot hold without one.",
    code: `// The rule set (each with a test):
//  - paths:  path.Clean + segment allowlist, refusal over rewrite
//  - exec:   ONE spawn seam, bounded output, no shell interpolation
//  - zip:    entry-name validation before any Write
//  - logs:   a redaction pass with a secret-pattern fixture suite`,
    checkpoint: "The boundary test suite is red whenever a rule is removed — the suite IS the boundary.",
  },
  {
    id: "testing",
    title: "11. Testing — headless truth, not device luck",
    goal: "The suite runs headless on every OS: pure-Go packages, table-driven tests, typed errors, contract tests that walk real files, GOOS cross-vets for platform-gated code, and fixtures for machine-managed content.",
    prompt: "Set up my test posture: everything testable with -tags headless on linux; contract tests that read the real assets/workflows and fail loudly; GOOS cross-compilation vets for every platform-gated package; and a fixtures script for generated content. Output the Makefile targets and the test file skeletons.",
    code: `go test ./internal/... -tags headless -count=1
CGO_ENABLED=0 GOOS=windows go vet -tags webworkspace ./internal/...
CGO_ENABLED=0 GOOS=darwin  go vet ./internal/...`,
    checkpoint: "`go test ./internal/... -tags headless -count=1` is green on a cold machine, and the cross-vets cover every build-tag seam.",
  },
  {
    id: "ci",
    title: "12. CI — the hosted matrix is the authority",
    goal: "One platform matrix, one evidence ladder. CI owns: formatting, vet, tests, release contracts, packaging and the security scanner. Local green is never the shipped claim — the exact-commit hosted run is.",
    prompt: "Design my CI: a build matrix (windows-x64, linux-x64, macos-arm64, macos-x64), CodeQL on every language I ship with security-and-quality queries, an errors/warnings collector that uploads ONE curated plain-text report, and a final verdict job. Artifact policy: curated evidence only, never raw logs.",
    code: `strategy:
  fail-fast: false
  matrix: { target: [windows-x64, linux-x64, macos-arm64, macos-x64] }
# CodeQL: queries: security-and-quality — catch errors better, never weaken.`,
    checkpoint: "A red lane blocks the verdict job; the collected report names the first failing step with file:line — no artifact archaeology.",
  },
  {
    id: "packaging",
    title: "13. Packaging and smoke — prove the artifact runs",
    goal: "Package the real binary with its metadata, then SMOKE IT: launch, handshake with the core, one real read, clean close. An installer is not evidence; a running window is.",
    prompt: "Write my packaging script for a portable zip: stage the tree, stamp BUILD-INFO from the Go version authority, gate sizes, then a smoke phase that launches the app, waits for the core handshake, performs one real API read and closes cleanly — failing the phase on any miss.",
    code: `# BUILD-INFO.txt is generated FROM the Go source of truth, never typed twice.
./sheytan-local-agent --smoke \\
  && test -f "$APPDATA/YourLab/app.log" \\
  && grep -q "core handshake successful" "$APPDATA/YourLab/app.log"`,
    checkpoint: "CI fails when the smoke cannot read the core, even though the binary compiled perfectly.",
  },
  {
    id: "docs",
    title: "14. Documentation lifecycle — one canonical home per topic",
    goal: "Docs describe the real application. Every topic has ONE canonical document; behavior changes update it in the same change; superseded content is removed, not layered; retirement is recorded so nothing drifts back.",
    prompt: "Give me the documentation lifecycle rules: canonical ownership per topic, in-place replacement of outdated passages in the same change, a retirement register (mechanism, replacement, reason, migration caveat), and changelog/worklog conventions. Show the checklist an agent must run after editing any doc.",
    code: `## Retirement register entry (docs/retired.md)
| Mechanism | Replacement | Reason | Migration caveat |`,
    checkpoint: "A grep for the retired mechanism's paths finds nothing outside the register, and every doc link resolves.",
  },
  {
    id: "agent",
    title: "15. Working WITH your AI — the propose/verify loop",
    goal: "Treat the model as a proposal engine: it proposes, the tools execute, the laboratory verifies. Small steps, focused tests after each change, full diff inspection, and no gate ever weakened to fit a schedule.",
    prompt: "You are my implementation agent. Rules: inspect the live tree before every change; smallest complete change; typed errors; add a regression test with every fix; update canonical docs in the same change; never weaken a test or gate to pass. Restate these rules and ask for the first task.",
    code: `// The loop, in your repository's own words:
//   the model proposes. the tools execute. the laboratory verifies.`,
    checkpoint: "Your run notes record every disposition (fixed / stale / unrelated / unresolved) — nothing silently disappears.",
  },
  {
    id: "ship",
    title: "16. Ship — honesty is the release gate",
    goal: "Version from the source of truth, brand with one stage constant, keep the release contract tests red-hot, and name every claim with its evidence class. ALPHA until it is actually ready.",
    prompt: "Wire my release honesty: AppVersion from a Go resolver (strict semver), one user-facing stage constant, a release-contract suite that fails on installer remnants / retired artifacts / stale pins, and a delivery checklist that separates local, hosted, runtime and security evidence.",
    code: `var Stage = "ALPHA" // the ONLY user-facing identity until it ships for real`,
    checkpoint: "The verdict you publish matches the evidence ladder exactly — no claim above its class.",
  },
];

const BP_KEY = "sheytan-blueprint-progress-v1";

let bpBound = false;
let bpOpen = "";
let bpDone = {};
let bpQuery = "";

function bp$(sel) { return document.querySelector(sel); }

function bpEl(tag, cls, text) {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== undefined) node.textContent = text;
  return node;
}

function bpLoadProgress() {
  try {
    const raw = window.localStorage.getItem(BP_KEY);
    if (raw) bpDone = JSON.parse(raw) || {};
  } catch (err) { /* private-mode or disabled storage: progress stays in-memory */ }

  if (typeof bpDone !== "object" || bpDone === null) bpDone = {};
}

function bpSaveProgress() {
  try {
    window.localStorage.setItem(BP_KEY, JSON.stringify(bpDone));
  } catch (err) { /* as above — never a crash */ }
}

function bpMatches(step) {
  if (!bpQuery) return true;
  const hay = (step.title + " " + step.goal + " " + step.prompt + " " + step.code).toLowerCase();
  return hay.includes(bpQuery);
}

function bpRenderProgress() {
  const badge = bp$("#blueprint-progress");
  if (!badge) return;
  const total = BP_STEPS.length;
  const done = BP_STEPS.filter((s) => bpDone[s.id]).length;
  badge.textContent = done + " / " + total;
  badge.className = "badge " + (done === total ? "ok" : "");
}

function bpRenderSteps() {
  const host = bp$("#blueprint-steps");
  if (!host) return;
  host.textContent = "";

  let shown = 0;
  for (const step of BP_STEPS) {
    if (!bpMatches(step)) continue;
    shown += 1;

    const li = bpEl("li", bpOpen === step.id ? "selected" : "");
    const main = bpEl("div", "grow");
    main.appendChild(bpEl("div", null, step.title));
    const state = bpEl("div", "sub", bpDone[step.id] ? "checkpoint passed" : step.goal.slice(0, 72) + "…");
    main.appendChild(state);
    li.appendChild(main);

    const toggle = bpEl("button", "chip");
    toggle.type = "button";
    toggle.textContent = bpDone[step.id] ? "✓" : "mark";
    toggle.setAttribute("aria-label", (bpDone[step.id] ? "Unmark " : "Mark ") + step.title);
    toggle.addEventListener("click", (e) => {
      e.stopPropagation();
      if (bpDone[step.id]) delete bpDone[step.id];
      else bpDone[step.id] = true;
      bpSaveProgress();
      bpRenderSteps();
      bpRenderProgress();
      if (bpOpen === step.id) bpRenderDetail(step);
    });
    li.appendChild(toggle);

    const open = () => {
      bpOpen = step.id;
      bpRenderSteps();
      bpRenderDetail(step);
    };
    li.addEventListener("click", open);
    li.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        open();
      }
    });
    host.appendChild(li);
  }

  if (!shown) host.appendChild(bpEl("li", "muted", "no step matches that filter"));
}

function bpRenderDetail(step) {
  const body = bp$("#blueprint-body");
  const title = bp$("#blueprint-title");
  const copy = bp$("#blueprint-copy");
  if (!body || !title) return;

  title.textContent = step.title;
  body.textContent = "";

  const goal = bpEl("div", "kv");
  goal.appendChild(bpEl("span", "k", "Goal"));
  goal.appendChild(bpEl("span", "v", step.goal));
  body.appendChild(goal);

  const promptHead = bpEl("h3", null, "The prompt to send");
  body.appendChild(promptHead);
  body.appendChild(bpEl("pre", "blueprint-prompt mono", step.prompt));

  const codeHead = bpEl("h3", null, "The Go code it should produce");
  body.appendChild(codeHead);
  body.appendChild(bpEl("pre", "blueprint-code mono", step.code));

  const check = bpEl("div", "kv");
  check.appendChild(bpEl("span", "k", "Checkpoint"));
  check.appendChild(bpEl("span", "v", step.checkpoint));
  body.appendChild(check);

  if (copy) {
    copy.hidden = false;
    copy.onclick = () => {
      navigator.clipboard.writeText(step.prompt).then(() => {
        copy.textContent = "Copied ✓";
        window.setTimeout(() => { copy.textContent = "Copy the prompt"; }, 2000);
      });
    };
  }
}

function bpBindOnce() {
  if (bpBound) return;
  bpBound = true;

  bpLoadProgress();
  bpRenderProgress();
  bpRenderSteps();
  bpOpen = BP_STEPS[0].id;
  bpRenderDetail(BP_STEPS[0]);

  const form = bp$("#blueprint-search-form");
  if (form) form.addEventListener("submit", (e) => {
    e.preventDefault();
    const input = bp$("#blueprint-search");
    bpQuery = input ? input.value.trim().toLowerCase() : "";
    bpRenderSteps();
  });

  const reset = bp$("#blueprint-reset");
  if (reset) reset.addEventListener("click", () => {
    bpDone = {};
    bpSaveProgress();
    bpRenderSteps();
    bpRenderProgress();
  });
}

export function enter() {
  bpBindOnce();
}

window.SHEYTANBlueprint = { enter };
