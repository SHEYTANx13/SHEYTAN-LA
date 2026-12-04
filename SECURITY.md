# Security Policy

SHEYTAN-LA is a local-first desktop AI engineering laboratory. Inference, tool execution, memory, and knowledge remain on the user's machine. This policy defines how to report vulnerabilities and the product's security posture.

## Reporting a Vulnerability

**Do not open a public issue for security reports.**

Use the repository's private security channel:

- [Report a vulnerability](https://github.com/SHEYTANx13/SHEYTAN-LA/security/advisories/new)

Include:
- Clear reproduction steps
- Affected version (or commit)
- Any runtime evidence (Advanced diagnostics export, engine stderr tail, logs)

You will receive an acknowledgment. Fixes ship through the normal release process. Credit is given unless you prefer otherwise.

## Security Posture

SHEYTAN-LA runs entirely on the user's machine. The managed data root lives under the application folder. The following principles govern the threat model and what constitutes a reportable defect:

### Local Attack Surface

**Production desktop shell (Wails v3 host).** The desktop application's primary shell is the adaptive web shell (`internal/webshell`) running inside the Wails v3 desktop host through the typed web workspace runtime (`internal/webworkspace`). The shell and the core's HTTP API share ONE loopback origin through the served asset+API handler (`transport=same-origin-http`); no second IPC layer, no extra port, and no desktop-side network listener exists for the shell. Any weakening of that boundary (a new listener, a cross-origin exemption, a second shell host) is a security defect.

**WebView workspace policy.** The workspace runtime enforces an explicit origin allow-list: navigation targets outside the application origin are REFUSED inside the workspace, and external links are handed to the system browser instead. The served shell carries a strict same-origin content security policy (`default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'`), so the web shell loads only bundled assets and talks only to its own origin. The web layer is NOT a security boundary: authorization for every capability lives in the Go core, and a compromised web view can only ask the core through the same authenticated surfaces a local process could.

**Per-user local IPC (`internal/localipc`).** The auxiliary local IPC channel — used by command-line and headless clients, and still owned by the desktop bootstrap — is a named pipe restricted by a current-user DACL with a post-connect SID check on Windows, or a 0700-directory Unix domain socket with SO_PEERCRED uid verification on Linux/macOS, plus an authenticated, versioned handshake. Any weakening of that channel (TCP fallback, DACL/peer-credential changes, key or protocol bypass) is a security defect.

**Browser/headless serving.** The browser and headless serving modes bind the HTTP and WebSocket API to `127.0.0.1` only. They are not internet-facing services. Reports about the local API are still valid, but the threat model is another local process or a malicious page that can reach the port. Outbound requests made on behalf of web content (research fetches, asset generation) reject loopback/private-network targets unless an explicit policy covers them, so a web surface cannot be turned into a request relay into localhost services.

**Runtime verification honesty.** Engine package IDENTITY (SHA-256 against the recorded release identity) is verified for every staged package. RUNTIME verification — the engine actually starting and loading a model — happens when a model is selected and the engine boots; a package installed while NO model is selected (the startup maintenance window) is committed on package integrity alone, and the first model load owns the runtime verification. Security claims must keep that distinction; reporting a package-level check as a completed runtime verification is a defect.

### Agent-Executed Commands
The agent can run shell, file, browser, git, and network operations on the user's behalf under a sandbox policy that fails closed (resource-governed; network disabled by default in the Lab). You remain solely responsible for what you allow the agent to do. A sandbox escape, path traversal, or command-injection defect in our tool implementations is a security bug we want reported immediately.

### No Secrets in Logs
The log catcher must never record model file contents, credentials, tokens, headers, or secrets. The configuration GET surface redacts the remote API key. Any regression is treated as a security defect.

### Update Integrity
Engine packages are downloaded over HTTPS from the official `ggml-org/llama.cpp` releases, resolved to the EXACT platform/backend asset, hash-verified against the recorded identity (SHA-256 manifest), staged transactionally, and committed through the engine-owned lifecycle (stop → swap → restart → health → commit | rollback) when a model is selected and the engine can actually start. A package installed while no model is selected is committed on identity verification alone; the first model load owns the runtime verification (see Runtime verification honesty above). A failed verification or a failed runtime boot rolls the previous package back byte-for-byte. Any weakening of that chain is a security defect.

### Downloads
Engine and model downloads go through the managed downloader with size caps and integrity checks. Unbounded or unverified download paths are defects.

## Scope

**In scope**
- Any component classified in `LICENSE.md` (both the proprietary product and the Apache-2.0-designated components)
- The build and release pipeline
- The behavior of the managed llama.cpp subprocess lifecycle as orchestrated by this product
- The local IPC channel (Unix domain socket / named pipe with peer-credential or SID checks)

**Out of scope**
- Vulnerabilities in third-party runtimes themselves (llama.cpp, the Go toolchain, the Wails v3 host runtime, WebView2/WebKit runtimes, Three.js, system libraries). Report those upstream; we track and pick up their fixes.

## Supported Versions

Only the latest released version on the `main` branch receives security updates. Older releases are not supported.

---

SHEYTAN™ is a trademark of Parsaetak. © 2024–2026 Parsaetak. All rights reserved.
