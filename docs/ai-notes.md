# AI Notes — Current Technical Hand-Off

**This is the only file AI agents freely update.** It carries the
current working state an agent needs BEFORE reading code: live
constraints, blockers, known evidence and the next actionable step.
It is a snapshot, not a diary — per-session narratives, per-run recaps
and finished task lists live in git history and
[`changelog.md`](changelog.md). Do not append a new diary entry each
session; rewrite this note so it stays true.

---

## CURRENT HANDOFF — CodeQL #366 provably closed, the CodeQL evidence surface fixed, Go-GUI/GoGPU removed, GUI Asset Creator + Builder Blueprint shipped (2026-11-29) — supersedes all handoffs below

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
  Permissions-Policy/COOP/CORP hardening) are all on main via 2d23a59.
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
