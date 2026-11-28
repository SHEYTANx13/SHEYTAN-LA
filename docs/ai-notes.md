# AI Notes — Current Technical Hand-Off

**This is the only file AI agents freely update.** It carries the
current working state an agent needs BEFORE reading code: live
constraints, blockers, known evidence and the next actionable step.
It is a snapshot, not a diary — per-session narratives, per-run recaps
and finished task lists live in git history and
[`changelog.md`](changelog.md). Do not append a new diary entry each
session; rewrite this note so it stays true.

---

## CURRENT HANDOFF — run 46175462800 + CodeQL 46175462798 repair: the darwin suite and dead-owner contract green again, the CodeQL alert export hardened, the Windows palette overlay fixed, the console-flash spawn class closed (2026-11-29) — supersedes all handoffs below

Read this BEFORE touching the darwin proc identity, the CodeQL export
workflow or the web shell again. The decisive facts of this update:

1. **DARWIN — THE POLICY SUITE AND THE DEAD-OWNER CONTRACT.** The
   run-46175462800 hosted evidence carried exact failure messages:
   (a) `TestSanitizePIDListPolicy` case 3 carried FOUR zeroes of 10
   entries (40%) while the documented policy fails a >¼ majority typed —
   a FIXTURE error (the test is darwin-only and never ran before being
   pushed; linux suites cannot execute it). The fixture now carries 2 of
   10 and the 40% list is its own fail-closed case. A linux-runnable
   harness of the exact `sanitizePIDList` policy against the exact
   fixture table is the local proof (all 9 cases green).
   (b) `TestListeningProcessDeadOwnerRefused` died with "start-time
   probe for pid 5614 returned 1 of 136 bytes" on BOTH lanes: a SHORT
   non-negative `PROC_PIDTBSDINFO` answer with a cleared errno is the
   kernel's degenerate mid-reap/mid-recycle answer; the fixed-size
   flavor never answers short for a live inspectable process.
   `processStartTimeImpl` (identity_darwin.go) now returns the typed
   `ErrProcessNotFound` for it. `TestSanitizePIDListPolicy` and the
   sanitize policy live in identity_darwin_path.go (pure Go, every
   darwin build variant).

2. **CODEQL EXPORT — EVENTUAL CONSISTENCY.** The alert list is
   eventually consistent while the five analyze legs' SARIF uploads are
   still being indexed (the export job started 2 s after the go leg
   ended in the failing run), and the workflow was UNCHANGED between the
   passing and failing runs. The fetch now retries BOUNDED (3 attempts,
   5 s apart) and the generator collapses byte-identical duplicate alert
   records across pages (pagination shift, counted in the report);
   conflicting duplicates and invalid records still fail closed. Fixtures
   for all five generator classes are exercised locally.

3. **WEB SHELL — THE HIDDEN-ATTRIBUTE RULE.** The palette backdrop's
   author-origin `display: flex` overrode the UA `[hidden] { display:
   none }` (author origin beats UA origin regardless of specificity) —
   the command palette rendered ALWAYS VISIBLE over the whole shell: the
   reported Windows "one search box that works above everything and
   nothing else". `.palette-backdrop[hidden] { display: none }` in
   panels.css re-enforces the state. When adding an overlay: never rely
   on the UA rule for an element whose class carries a `display` value —
   add the author `[hidden]` override.

4. **WINDOWS CONSOLE FLASH — `proc.Hide` EVERYWHERE.** The proc package
   contract ("use it everywhere the app spawns a subprocess") is now
   actually universal at the console-flash sites: engine capability
   probe, git indexing + lab diff, MCP stdio servers, custom-tool
   execution, netsh firewall probes, rundll32 URL open, nvidia-smi GPU
   probe. The deliberate "open terminal here" action stays the ONLY
   visible console (directly user-requested). On Windows Hide sets
   `CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP | HideWindow`; no-op
   elsewhere.

5. **ENGINE DISCOVERY/DOWNLOAD — VERIFIED, DO NOT REWRITE.** Tiered
   discovery (Tier 0/1 boot path, Tier 2 bounded background scan via
   Rediscover) imports an existing compatible engine BEFORE any
   download; identity-based update skip (`EffectiveInstalledEngineTag`);
   staged `.part` + HTTP-Range resume; byte-identical install dedupe;
   install lock + lease. The "downloading engine …" x2 log lines are two
   records of ONE staged download (caller entry + staged installer), not
   two transfers. Shutdown-cancel warnings ("release list via API failed
   … context canceled") during close are benign.

Evidence class: local-static — gofmt clean; headless build + full
internal suite green (linux/amd64, go1.27.4 == CI toolchain);
windows/amd64 cross-vet of every touched package; `GOOS=darwin
CGO_ENABLED=0 go vet ./internal/proc/`; the sanitize policy harness
green; webshell + releasecontract green; CodeQL generator fixtures
green; `node --check app.js`; workflows YAML-valid; lane scripts
`bash -n` clean. NOT RUN locally: native darwin CGO compile/tests (no
macOS SDK — the hosted darwin lanes remain the compile authority), the
real WebView runtimes, the hosted platform build + CodeQL on the
candidate (no remote operations authorized).

Next actionable step: push the candidate (operator authorization
required) and let the hosted platform build + CodeQL run on it. A green
run on that exact state justifies the STEM delivery naming.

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
