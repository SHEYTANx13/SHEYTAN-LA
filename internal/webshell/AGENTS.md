# AGENTS.md — internal/webshell local rules (only deltas from the root file)

The ONE production UI surface: adaptive HTML/CSS/vanilla-JS web shell served same-origin through Wails v3. There is a build-time TypeScript layer (`src/`, strict tsc + pinned esbuild) whose compiled outputs are committed and digest-pinned — Node never runs at app runtime or in CI. Runtime assets stay vanilla ES modules; no framework, no external CDN.

- Assets are embedded: `//go:embed` must capture nested `assets/js/**` and `assets/css/**` additions; verify with the webshell package tests after adding files.
- Strict CSP: `script-src 'self'` — no inline scripts, no external CDNs, no `eval`. New JS must be an ES module under `assets/js/` with JSDoc `@typedef` types mirroring the Go DTOs it consumes.
- Large legacy assets (`assets/app.js`, `index.html`, `index.css`, `assetforge.js`) predate the module layout: put new UI code in `assets/js/**` / `assets/css/**` ES modules and split legacy files by responsibility when touching them (advisory — the mechanical line-count ratchet was removed; keep splits cohesive, never recreate monoliths).
- Streaming discipline: never break the triple-boundary flush, the coalescing latch or the monotonic generation guards in the stream plumbing.
- Security is Go-owned: the shell renders only what the Go runtime validates (SVG/JSON asset checks, token gating, loopback same-origin). Never add client-side trust decisions.
- Verify with: `go test ./internal/webshell/ ./internal/api/ -count=1` plus the headless suite (`go test -tags headless -count=1 ./internal/...`); live-browser checks belong to `chromedp`/`cmd/sheytan-smoke`, not to unit tests.
