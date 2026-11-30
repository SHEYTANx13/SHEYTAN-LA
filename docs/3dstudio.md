# 3D Studio

The 3D Studio is an optional, read-only visualization surface: a 3D map of the live system topology — host hardware, inference engine, Runtime Governor, session store and tool registry — rendered with Three.js inside the user’s default browser. It is reachable from the navigation rail (“3D Studio”) and can be disabled in Settings → General → “3D Studio” (the `studioEnabled` config field, `true` by default).

This document is the focused contract for the feature: what it is, what it can never do, its security boundary, its resource posture, and the exact asset-update procedure.

## Boundary and authority

- The studio is a **viewer**, not a second application. It exposes exactly one data endpoint (`/api/view` on its own loopback server) and **zero commands**. There is no write path, no tool execution, no approval flow and no configuration mutation anywhere in the viewer surface — not behind a flag, not behind a token: the endpoints do not exist.
- The one core authority (`internal/api`) owns the viewer lifecycle. The UI only calls `/api/studio/state`, `/api/studio/start` and `/api/studio/stop` through the same authenticated local IPC channel as every other feature. Server `Close()` stops the viewer — the loopback listener never outlives the core process.
- The topology DTO is assembled by `Server.StudioTopology` from the **same** read models the Runtime Governor surface serves (`sysinfo.ProbeFast`, the engine lifecycle owner’s `Metrics`, the governor’s `State`, the session store, the tool registry snapshot). The adapter never starts or probes an engine, never invents a value, and preserves the product’s detection-vs-execution honesty (GPU/NPU nodes are labeled detection evidence).

## Platform shape (current)

The Studio has TWO destinations since the run-46342626805 UI update:

1. **In-shell (primary)** — the Studio workspace in the adaptive web shell renders the topology directly: `GET /api/studio/topology` serves the same validated, read-only DTO on the shell's own origin (GET-only, no-store, bounded, `Topology.Validate()` fail-closed), and the shell's TypeScript stage (`internal/webshell/src/studio.ts` → `/js/studio.js`) draws it through the ONE vendored Three.js runtime with a STRICT WebGL2 probe and a complete textual equivalent. No second window and no loopback token dance on the primary path — the shell's existing same-origin boundary guards it, and the scene holds zero command routes.
2. **Standalone browser viewer (secondary, unchanged contract)** — "Start browser viewer" still serves the loopback ephemeral-port viewer with the per-launch fragment token for the documented standalone use case. Nothing starts until it is asked for and nothing polls while stopped.

The earlier "the window deliberately does not embed a web runtime" rationale is retired: the adaptive web shell is now the primary desktop host (Wails v3), so the primary destination no longer requires the user's browser. The standalone viewer keeps its original security boundary exactly as documented below.

## Security boundary

- **Bind**: `127.0.0.1:0` only — loopback, ephemeral port. No configuration surface can move the bind to an external interface.
- **Token**: every viewer start generates a 256-bit crypto-random token. The launch URL carries it in the URL **fragment** (`#t=…`), which browsers never send to servers — so the token cannot land in server logs. The core’s state endpoint and logs never contain it. `GET /api/view` requires `Authorization: Bearer <token>`; wrong or missing tokens get a typed 401.
- **Static assets carry no secrets** and are served without the token; they contain no user data and no product telemetry.
- **CSP** on every response:
  ```
  default-src 'none'; script-src 'self'; style-src 'self';
  connect-src 'self'; img-src 'self' data:; font-src 'self';
  base-uri 'none'; form-action 'none'; frame-ancestors 'none'
  ```
  The page cannot contact any other origin, cannot be framed, and cannot inline remote content. Plus `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`, `Cache-Control: no-store` on data.
- **No injection surface**: the page builds all DOM text via `textContent` (never `innerHTML`), so the topology DTO cannot inject markup even in principle. The viewer code is plain ES modules — no eval, no remote imports (the CSP would block them regardless).
- **Allow-listed assets only**: unknown paths 404; there is no directory listing and no filesystem join (traversal probes are covered by tests).
- **Read-only methods**: non-GET requests to viewer routes get 405.

## Resource posture

- **Offline**: Three.js r187 (0.187.0, MIT) is vendored under `internal/studio/assets/` and embedded into the binary with `go:embed`. No CDN, no network fetch, no Node at runtime. The only network traffic the viewer can generate is `fetch('/api/view')` to its own origin (CSP-enforced).
- **Render-on-demand**: no continuous animation loop. A frame is drawn on load, on camera interaction, on resize and on explicit refresh; the loop pauses entirely while the tab is hidden (`visibilitychange`). Renderer pixel ratio is capped at 2 and the renderer is created with `powerPreference: 'low-power'`.
- **Honest degradation**: without WebGL the page says so (typed reason) and the textual topology equivalent remains fully usable — the 3D view is never faked.
- **Dispose**: geometries, materials and the renderer are disposed on reload and on page unload.

## Asset update procedure (reproducible)

1. Pick the target release from https://github.com/mrdoob/three.js/tags (the current pin is **0.187.0** — see `ThreeJSVersion` in `internal/studio/doc.go`).
2. Download from that exact tag (npm mirror of the release): `build/three.core.js`, `build/three.module.js`, `examples/jsm/controls/OrbitControls.js`, and the package `LICENSE`.
3. Replace the three files under `internal/studio/assets/`; refresh the verbatim MIT notice in `ThreeJSMITNotice` (`internal/studio/license.go`) from the package `LICENSE` of that tag; bump `ThreeJSVersion` in `internal/studio/doc.go`.
4. Re-run the gates: `go test ./internal/studio/ ./internal/api/ ./internal/webshell/`. The viewer tests assert the embedded assets are present and served, and the security contract holds for the new files; the shell contract suite additionally pins the in-shell stage's import of the same vendor.

## Verification status (honest)

- **PASS** locally: studio package tests (security, lifecycle, schema), API contract tests (state/start/stop/disabled/topology DTO), UI view tests (enabled / disabled / core-error), full `go build ./...`, headless + full test sweeps, race gate on the touched packages.
- **PASS** locally (Linux, Xvfb): the real binary boots with the 8-entry navigation, the viewer starts/stops through the API contract, and the page serves with its security headers (curl-level checks in tests).
- **NOT RUN**: rendering the actual WebGL scene on physical desktop hardware (Windows and Linux with real GPUs) — the hosted CI runners provide no GPU/browser pair for this. The Go-side contract (assets, token, CSP, DTO, lifecycle) is fully tested; the pixel-level WebGL output is not claimed as verified.
- **NOT RUN**: Windows-hosted verification of the feature (the release pipeline must prove it after the operator push).
