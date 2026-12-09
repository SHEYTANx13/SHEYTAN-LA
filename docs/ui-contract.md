# UI Design Contract

**Binding for every UI/UX change.** This is the single, documented design
contract for the adaptive web shell (`internal/webshell`) — the ONE
desktop UI surface, rendered in the primary window by the web workspace
host (`internal/webworkspace`, Wails v3.1.0) on every desktop platform.
The Fyne shell generation (`ui/fyne`, retired by the run-45634345922
flip; see [`retired.md`](retired.md)) executed the original phased
contracts #1–15; its contract text lives in git history, and the rules
below carry the surviving invariants forward onto the web shell. The
Go-Gui mirror (`ui/gogui`) was REMOVED with the go-gui stack on
2026-11-29 (`retired.md`); this package's registry is the ONE canonical
IA and the shell contract test pins the assets to it.

Provenance: created by the run #123 fix session (2026-11-01) as Phase 0
of the operator-authorized UI/UX research; phases 1–2 and the v1.11.1
remediation pass executed on the Fyne shell (history in git). Rewritten
2026-11-29 (run 46131092469) as the web-shell-era contract, merging the
former TOUCH-RESPONSIVE-MATRIX, DESIGN-SYSTEM and ACCESSIBILITY topics
(the three `docs/ui/` pages) into this one document — consolidation:
same category, one home; the merged pages are retired from the tree.

---

## 1. Token source of truth

- The ONE token authority is CODE: `internal/theme` — schema-versioned,
  WCAG-contrast-validated (the catalog test gates every theme on every
  build), JSON-serializable via `Theme.JSON()`.
- The web shell consumes the tokens through `internal/webshell/assets/css/tokens.css`
  — the CSS custom properties (`--bg`, `--fg`, `--accent`, `--border`,
  `--radius*`, `--space-1..5`, `--touch-floor: 44px`) mirror the product
  token roles. A view may change density and arrangement, never the
  token language; no element file hardcodes a role outside a token.
- Type and icon density are operator-owned (2026-11-29, run
  46245169979): every typographic size in the shell derives from the
  `--fs-*` tokens, which multiply `--font-scale`; the iconography derives
  from `--icon-rail`/`--icon-btn`, which multiply `--icon-scale`. The
  scales (0.85–1.5) are set ONLY by the appearance controls
  (Settings → Appearance + the topbar A−/A+ cluster), persist in
  `localStorage` (`sheytan.ui.fontScale` / `sheytan.ui.iconScale`), and
  never touch `--touch-floor`, spacing or hit targets — shrinking text
  or icons can never break the touch floors. The brand mark keeps its
  fixed 22px identity anchor. Icon SIZES belong to the cascade: the
  `icon()` helper declares no inline width/height (the inline
  `width:100%` regression that oversized every rail icon and blew the
  topbar palette button to 612px is structurally gone).
- The per-element cascade (`assets/css/*.css`: tokens, base, layout,
  controls, rail, views, chat, panels, loading, system, adaptive,
  motion) is entered through ONE `app.css` of comments + ordered
  `@import`s — the entry shape and the same-origin CSP scan across every
  element file are pinned by the `internal/webshell` contract suite.
- Dark is the identity default; the light variant is the same role
  system re-expressed via `prefers-color-scheme`, and
  `prefers-contrast: more` raises the border floor.

## 2. Touch contract

- **The touch floor is 44px** (`--touch-floor`); 48px preferred for
  primary actions. Rail items already carry the full floor; buttons,
  inputs, icon buttons and tappable list rows reach it on coarse
  pointers via the `@media (pointer: coarse)` floors in
  `controls.css`/`views.css` — the pointer-era compact min-heights stay
  for mouse-precision surfaces.
- `touch-action: manipulation` on every interactive control: no
  double-tap-zoom ambiguity on the WebView.
- Pressed feedback is a visible `:active` state on every control class —
  essential feedback never depends on hover, which sticky-hovers or
  never fires on touch.
- Text inputs carry the 16px font floor on coarse pointers, so WebView
  focus auto-zoom can never jolt the layout on tap.
- Safe areas: `env(safe-area-inset-*)` pads the topbar, status bar and
  rail so system insets never cover controls.
- 8–12px practical spacing between adjacent targets; no essential
  action is hover-only; disabled reasons render as visible labels;
  double-submit prevention stays with the core-owned single-flight
  patterns (the UI is never the authority).

## 3. Responsive policy

ONE adaptive system in `adaptive.css`, driven by actual viewport width
(never device labels), recomposed on resize:

| Band (viewport width) | Class | Navigation |
|---|---|---|
| <600 | compact | fixed drawer rail, opened by the topbar toggle (`aria-expanded` managed) |
| 600–899 | medium | 64px icon rail |
| 900–1279 | desktop | wide rail (200px) |
| ≥1280 | wide | wide rail (240px) |

Views reflow inside the bands (`.chat-grid`, `.grid.two` collapse to one
column when needed); scroll containers carry `overscroll-behavior:
contain` and `-webkit-overflow-scrolling: touch`; clipping, overlap and
accidental horizontal scrolling are defects, not styles.

Frame tracks use `minmax(0, 1fr)`, never a bare `1fr`: a bare `1fr`
carries an AUTO minimum (the widest item's min-content), so a single
nowrap text row pushed the whole grid past a 390px viewport (measured
546px on run 46245169979 before the fix). With the zeroed track minimum
the frame clamps to the viewport and the ellipsis rules inside the
topbar (`brand-name`, `core-state`) and statusbar actually bite — the
narrow composition fits 390px exactly (verified in headless Chrome).

## 4. Interaction contracts (carried onto the web shell)

1. **Composer: Enter sends, Shift+Enter breaks the line** (hint rendered
  beside the send action).
1a. **Composer attachments** (2026-11-29; attachment-only sends fixed
  2026-12-09): the paperclip opens the WebView file picker; every picked
  file streams through the core's staging pipeline (`POST
  /api/attachments` — validate → safe staging → inspect → chunk →
  cache), renders as a removable chip with name and size, and the staged
  ids travel on `/api/run` as `attachmentIds`. Failed files surface the
  core's exact refusal; the strip clears on send and the association
  lives in the session context — the UI never touches staging paths
  itself. **A send is valid with text alone, attachments alone, or
  both**: an attachment-only send is a REAL turn — the composer
  submits it, the core composes the user turn from the staged files
  (chips render inside the message bubble), and an attachment-only
  first send titles the conversation from the staged file name. The
  upload uses the browser-generated multipart boundary (no manual
  `Content-Type` is ever set for the FormData body).
1b. **Model selection is reachable from every working surface**
  (2026-11-29; chat picker moved into the Run settings panel
  2026-12-09): the model dropdown lives in the chat surface's Run
  settings panel, the Models header carries a selector, and the
  Workspace surface lists the managed models folder as files with
  per-file Select actions —
  selection always drives the core's one chain (analyze → configure →
  load → verify) through `/api/models/select`; `.gguf` files import
  through the core's native platform picker
  (`/api/models/import/pick`), never a browser folder walk.
1c. **The LM Studio-style load-options panel** (2026-11-29) exposes the
  FULL validated surface — hardware & context (context length, batches,
  threads, GPU offload layers, flash attention, KV-cache quantization,
  mlock, cache reuse, batch threads, the GPU auto-offload posture,
  performance mode, projector offload) and sampling (temperature,
  top-P/K, min-P, max tokens, seed, repeat penalty/last-N,
  presence/frequency penalties, mirostat trio, stop) — every row
  mapping to a REAL `/api/config` field. The core validates before it
  stores; an invalid value is refused ON THE PANEL with the exact
  violated rule and fix. Empty numeric fields mean "auto".
1d. **The Run settings panel** (2026-12-09, the Playground composition):
  the chat surface is a three-zone workspace — conversations rail
  (left), transcript with the persistent bottom composer (center), and
  a collapsible Run settings panel (right) holding ONLY the
  per-request controls the core actually supports: the model picker,
  thinking depth (the four-level reasoning ladder with real numeric
  budgets — the balanced default is the core's), tool mode
  (auto/manual) and per-request net search. Every value rides the SAME
  `/api/run` request and is validated server-side; nothing decorative,
  no invented settings, and the panel collapses (aria-expanded state)
  and stacks below the transcript on narrow viewports.
2. **One destination renders once**: the route registry drives exactly
  one rail entry per view; `show()` resolves the loader through the
  typed `Map.get` allowlist (the CodeQL #366 unvalidated-dynamic-call
  class is structurally absent), `aria-current="page"` marks the active
  destination, and the view host takes focus after navigation.
3. **Boot never traps the operator**: the splash overlay is dismissed by
  the first healthy same-origin core read and by a 6s safety timeout;
  the web host performs that read BEFORE the window boots and fails
  boot typed on anything but success.
4. **The status line stays truthful**: connection state renders
  connecting / live / failed as real state; unknown renders unknown;
  no fabricated telemetry.
5. **Busy actions are visible**: in-flight actions set `aria-busy` and
  render progress; a second activation during flight is a no-op.
6. **Keyboard + palette**: Ctrl+1..9 reach the registry views, Ctrl+K
  opens the command palette (dialog role, modal focus, Escape closes),
  every control is reachable by keyboard and carries `:focus-visible`
  outlines; the skip link reaches the view host first.
7. **Reduced motion wins**: `motion.css` is the LAST cascade layer and
  kills every transition/animation under `prefers-reduced-motion:
  reduce`.

## 5. Accessibility matrix (honest rows)

- Semantic structure: landmarks (`header/nav/main/footer`), labelled
  views (`aria-labelledby`), live regions (`aria-live="polite"` on
  status/chat/log surfaces), progressbar roles with real values.
- Accessible names: icon-only actions carry `aria-label` + tooltip text.
- Screen-reader/AT verification on hardware (Narrator/NVDA/UIA,
  AT-SPI/VoiceOver): **NOT RUN** — the WebView content follows the host
  engine's accessibility implementation; no AT pass has been executed in
  this repository. AT verification of the production shell stays a
  roadmap row with the hosted/physical gates.
- The Go-Gui Windows-accessibility correction (UI Automation serves
  Narrator and NVDA on amd64/arm64) remains a recorded upstream fact of
  the REMOVED engine (2026-11-29); the engine is tripwired against
  return by the renderer registry's removal test — the accessibility
  roadmap row now applies to the production web shell.
- IME/CJK composition and RTL rendering on the web shell: NOT RUN on
  hardware; recorded, never claimed.

## 6. Evidence ladder

- `node --check internal/webshell/assets/app.js` and the
  `internal/webshell` contract suite (bundle assembly, entry shape,
  per-file same-origin CSP scan) on every change.
- `go test ./internal/webshell/ ./internal/webworkspace/ ./internal/desktop/`
  locally; the hosted lanes own the real WebView runtimes
  (WebView2/WebKit/WKWebView), the Xvfb linux launch smoke and the
  macOS/Windows launch-and-shutdown smokes.
- Every "smoother or better" claim is backed by a test or an observable;
  evidence classes never inflate (`docs/UPDATE.md` honesty rules).

## 7. Screen adaptation system (the system read mechanism)

- The shell READS its presentation environment — it never guesses it. `internal/webshell/src/screen.ts` (compiled to `/js/screen.js`, build-time only) reads the live viewport band, orientation, pointer kind, hover capability, reduced-motion / contrast / color-scheme preferences, device pixel ratio and the on-screen keyboard height (visualViewport) from the actual WebView, and re-reads on every change (resize, rotate, dock, keyboard, preference flips), coalesced to one publish per frame.
- Published state: `data-screen` / `data-orientation` / `data-pointer` / `data-hover` / `data-motion` / `data-contrast` / `data-scheme` / `data-keyboard` / `data-dpr` attributes on `<html>` (css/adaptive.css styles from them), the `--sheytan-vvh` / `--sheytan-kb` custom properties (live viewport + keyboard gap), and the `sheytan:screen` CustomEvent for JS consumers (scene hosts re-render on demand; nothing polls for layout changes).
- Per-tab container adaptation: every `.view` section carries `data-csize` — the band ITS OWN container resolves to (ResizeObserver + activation refresh), and is a CSS query container (`container-type: inline-size`). A tab recomposes by the space it actually has: a narrow inspector panel on a wide window lays out compact; a narrow window stacks everything. The bands are the shared 600 / 900 / 1280 classification of `webshell.ResolveClass` — ONE width classification, pinned by the contract suite on the Go, CSS and TS sides.
- Keyboard rule: when the system reads `data-keyboard="open"`, the scroll host lifts its bottom padding by the live gap so the last input is never buried. Touch floors, safe areas and pressed states are unchanged (sections 2 and 4).

## 8. TypeScript layer (build-time only)

- `internal/webshell/src/*.ts` is the shell's strict TypeScript layer (`strict`, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`; `tsc --noEmit` gates every build). `internal/webshell/build.mjs` compiles it with ONE pinned esbuild release to `assets/js/*.js` and writes `assets/js/ts-build.json` (per-file source+output SHA-256, tool and type-check provenance).
- The compiled outputs are COMMITTED and embedded by `webshell.go` exactly like every other asset. Node/npm run at BUILD TIME ONLY — never at app runtime, never in CI (the contract suite re-computes the manifest digests over the embedded bytes, so editing a `.ts` source without rebuilding fails the Go gate instead of silently shipping stale assets).
- The classic shell (`app.js`) and the TS modules integrate through ONE typed boundary: the shell dispatches `sheytan:view` on every workspace activation; the modules self-register and render into their own sections. No globals, no framework, no runtime Node, no CDN (the CSP and the same-origin asset scan cover the compiled outputs too).
- Migration order (incremental by design): new and migrated modules land in `src/` first (screen, mesh, studio are migrated; app.js keeps the remaining views working); a module retires from app.js only when its TS counterpart reaches parity.

## 9. Mesh Computing view (read-only)

- The Mesh workspace renders EXACTLY what `GET /api/mesh` publishes (`internal/api/mesh.go` over the runtime stack's `mesh.Manager`): availability, the owner's enabled/started state, role, the sanitized job summary and the recent-jobs list (`mesh.JobSummary` — identity, lifecycle, counters; job payload and result bytes are excluded by construction in the mesh package).
- Honesty rules: mesh is disabled by default and the tab says so in one lifecycle sentence; a fresh install shows zero jobs without dressing it up as connectivity; malformed answers degrade to an inline "mesh state unavailable", never a fake panel; every value enters the DOM via `textContent`.
- The poll is bounded and lifecycle-aware: one 15 s timer, active only while the tab is the active view AND the document is visible; leaving the tab or hiding the window stops it. The view holds no mesh authority: it never starts, stops, configures or dispatches anything (UI/UX compute is never shared — the mesh package enforces it structurally).

## 10. In-shell 3D Studio stage

- The Studio workspace renders the read-only topology INSIDE the shell from `GET /api/studio/topology` (same-origin, GET-only, no-store, 1 MiB bound, `Topology.Validate()` fail-closed; disabled state is reported honestly). The scene imports the ONE vendored Three.js module at `/vendor/three/three.module.js` (same-origin, the same pinned r187 copy AssetForge and the standalone viewer use — never a second copy, never CDN).
- The WebGL2 probe is STRICT (Three.js WebGLRenderer supports WebGL2 only since r163): without WebGL2 the stage says so and the textual topology — always rendered as the accessible equivalent — is the complete view. The canvas is `aria-hidden`; node/edge render counts are bounded (512/2048) with an honest overflow note; pixel ratio is capped at 2.
- Render-on-demand only: frames happen on activation, refresh, interaction (orbit drag/wheel) and screen-change — no permanent rAF loop; a hidden document never draws. Leaving the tab disposes geometries, materials and the renderer; context loss disposes and falls back to the textual view. The standalone loopback browser viewer remains the documented secondary destination; the shell scene holds no command route and never probes hardware (detection-vs-execution honesty is preserved).

## 11. Contract governance

- This document is amended only deliberately, in the same change as the
  behavior it describes; token renames update section 1 in the same
  change; status flips only with evidence.
- The dark token values are the identity root: any change to them is a
  deliberate identity decision recorded in [`changelog.md`](changelog.md),
  never a side effect.
- Superseded UI-contract text (Fyne era) lives in git history and in
  [`retired.md`](retired.md) — never duplicated here.

---

*Current work order: [`Dev-Notes.md`](Dev-Notes.md) (human-owned). Plan: [`ROADMAP.md`](ROADMAP.md).*
