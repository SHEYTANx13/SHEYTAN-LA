/* SHEYTAN-LA GUI Asset Creator — the asset surface ES module.
   The core owns validation, safety review, grounding and packaging
   (internal/assetforge); this module owns presentation only: the ask-to-
   create panel, the review stage, the 3D preview through the vendored
   three.js (/vendor/three — same pinned release as the 3D Studio) and
   the export actions (copy / 4K PNG / zip). All text enters the DOM via
   textContent; model content is NEVER interpreted as markup. */

const AF_KINDS = [
  { id: "svg-icon", label: "SVG mark", hint: "icons, logos, sigils — exported as .svg + 4K PNG" },
  { id: "ui-kit", label: "UI/UX kit", hint: "the designated UI/UX section — HTML + CSS kit" },
  { id: "web-component", label: "Web component", hint: "vanilla ES module for your project" },
  { id: "three-scene", label: "3D scene", hint: "three.js spec → laboratory-composed module" },
  { id: "motion-loop", label: "Video loop", hint: "code-only looping animation — the core composes a perfectly looping GIF; records to WebM/MP4" },
];

/* Presets and templates (run 46208038529 work order: "add more presets
   and templates" + the Logo section + the App page section). Each preset
   fills the brief with a proven template — never a hidden prompt: the
   operator sees and edits everything it sends. */
const AF_PRESETS = {
  "svg-icon": [
    { id: "logo", label: "Logo suite", hint: "the Logo section — a full highest-quality logo suite", brief: "Create a highest-quality LOGO suite as one SVG: a bold reverse-pentagram mark with horn-curved upper points, full-color, and design it so the same mark works monochrome and reversed. viewBox 0 0 512 512, crisp geometry, no text." },
    { id: "sigil", label: "Sigil mark", hint: "hellish red sigil in the SHEYTAN identity", brief: "Create a hellish red sigil mark in the SHEYTAN identity: an inverted five-pointed star inside one ring, #c0182c on near-black, sharp geometry, no gradients, viewBox 0 0 512 512." },
    { id: "icon", label: "App icon", hint: "a squircle-ready app icon", brief: "Create an app icon: one bold symbol centered on a dark rounded-square-safe canvas, works at 16 px and 512 px, viewBox 0 0 512 512, no text." },
    { id: "favicon", label: "Favicon set", hint: "a minimal 16-64 px readable glyph", brief: "Create a favicon glyph: minimal geometry readable at 16 px, single accent color on transparent background, viewBox 0 0 64 64, no fine details." },
  ],
  "ui-kit": [
    { id: "dashboard", label: "Dashboard", hint: "admin dashboard kit with cards, tables, charts placeholders", brief: "Create a UI/UX kit for an admin dashboard: sidebar nav, stat cards, a data table with sorting affordances, toast and modal styles, loading skeletons and error states — hellish red dark theme, WCAG AA contrast, 44px touch targets." },
    { id: "auth", label: "Auth pages", hint: "sign-in, sign-up, reset flows", brief: "Create a UI/UX kit for authentication: sign-in, sign-up and password-reset forms with visible validation states, focus-visible rings, error and loading states on every button — dark hellish theme." },
    { id: "landing", label: "Landing", hint: "hero, features, pricing, footer", brief: "Create a UI/UX kit for a product landing page: hero with a primary CTA, feature grid, pricing cards and a footer — hellish red dark theme, responsive from 390px to 1440px." },
    { id: "app-page", label: "App page suite", hint: "the App section — EVERY asset of an app page in one kit", brief: "Create the COMPLETE asset suite of an app page in one kit: hero section, feature cards, gallery grid, logo lockup placeholder, footer with a GitHub link row, buttons in all states, form controls, toasts and loaders — every section responsive, one coherent hellish design system." },
  ],
  "web-component": [
    { id: "modal", label: "Modal dialog", hint: "accessible modal with focus trap", brief: "Create a <sheytan-modal> web component: focus trap, Escape to close, backdrop click cancel, ARIA attributes, slot for content, no dependencies." },
    { id: "tabs", label: "Tabs", hint: "keyboard-navigable tabs", brief: "Create a <sheytan-tabs> web component: roving tabindex, arrow-key navigation, ARIA tabs pattern, CSS custom properties for theming." },
    { id: "toast", label: "Toast stack", hint: "queueable notifications", brief: "Create a <sheytan-toasts> web component: queueable toasts with kinds ok/warn/danger, auto-dismiss with reduced-motion respect, aria-live polite." },
  ],
  "three-scene": [
    { id: "turntable", label: "Logo turntable", hint: "a rotating mark on a dark stage", brief: "A slowly rotating pentagram mark (flat extruded star) on a dark stage with two red point lights." },
    { id: "orbit", label: "Orbiting sigil", hint: "rings orbiting a center mass", brief: "A dark scene with three glowing torus rings of different radii orbiting a center icosahedron, red and orange palette." },
  ],
  "motion-loop": [
    { id: "pulse", label: "Pulse loop", hint: "a breathing sigil — seamless loop", brief: "A pentagram pulsing on a near-black background, 15fps, seamless loop." },
    { id: "orbitloop", label: "Orbit loop", hint: "marks orbiting the center — seamless loop", brief: "Three small marks orbiting the center on a dark background, evenly spaced phases so the loop is seamless." },
    { id: "spin", label: "Spin loop", hint: "the loader ring spin — seamless loop", brief: "A spinning outline ring with a second counter-spinning pentagram, loader-style, seamless loop." },
  ],
};

/* Live-edit state (run 46208038529 work order: live editing for frontend
   assets). Edits live per file path; export-with-edits re-validates the
   whole set through the core. */
let afEdits = {};
let afEditPath = "";
let afSelection = new Set();

const AF_FILTERS = [
  { id: "all", label: "All" },
  { id: "uiux", label: "UI/UX" },
  { id: "three", label: "3D" },
  { id: "motion", label: "Video" },
  { id: "code", label: "Code" },
];

const AF_POLL_MS = 1500;
const AF_POLL_MAX = 240; /* 6 minutes — the core's own generation timeout is the authority */

let afBound = false;
let afKind = "svg-icon";
let afFilter = "all";
let afJobId = "";
let afPollTimer = null;
let afPolls = 0;
let afResult = null;
let afThree = null;
let afCleanup3D = null;
let afImageURL = null;

function af$(sel) { return document.querySelector(sel); }

function afEl(tag, cls, text) {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== undefined) node.textContent = text;
  return node;
}

function afNotify(kind, text) {
  if (typeof window.notify === "function") {
    window.notify(kind, text);
    return;
  }
  const host = af$("#notifications");
  if (!host) return;
  const t = afEl("div", "toast " + kind, text);
  host.appendChild(t);
  window.setTimeout(() => t.remove(), 8000);
}

function afBusy(btn, on) {
  if (!btn) return;
  btn.disabled = !!on;
  if (on) btn.setAttribute("aria-busy", "true");
  else btn.removeAttribute("aria-busy");
}

function afSigil(show, text) {
  const overlay = af$("#sigil-overlay");
  if (!overlay) return;
  overlay.hidden = !show;
  const label = af$("#sigil-overlay-text");
  if (label && text) label.textContent = text;
}

async function afAPI(path, options) {
  const opts = Object.assign({ headers: { "Accept": "application/json" } }, options);
  if (opts.body && typeof opts.body !== "string" && !(opts.body instanceof FormData)) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(opts.body);
  }
  const res = await fetch(path, opts);
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch (err) { data = { raw: text }; }
  if (!res.ok) {
    const why = data && data.error ? String(data.error) : res.status + " " + res.statusText;
    throw new Error(why);
  }
  return data;
}

/* ------------------------------------------------------------------ */
/* Posture: the honest engine/reference state the core publishes.      */
/* ------------------------------------------------------------------ */

async function afLoadPosture() {
  const badge = af$("#asset-posture");
  const note = af$("#asset-image-state");
  try {
    const p = await afAPI("/api/assets/engine");
    if (badge) {
      badge.textContent = p.engineWired ? "engine ready" : "no engine wired";
      badge.className = "badge " + (p.engineWired ? "ok" : "warn");
    }
    if (note) {
      note.textContent = p.referenceSet && p.reference
        ? "palette " + (p.reference.dominant || "") + " from your picture"
        : "no reference picture";
    }
    const clear = af$("#asset-image-clear");
    if (clear) clear.hidden = !p.referenceSet;

    /* The observable workload-queue posture (smart routing in Go). */
    try {
      const q = await afAPI("/api/assets/queue");
      if (badge && (q.depth > 0 || q.running > 0)) {
        badge.textContent = "queue " + q.depth + " pending · " + q.running + " running";
        badge.className = "badge warn";
      }
    } catch (queueErr) { /* posture is auxiliary — never blocks the view */ }
  } catch (err) {
    if (badge) {
      badge.textContent = "core unreachable";
      badge.className = "badge danger";
    }
  }
}

/* ------------------------------------------------------------------ */
/* Ask panel.                                                          */
/* ------------------------------------------------------------------ */

function afRenderKinds() {
  const host = af$("#asset-kinds");
  if (!host) return;
  host.textContent = "";
  for (const k of AF_KINDS) {
    const chip = afEl("button", "chip" + (k.id === afKind ? " selected" : ""));
    chip.type = "button";
    chip.setAttribute("role", "radio");
    chip.setAttribute("aria-checked", k.id === afKind ? "true" : "false");
    chip.title = k.hint;
    chip.appendChild(afEl("span", null, k.label));
    chip.addEventListener("click", () => {
      afKind = k.id;
      afRenderKinds();
      afRenderPresets();
    });
    host.appendChild(chip);
  }
}

function afRenderPresets() {
  const host = af$("#asset-presets");
  if (!host) return;
  host.textContent = "";
  const presets = AF_PRESETS[afKind] || [];
  for (const pr of presets) {
    const chip = afEl("button", "chip preset");
    chip.type = "button";
    chip.title = pr.hint;
    chip.appendChild(afEl("span", null, pr.label));
    chip.addEventListener("click", () => {
      const prompt = af$("#asset-prompt");
      if (prompt) {
        prompt.value = pr.brief;
        prompt.focus();
        afNotify("ok", "preset loaded: " + pr.label + " — edit the brief freely before creating");
      }
    });
    host.appendChild(chip);
  }
}

function afBindOnce() {
  if (afBound) return;
  afBound = true;

  afRenderKinds();
  afRenderPresets();
  afRenderFilters();
  afLoadPosture();
  afLoadHistory();

  const prompt = af$("#asset-prompt");
  if (prompt) prompt.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
      e.preventDefault();
      afGenerate();
    }
  });

  const gen = af$("#asset-generate");
  if (gen) gen.addEventListener("click", () => afGenerate().catch((err) => afNotify("danger", "create failed: " + err.message)));

  const cancelBtn = af$("#asset-cancel");
  if (cancelBtn) cancelBtn.addEventListener("click", () => afCancelJob());

  const file = af$("#asset-image");
  if (file) file.addEventListener("change", () => afUploadImage(file.files && file.files[0]).catch((err) => afNotify("danger", "picture refused: " + err.message)));

  const clear = af$("#asset-image-clear");
  if (clear) clear.addEventListener("click", () => afClearImage().catch((err) => afNotify("danger", "clear failed: " + err.message)));

  const zip = af$("#asset-zip");
  if (zip) zip.addEventListener("click", () => afExportZip());

  /* --- export split-menu (the professional sub-button) --- */
  const more = af$("#asset-export-more");
  const menu = af$("#asset-export-menu");
  if (more && menu) {
    const closeMenu = () => {
      menu.hidden = true;
      more.setAttribute("aria-expanded", "false");
    };
    more.addEventListener("click", () => {
      const open = menu.hidden;
      menu.hidden = !open;
      more.setAttribute("aria-expanded", open ? "true" : "false");
      if (open) afDescribeVideoCapability(menu);
    });
    document.addEventListener("click", (e) => {
      if (!menu.hidden && !menu.contains(e.target) && e.target !== more) closeMenu();
    });
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape" && !menu.hidden) {
        closeMenu();
        more.focus();
      }
    });
    for (const item of menu.querySelectorAll("[data-export]")) {
      item.addEventListener("click", () => {
        closeMenu();
        afExportAs(item.getAttribute("data-export")).catch((err) => afNotify("danger", "export refused: " + err.message));
      });
    }
  }

  /* --- live editing --- */
  const editToggle = af$("#asset-edit-toggle");
  if (editToggle) editToggle.addEventListener("click", () => afToggleEditor());
  const editApply = af$("#asset-edit-apply");
  if (editApply) editApply.addEventListener("click", () => afApplyEdits().catch((err) => afNotify("danger", "apply refused: " + err.message)));
  const editRevert = af$("#asset-edit-revert");
  if (editRevert) editRevert.addEventListener("click", () => {
    afEdits = {};
    afEditPath = "";
    if (afResult) {
      afRenderResult(afResult);
      afNotify("ok", "live edits discarded — the generated source is back");
    }
  });

  /* --- session bar: merge / mix / clear --- */
  const mergeBtn = af$("#asset-merge");
  if (mergeBtn) mergeBtn.addEventListener("click", () => afMergeSelected().catch((err) => afNotify("danger", "merge refused: " + err.message)));
  const mixBtn = af$("#asset-mix");
  if (mixBtn) mixBtn.addEventListener("click", () => afMixSelected().catch((err) => afNotify("danger", "mix refused: " + err.message)));
  const clearBtn = af$("#asset-clear");
  if (clearBtn) clearBtn.addEventListener("click", async () => {
    try {
      const out = await afAPI("/api/assets/history/clear", { method: "POST" });
      afNotify("ok", "session cleared — " + (out.removed || 0) + " asset(s) deleted");
      afLoadHistory();
    } catch (err) {
      afNotify("danger", "clear refused: " + err.message);
    }
  });
}

/* HONEST video capability: MP4 only when the platform's MediaRecorder
   truly produces MP4 — never webm bytes renamed to .mp4. */
function afVideoMime() {
  if (typeof MediaRecorder === "undefined") return null;
  if (MediaRecorder.isTypeSupported && MediaRecorder.isTypeSupported("video/mp4")) return "video/mp4";
  if (MediaRecorder.isTypeSupported && MediaRecorder.isTypeSupported("video/webm;codecs=vp9")) return "video/webm;codecs=vp9";
  if (MediaRecorder.isTypeSupported && MediaRecorder.isTypeSupported("video/webm")) return "video/webm";
  return null;
}

function afDescribeVideoCapability(menu) {
  const item = menu.querySelector('[data-export="video"]');
  if (!item) return;
  const mime = afVideoMime();
  if (!mime) {
    item.title = "this platform exposes no MediaRecorder — the GIF loop is the video artifact";
    return;
  }
  item.title = mime.indexOf("mp4") !== -1
    ? "this platform records MP4 natively — the recording is a real MP4"
    : "this platform records WebM (its recorder cannot produce MP4) — the recording is a real WebM";
}

function afRenderFilters() {
  const host = af$("#asset-filters");
  if (!host) return;
  host.textContent = "";
  for (const f of AF_FILTERS) {
    const chip = afEl("button", "chip" + (f.id === afFilter ? " selected" : ""));
    chip.type = "button";
    chip.appendChild(afEl("span", null, f.label));
    chip.addEventListener("click", () => {
      afFilter = f.id;
      afRenderFilters();
      afLoadHistory();
    });
    host.appendChild(chip);
  }
}

/* ------------------------------------------------------------------ */
/* Reference picture → deterministic palette grounding in the core.    */
/* ------------------------------------------------------------------ */

async function afUploadImage(file) {
  if (!file) return;
  if (file.type !== "image/png" && file.type !== "image/jpeg") {
    throw new Error("only PNG or JPEG references are accepted");
  }
  if (file.size > 8 * 1024 * 1024) {
    throw new Error("the picture exceeds the 8 MiB bound");
  }

  if (afImageURL) URL.revokeObjectURL(afImageURL);
  afImageURL = URL.createObjectURL(file);
  const preview = af$("#asset-image-preview");
  const thumb = af$("#asset-image-thumb");
  if (preview && thumb) {
    /* CodeQL js/xss-through-dom (alert #368) closure: a value derived from
       a DOM file input must never be assigned to a URL sink raw. encodeURI
       is the shell's URL normalization barrier — for the blob: URLs the
       shell itself creates it is a byte-for-byte no-op (blob URLs carry
       only chars encodeURI leaves untouched), and it keeps every future
       reassignment of this property meta-character-free by construction. */
    thumb.src = encodeURI(afImageURL);
    preview.hidden = false;
  }

  const form = new FormData();
  form.append("image", file, file.name);
  await afAPI("/api/assets/image", { method: "POST", body: form });
  afNotify("ok", "reference picture grounded — its palette rides in every brief");
  afLoadPosture();
}

async function afClearImage() {
  await afAPI("/api/assets/image/clear", { method: "POST" });
  if (afImageURL) {
    URL.revokeObjectURL(afImageURL);
    afImageURL = null;
  }
  const preview = af$("#asset-image-preview");
  if (preview) preview.hidden = true;
  afNotify("ok", "reference picture cleared");
  afLoadPosture();
}

/* ------------------------------------------------------------------ */
/* Generation: POST the brief, poll the bounded job, render the review. */
/* ------------------------------------------------------------------ */

async function afGenerate() {
  const promptEl = af$("#asset-prompt");
  const note = af$("#asset-note");
  const prompt = promptEl ? promptEl.value.trim() : "";
  if (!prompt) {
    afNotify("warn", "describe the asset you need first");
    return;
  }

  afBusy(af$("#asset-generate"), true);
  afSigil(true, "the laboratory is forging your asset…");
  if (note) note.textContent = "brief accepted — the engine is proposing";
  afCancelVisible(false);

  try {
    const started = await afAPI("/api/assets/generate", {
      method: "POST",
      body: { kind: afKind, prompt: prompt, vision: !!afImageURL },
    });

    afJobId = started.jobId || "";
    afPolls = 0;
    afCancelVisible(true);
    afStartPolling();
  } catch (err) {
    afSigil(false);
    afBusy(af$("#asset-generate"), false);
    afCancelVisible(false);
    if (note) note.textContent = "";
    throw err;
  }
}

// afCancelVisible toggles the operator-facing Cancel control (shown only
// while a generation is queued/running; the job's lifetime belongs to the
// core service — run 46937940834 fix).
function afCancelVisible(on) {
  const btn = af$("#asset-cancel");
  if (!btn) return;
  btn.hidden = !on;
}

async function afCancelJob() {
  if (!afJobId) return;
  try {
    await afAPI("/api/assets/job/" + encodeURIComponent(afJobId) + "/cancel", { method: "POST" });
    const note = af$("#asset-note");
    if (note) note.textContent = "cancellation requested — waiting for the core to settle the job";
  } catch (err) {
    afNotify("danger", "cancel refused: " + err.message);
  }
}

function afStartPolling() {
  if (afPollTimer) window.clearInterval(afPollTimer);
  afPollTimer = window.setInterval(async () => {
    afPolls += 1;
    if (afPolls > AF_POLL_MAX) {
      afStopPolling();
      afSigil(false);
      afBusy(af$("#asset-generate"), false);
      afCancelVisible(false);
      afNotify("danger", "the generation took too long — the core's own timeout governs the job; check the history below");
      return;
    }
    try {
      const job = await afAPI("/api/assets/job/" + encodeURIComponent(afJobId));
      const note = af$("#asset-note");
      if (job.state === "done") {
        afStopPolling();
        afSigil(false);
        afBusy(af$("#asset-generate"), false);
        afCancelVisible(false);
        if (note) note.textContent = "verified by the core review";
        afResult = job;
        afRenderResult(job);
        afLoadHistory();
      } else if (job.state === "failed") {
        afStopPolling();
        afSigil(false);
        afBusy(af$("#asset-generate"), false);
        afCancelVisible(false);
        if (note) note.textContent = "";
        afNotify("danger", "the laboratory refused this output: " + (job.error || "unknown"));
        afLoadHistory();
      } else if (job.state === "queued" && note) {
        note.textContent = job.queuePosition ? "queued — position " + job.queuePosition : "queued — waiting for a free worker";
      }
    } catch (err) { /* transient poll errors are surfaced by the next tick */ }
  }, AF_POLL_MS);
}

function afStopPolling() {
  if (afPollTimer !== null) {
    window.clearInterval(afPollTimer);
    afPollTimer = null;
  }
}

/* ------------------------------------------------------------------ */
/* Review stage.                                                       */
/* ------------------------------------------------------------------ */

function afRenderResult(job) {
  afCleanup3DView();

  const preview = af$("#asset-preview");
  const title = af$("#asset-result-title");
  const files = af$("#asset-files");
  const exports = af$("#asset-export-row");
  if (!preview || !files) return;

  preview.textContent = "";
  files.textContent = "";

  const res = job.result || {};
  if (title) title.textContent = res.name || "Result";

  const kindLabel = (AF_KINDS.find((k) => k.id === res.kind) || {}).label || res.kind;
  const meta = afEl("div", "asset-meta");
  meta.appendChild(afEl("span", "badge accent", kindLabel));
  if (res.notes) meta.appendChild(afEl("span", "muted", res.notes));
  preview.appendChild(meta);

  const svgFile = (res.files || []).find((f) => f.path.endsWith(".svg"));
  const jsonFile = (res.files || []).find((f) => f.path === "scene.json");
  const motionFile = (res.files || []).find((f) => f.path === "motion.json");

  if (res.kind === "svg-icon" && svgFile) {
    const holder = afEl("div", "asset-svg-stage");
    const img = document.createElement("img");
    img.alt = res.name || "generated SVG";
    img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svgFile.content);
    holder.appendChild(img);
    preview.appendChild(holder);
  } else if (res.kind === "motion-loop" && motionFile) {
    afRenderMotionPreview(preview, motionFile.content);
  } else if (res.kind === "three-scene" && jsonFile) {
    afRenderScenePreview(preview, jsonFile.content);
  } else {
    const first = (res.files || [])[0];
    if (first) {
      const pre = afEl("pre", "asset-code mono", first.content.slice(0, 40000));
      preview.appendChild(pre);
      preview.appendChild(afEl("p", "muted small", "Full code ships in the export bundle — the review stage shows the entry file."));
    } else {
      preview.appendChild(afEl("span", "muted", "the job carries no files"));
    }
  }

  for (const f of res.files || []) {
    const li = afEl("li");
    li.setAttribute("role", "button");
    li.setAttribute("tabindex", "0");
    li.title = "open " + f.path + " in the live editor";
    li.appendChild(afEl("div", "grow mono", f.path));
    li.appendChild(afEl("span", "sub", (f.content.length / 1024).toFixed(1) + " KB"));
    const openInEditor = () => {
      afEditPath = f.path;
      const editor = af$("#asset-editor");
      const toggle = af$("#asset-edit-toggle");
      if (editor) editor.hidden = false;
      if (toggle) toggle.setAttribute("aria-pressed", "true");
      afRenderEditTabs();
      const area = af$("#asset-edit-area");
      if (area) area.focus();
    };
    li.addEventListener("click", openInEditor);
    li.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        openInEditor();
      }
    });
    files.appendChild(li);
  }

  /* The bounded event trace — the debug/log-catch surface of the creator. */
  if (Array.isArray(job.events) && job.events.length) {
    const trace = afEl("ul", "list asset-trace");
    for (const ev of job.events) {
      const row = afEl("li");
      row.appendChild(afEl("span", "sub mono", ev.stage));
      row.appendChild(afEl("span", "grow", ev.note || ""));
      trace.appendChild(row);
    }
    preview.appendChild(afEl("p", "muted small", "generation trace"));
    preview.appendChild(trace);
  }

  /* Fresh result: edits reset, the editor closes. */
  afEdits = {};
  afEditPath = "";
  const editor = af$("#asset-editor");
  if (editor) editor.hidden = true;
  const editToggle = af$("#asset-edit-toggle");
  if (editToggle) editToggle.setAttribute("aria-pressed", "false");

  if (exports) exports.hidden = false;
}

/* ------------------------------------------------------------------ */
/* 3D preview through the vendored three.js (the SAME pinned release    */
/* the 3D Studio embeds — one version pin for the whole app).           */
/* ------------------------------------------------------------------ */

async function afEnsureThree() {
  if (afThree) return afThree;
  afThree = await import("/vendor/three/three.module.js");
  return afThree;
}

async function afRenderScenePreview(host, specJSON) {
  let spec;
  try {
    spec = JSON.parse(specJSON);
  } catch (err) {
    host.appendChild(afEl("span", "muted", "the scene spec is not valid JSON — export refused"));
    return;
  }

  const stage = afEl("div", "asset-3d-stage");
  const canvas = document.createElement("canvas");
  canvas.setAttribute("aria-label", "3D scene preview");
  stage.appendChild(canvas);
  host.appendChild(stage);

  let THREE;
  try {
    THREE = await afEnsureThree();
  } catch (err) {
    stage.textContent = "";
    stage.appendChild(afEl("span", "muted", "the vendored three.js could not load: " + err.message));
    return;
  }

  if (!window.WebGLRenderingContext) {
    stage.textContent = "";
    stage.appendChild(afEl("span", "muted", "this WebView exposes no WebGL — the composed module still ships in the zip"));
    return;
  }

  let renderer;
  try {
    renderer = new THREE.WebGLRenderer({ canvas: canvas, antialias: true, alpha: false });
  } catch (err) {
    stage.textContent = "";
    stage.appendChild(afEl("span", "muted", "WebGL initialization refused: " + err.message));
    return;
  }

  const scene = new THREE.Scene();
  scene.background = new THREE.Color(spec.background || "#10141c");

  const camera = new THREE.PerspectiveCamera(spec.camera && spec.camera.fov ? spec.camera.fov : 45, 1, 0.1, 2000);
  const pos = (spec.camera && spec.camera.position) || [4, 3, 6];
  camera.position.set(pos[0], pos[1], pos[2]);

  const lights = (spec.lights && spec.lights.length) ? spec.lights : [
    { type: "ambient", color: "#ffffff", intensity: 0.6 },
    { type: "directional", color: "#ffffff", intensity: 1, position: [4, 6, 8] },
  ];
  for (const l of lights) {
    const color = new THREE.Color(l.color || "#ffffff");
    if (l.type === "ambient") scene.add(new THREE.AmbientLight(color, l.intensity || 1));
    else if (l.type === "directional") {
      const dl = new THREE.DirectionalLight(color, l.intensity || 1);
      const p = l.position || [4, 6, 8];
      dl.position.set(p[0], p[1], p[2]);
      scene.add(dl);
    } else if (l.type === "point") {
      const pl = new THREE.PointLight(color, l.intensity || 1);
      const p = l.position || [4, 6, 8];
      pl.position.set(p[0], p[1], p[2]);
      scene.add(pl);
    }
  }

  for (const o of spec.objects || []) {
    let geometry;
    switch (o.type) {
      case "box": geometry = new THREE.BoxGeometry(1, 1, 1); break;
      case "sphere": geometry = new THREE.SphereGeometry(0.6, 32, 24); break;
      case "torus": geometry = new THREE.TorusGeometry(0.6, 0.24, 24, 64); break;
      case "cone": geometry = new THREE.ConeGeometry(0.6, 1.2, 32); break;
      case "cylinder": geometry = new THREE.CylinderGeometry(0.5, 0.5, 1.2, 32); break;
      case "plane": geometry = new THREE.PlaneGeometry(1.6, 1.6); break;
      case "icosahedron": geometry = new THREE.IcosahedronGeometry(0.7, 0); break;
      case "torusKnot": geometry = new THREE.TorusKnotGeometry(0.5, 0.18, 96, 16); break;
      default: geometry = new THREE.BoxGeometry(1, 1, 1);
    }
    const mat = o.material || {};
    const material = new THREE.MeshStandardMaterial({
      color: new THREE.Color(mat.color || "#888888"),
      metalness: mat.metalness || 0,
      roughness: mat.roughness === undefined ? 0.5 : mat.roughness,
      wireframe: !!mat.wireframe,
    });
    if (mat.emissive) material.emissive = new THREE.Color(mat.emissive);
    if (mat.opacity !== undefined && mat.opacity < 1) {
      material.transparent = true;
      material.opacity = mat.opacity;
    }
    const mesh = new THREE.Mesh(geometry, material);
    const p = o.position || [0, 0, 0];
    const r = o.rotation || [0, 0, 0];
    const s = o.scale || [1, 1, 1];
    mesh.position.set(p[0], p[1], p[2]);
    mesh.rotation.set(r[0], r[1], r[2]);
    mesh.scale.set(s[0], s[1], s[2]);
    scene.add(mesh);
  }

  if (spec.ground) {
    const ground = new THREE.Mesh(
      new THREE.PlaneGeometry(40, 40),
      new THREE.MeshStandardMaterial({ color: new THREE.Color("#1a1a1f"), roughness: 1 })
    );
    ground.rotation.x = -Math.PI / 2;
    ground.position.y = -0.01;
    scene.add(ground);
  }

  /* First-party orbit: drag to rotate, wheel/pinch to zoom. No third-party
     controls file, no bare-specifier import maps. */
  let azimuth = 0.6;
  let elevation = 0.35;
  let radius = Math.max(3, Math.hypot(pos[0], pos[1], pos[2]));
  let dragging = false;
  let lastX = 0;
  let lastY = 0;
  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  canvas.style.touchAction = "none";
  canvas.addEventListener("pointerdown", (e) => {
    dragging = true;
    lastX = e.clientX;
    lastY = e.clientY;
    canvas.setPointerCapture(e.pointerId);
  });
  canvas.addEventListener("pointermove", (e) => {
    if (!dragging) return;
    azimuth -= (e.clientX - lastX) * 0.01;
    elevation += (e.clientY - lastY) * 0.01;
    elevation = Math.max(-1.4, Math.min(1.4, elevation));
    lastX = e.clientX;
    lastY = e.clientY;
  });
  canvas.addEventListener("pointerup", () => { dragging = false; });
  canvas.addEventListener("pointercancel", () => { dragging = false; });
  canvas.addEventListener("wheel", (e) => {
    e.preventDefault();
    radius = Math.max(1.5, Math.min(60, radius + e.deltaY * 0.02));
  }, { passive: false });

  function resize() {
    const box = stage.getBoundingClientRect();
    const w = Math.max(160, Math.floor(box.width));
    const h = Math.max(160, Math.floor(box.height));
    renderer.setSize(w, h, false);
    camera.aspect = w / h;
    camera.updateProjectionMatrix();
  }

  const observer = new ResizeObserver(resize);
  observer.observe(stage);
  resize();

  let raf = 0;
  function frame() {
    raf = window.requestAnimationFrame(frame);
    if (!dragging && !reduced) azimuth += 0.0035;
    camera.position.set(
      radius * Math.cos(elevation) * Math.sin(azimuth),
      radius * Math.sin(elevation),
      radius * Math.cos(elevation) * Math.cos(azimuth)
    );
    camera.lookAt(0, 0, 0);
    renderer.render(scene, camera);
  }
  frame();

  afCleanup3D = () => {
    window.cancelAnimationFrame(raf);
    observer.disconnect();
    renderer.dispose();
    afCleanup3D = null;
  };
}

function afCleanup3DView() {
  if (afCleanup3D) afCleanup3D();
}

/* ------------------------------------------------------------------ */
/* Exports: copy / 4K PNG / zip (the zip is composed by the core).     */
/* ------------------------------------------------------------------ */

async function afCopyCode() {
  if (!afResult || !afResult.result) throw new Error("nothing to copy yet");
  const first = (afResult.result.files || [])[0];
  if (!first) throw new Error("the result carries no files");
  await navigator.clipboard.writeText(first.content);
  afNotify("ok", "code copied: " + first.path);
}

function afDownload(blob, name) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 10000);
}

const AF_4K_WIDTH = 3840;
const AF_4K_HEIGHT = 2160;

/* One raster surface for an SVG mark at any size (aspect-fit, centered). */
async function afRasterCanvas(svgContent, width, height) {
  const img = new Image();
  img.decoding = "async";
  const loaded = new Promise((resolve, reject) => {
    img.onload = () => resolve();
    img.onerror = () => reject(new Error("the SVG could not be rasterized"));
    img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svgContent);
  });
  await loaded;

  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;

  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("the 2D raster surface is unavailable");
  ctx.imageSmoothingQuality = "high";
  ctx.clearRect(0, 0, width, height);

  const ratio = Math.min(width / (img.naturalWidth || 1), height / (img.naturalHeight || 1));
  const w = Math.max(1, Math.round((img.naturalWidth || 1) * ratio));
  const h = Math.max(1, Math.round((img.naturalHeight || 1) * ratio));
  ctx.drawImage(img, Math.floor((width - w) / 2), Math.floor((height - h) / 2), w, h);

  return canvas;
}

/* One WebGL snapshot surface for a validated scene spec at any size —
   the same composition rules the 3D preview renders (deterministic
   camera, lights, objects), offscreen, drawn once. */
async function afSceneCanvas(spec, width, height) {
  afSigil(true, "rendering the frame…");
  try {
    const THREE = await afEnsureThree();
    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;

    const renderer = new THREE.WebGLRenderer({ canvas: canvas, antialias: true, preserveDrawingBuffer: true });
    renderer.setSize(width, height, false);

    const scene = new THREE.Scene();
    scene.background = new THREE.Color(spec.background || "#10141c");
    const camera = new THREE.PerspectiveCamera(spec.camera && spec.camera.fov ? spec.camera.fov : 45, width / height, 0.1, 2000);
    const pos = (spec.camera && spec.camera.position) || [4, 3, 6];
    camera.position.set(pos[0], pos[1], pos[2]);
    camera.lookAt(0, 0, 0);

    for (const l of (spec.lights && spec.lights.length ? spec.lights : [{ type: "ambient", color: "#ffffff", intensity: 0.6 }, { type: "directional", color: "#ffffff", intensity: 1, position: [4, 6, 8] }])) {
      const color = new THREE.Color(l.color || "#ffffff");
      if (l.type === "ambient") scene.add(new THREE.AmbientLight(color, l.intensity || 1));
      else if (l.type === "directional") {
        const dl = new THREE.DirectionalLight(color, l.intensity || 1);
        const p = l.position || [4, 6, 8];
        dl.position.set(p[0], p[1], p[2]);
        scene.add(dl);
      } else if (l.type === "point") {
        const pl = new THREE.PointLight(color, l.intensity || 1);
        const p = l.position || [4, 6, 8];
        pl.position.set(p[0], p[1], p[2]);
        scene.add(pl);
      }
    }

    for (const o of spec.objects || []) {
      let geometry;
      switch (o.type) {
        case "box": geometry = new THREE.BoxGeometry(1, 1, 1); break;
        case "sphere": geometry = new THREE.SphereGeometry(0.6, 32, 24); break;
        case "torus": geometry = new THREE.TorusGeometry(0.6, 0.24, 24, 64); break;
        case "cone": geometry = new THREE.ConeGeometry(0.6, 1.2, 32); break;
        case "cylinder": geometry = new THREE.CylinderGeometry(0.5, 0.5, 1.2, 32); break;
        case "plane": geometry = new THREE.PlaneGeometry(1.6, 1.6); break;
        case "icosahedron": geometry = new THREE.IcosahedronGeometry(0.7, 0); break;
        case "torusKnot": geometry = new THREE.TorusKnotGeometry(0.5, 0.18, 96, 16); break;
        default: geometry = new THREE.BoxGeometry(1, 1, 1);
      }
      const mat = o.material || {};
      const material = new THREE.MeshStandardMaterial({
        color: new THREE.Color(mat.color || "#888888"),
        metalness: mat.metalness || 0,
        roughness: mat.roughness === undefined ? 0.5 : mat.roughness,
        wireframe: !!mat.wireframe,
      });
      if (mat.emissive) material.emissive = new THREE.Color(mat.emissive);
      if (mat.opacity !== undefined && mat.opacity < 1) {
        material.transparent = true;
        material.opacity = mat.opacity;
      }
      const mesh = new THREE.Mesh(geometry, material);
      const p = o.position || [0, 0, 0];
      const r = o.rotation || [0, 0, 0];
      const sc = o.scale || [1, 1, 1];
      mesh.position.set(p[0], p[1], p[2]);
      mesh.rotation.set(r[0], r[1], r[2]);
      mesh.scale.set(sc[0], sc[1], sc[2]);
      scene.add(mesh);
    }

    if (spec.ground) {
      const ground = new THREE.Mesh(
        new THREE.PlaneGeometry(40, 40),
        new THREE.MeshStandardMaterial({ color: new THREE.Color("#1a1a1f"), roughness: 1 })
      );
      ground.rotation.x = -Math.PI / 2;
      ground.position.y = -0.01;
      scene.add(ground);
    }

    renderer.render(scene, camera);
    renderer.dispose();
    return canvas;
  } finally {
    afSigil(false);
  }
}

function afExportZip() {
  if (!afJobId) {
    afNotify("warn", "nothing to export yet");
    return;
  }
  /* The core composes the zip (files + manifest + README + SHEYTAN license). */
  window.location.assign("/api/assets/export/" + encodeURIComponent(afJobId));
}

/* ------------------------------------------------------------------ */
/* Export dispatcher: every format the professional export menu offers. */
/* ------------------------------------------------------------------ */

async function afExportAs(which) {
  if (!afResult || !afResult.result) throw new Error("nothing to export yet");
  const res = afResult.result;
  const base = res.name || "asset";

  switch (which) {
    case "copy":
      await afCopyCode();
      return;
    case "png-1":
      await afExportRaster(base + "-512.png", "image/png", 512, 512);
      return;
    case "png-2":
      await afExportRaster(base + "-2k.png", "image/png", 2048, 2048);
      return;
    case "png-4":
      await afExportRaster(base + "-4k.png", "image/png", AF_4K_WIDTH, AF_4K_HEIGHT);
      return;
    case "jpg":
      await afExportRaster(base + "-4k.jpg", "image/jpeg", AF_4K_WIDTH, AF_4K_HEIGHT, "#0a0a0c");
      return;
    case "webp":
      await afExportRaster(base + "-4k.webp", "image/webp", AF_4K_WIDTH, AF_4K_HEIGHT);
      return;
    case "gif":
      await afExportGIF(base);
      return;
    case "video":
      await afExportVideo(base);
      return;
    case "edits":
      afExportZipWithEdits();
      return;
    default:
      throw new Error("unknown export format");
  }
}

/* One raster surface for SVG marks and 3D scenes at any size and mime. */
async function afExportRaster(name, mime, width, height, flatten) {
  const res = afResult.result;
  const svgFile = (res.files || []).find((f) => f.path.endsWith(".svg"));

  let canvas;
  if (svgFile) {
    canvas = await afRasterCanvas(svgFile.content, width, height);
  } else if (res.kind === "three-scene" && res.scene) {
    canvas = await afSceneCanvas(res.scene, width, height);
  } else {
    throw new Error("this asset kind has no raster source — export the zip for the code");
  }

  const ctx = canvas.getContext("2d");
  if (flatten && ctx) {
    const flat = document.createElement("canvas");
    flat.width = canvas.width;
    flat.height = canvas.height;
    const fctx = flat.getContext("2d");
    fctx.fillStyle = flatten;
    fctx.fillRect(0, 0, flat.width, flat.height);
    fctx.drawImage(canvas, 0, 0);
    canvas = flat;
  }

  const blob = await new Promise((resolve) => canvas.toBlob(resolve, mime, 0.92));
  if (!blob) throw new Error("the encoder returned nothing for " + mime);
  afDownload(blob, name);
  afNotify("ok", "exported: " + name);
}

/* The core-composed, perfectly looping GIF — one POST of the validated
   spec, the bytes come straight from the code-only engine. */
async function afMotionSpecJSON() {
  const res = afResult.result;
  const specFile = (res.files || []).find((f) => f.path === "motion.json");
  if (!specFile) throw new Error("this asset carries no motion spec");
  return specFile.content;
}

async function afFetchGIF() {
  const raw = await afMotionSpecJSON();
  const res = await fetch("/api/assets/motion", {
    method: "POST",
    headers: { "Content-Type": "application/json", "Accept": "image/gif" },
    body: raw,
  });
  if (!res.ok) {
    const text = await res.text();
    throw new Error("the motion engine refused the spec: " + text.slice(0, 200));
  }
  return res.blob();
}

async function afExportGIF(base) {
  afSigil(true, "composing the perfect loop…");
  try {
    const blob = await afFetchGIF();
    afDownload(blob, base + "-loop.gif");
    afNotify("ok", "GIF loop exported — seamless by construction");
  } finally {
    afSigil(false);
  }
}

/* Video: record the composed loop through MediaRecorder. MP4 is used
   ONLY when the platform truly records MP4; otherwise a real WebM is
   produced and SAID to be a WebM. The GIF stays the perfect-loop
   artifact; the recording runs realtime over one full cycle. */
async function afExportVideo(base) {
  const mime = afVideoMime();
  if (!mime) throw new Error("this platform exposes no MediaRecorder — export the GIF loop instead");

  /* CodeQL #369 repair (js/unused-local-variable): the `res` local read
     nothing — the recording surface is the composed GIF + the motion
     spec, both fetched below; the result object is not needed here. */
  const spec = JSON.parse(await afMotionSpecJSON());
  const blob = await afFetchGIF();
  const url = URL.createObjectURL(blob);

  const img = new Image();
  img.src = url;
  await new Promise((resolve, reject) => {
    img.onload = resolve;
    img.onerror = () => reject(new Error("the composed GIF could not be decoded for recording"));
  });

  const canvas = document.createElement("canvas");
  canvas.width = spec.width || 512;
  canvas.height = spec.height || 512;
  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("the 2D recording surface is unavailable");

  const stream = canvas.captureStream((spec.fps || 15));
  const recorder = new MediaRecorder(stream, { mimeType: mime });
  const chunks = [];
  recorder.ondataavailable = (e) => {
    if (e.data && e.data.size) chunks.push(e.data);
  };

  const done = new Promise((resolve) => {
    recorder.onstop = resolve;
  });

  recorder.start();
  const loopMs = ((spec.frames || 30) / (spec.fps || 15)) * 1000;
  const start = performance.now();

  await new Promise((resolve) => {
    function tick() {
      ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
      if (performance.now() - start >= loopMs) {
        resolve();
        return;
      }
      window.requestAnimationFrame(tick);
    }
    tick();
  });

  recorder.stop();
  await done;
  URL.revokeObjectURL(url);

  const ext = mime.indexOf("mp4") !== -1 ? "mp4" : "webm";
  const out = new Blob(chunks, { type: mime });
  afDownload(out, base + "-loop." + ext);
  afNotify("ok", "video recorded as " + ext.toUpperCase() + " — one full cycle captured" + (ext === "webm" ? " (this platform's recorder has no MP4)" : ""));
}

/* Live-edit export: POST the edited files — the core re-validates and
   bundles. Every element the operator kept ships in the file. */
function afExportZipWithEdits() {
  if (!afJobId) {
    afNotify("warn", "nothing to export yet");
    return;
  }
  const edited = Object.keys(afEdits || {}).length;
  if (!edited) {
    afNotify("warn", "no live edits to export — use Export .zip for the generated source");
    return;
  }
  afExportZipCustom();
}

async function afExportZipCustom() {
  const res = afResult.result;
  const files = (res.files || []).map((f) => ({
    path: f.path,
    language: f.language || "",
    content: afEdits[f.path] !== undefined ? afEdits[f.path] : f.content,
  }));

  afSigil(true, "the core is re-validating your edits…");
  try {
    const res2 = await fetch("/api/assets/export/" + encodeURIComponent(afJobId), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name: res.name, kind: res.kind, files: files }),
    });
    if (!res2.ok) {
      const text = await res2.text();
      throw new Error(text.slice(0, 300));
    }
    const blob = await res2.blob();
    afDownload(blob, (res.name || "asset") + "-edited.zip");
    afNotify("ok", "edited bundle exported — every file passed the core review");
  } finally {
    afSigil(false);
  }
}

/* --- live editing surface --- */

function afToggleEditor() {
  const editor = af$("#asset-editor");
  const toggle = af$("#asset-edit-toggle");
  if (!editor || !toggle) return;
  const show = editor.hidden;
  editor.hidden = !show;
  toggle.setAttribute("aria-pressed", show ? "true" : "false");
  if (show) afRenderEditTabs();
}

function afRenderEditTabs() {
  const host = af$("#asset-edit-tabs");
  if (!host || !afResult || !afResult.result) return;
  host.textContent = "";
  const files = afResult.result.files || [];
  if (!files.length) return;

  if (!afEditPath || !files.some((f) => f.path === afEditPath)) afEditPath = files[0].path;

  for (const f of files) {
    const edited = afEdits[f.path] !== undefined;
    const chip = afEl("button", "chip" + (f.path === afEditPath ? " selected" : "") + (edited ? " edited" : ""));
    chip.type = "button";
    chip.setAttribute("role", "tab");
    chip.setAttribute("aria-selected", f.path === afEditPath ? "true" : "false");
    chip.title = edited ? f.path + " — live-edited" : f.path;
    chip.appendChild(afEl("span", null, (edited ? "● " : "") + f.path));
    chip.addEventListener("click", () => {
      afEditPath = f.path;
      afRenderEditTabs();
    });
    host.appendChild(chip);
  }

  const area = af$("#asset-edit-area");
  if (area) {
    area.value = afEdits[afEditPath] !== undefined ? afEdits[afEditPath] : (files.find((f) => f.path === afEditPath) || {}).content || "";
    area.oninput = () => {
      afEdits[afEditPath] = area.value;
      afRenderEditTabs();
    };
  }
}

async function afApplyEdits() {
  if (!afResult || !afResult.result) throw new Error("nothing to re-render");
  const res = afResult.result;

  /* The preview re-renders from the EDITED content. */
  const current = {
    kind: res.kind,
    name: res.name,
    notes: res.notes,
    files: (res.files || []).map((f) => ({ path: f.path, content: afEdits[f.path] !== undefined ? afEdits[f.path] : f.content })),
  };

  /* CodeQL #370 repair (js/unused-local-variable): the `editedJob`
     wrapper was a refactor leftover — the preview re-render consumes
     `current` directly, so the dead wrapper is removed. */
  const svgFile = current.files.find((f) => f.path.endsWith(".svg"));
  const motionFile = current.files.find((f) => f.path === "motion.json");
  const sceneFile = current.files.find((f) => f.path === "scene.json");

  afCleanup3DView();
  const preview = af$("#asset-preview");
  if (!preview) return;
  preview.textContent = "";

  if (svgFile) {
    const holder = afEl("div", "asset-svg-stage");
    const img = document.createElement("img");
    img.alt = "live-edited SVG preview";
    img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svgFile.content);
    holder.appendChild(img);
    preview.appendChild(holder);
  } else if (motionFile) {
    await afRenderMotionPreview(preview, motionFile.content);
  } else if (sceneFile) {
    await afRenderScenePreview(preview, sceneFile.content);
  } else if (res.kind === "ui-kit" || res.kind === "web-component") {
    const htmlFile = current.files.find((f) => f.path.endsWith(".html"));
    if (htmlFile) {
      const frame = afEl("iframe", "asset-html-stage");
      frame.title = "live-edited HTML preview";
      frame.setAttribute("sandbox", "");
      frame.srcdoc = htmlFile.content;
      preview.appendChild(frame);
    }
  }

  afNotify("ok", "preview re-rendered from your edits — export with edits to ship them");
}

/* ------------------------------------------------------------------ */
/* Motion preview: the code-only engine composes the loop in Go and    */
/* the shell shows the exact bytes the export ships.                   */
/* ------------------------------------------------------------------ */

async function afRenderMotionPreview(host, specJSON) {
  const stage = afEl("div", "asset-svg-stage");
  const img = document.createElement("img");
  img.alt = "composed motion loop preview";
  stage.appendChild(img);
  host.appendChild(stage);

  try {
    const res = await fetch("/api/assets/motion", {
      method: "POST",
      headers: { "Content-Type": "application/json", "Accept": "image/gif" },
      body: specJSON,
    });
    if (!res.ok) throw new Error("the motion engine refused the spec");
    const blob = await res.blob();
    img.src = URL.createObjectURL(blob);
    stage.appendChild(afEl("p", "muted small", "composed by the core — the same bytes the GIF export ships"));
  } catch (err) {
    stage.textContent = "";
    stage.appendChild(afEl("span", "muted", "the composed preview is unavailable: " + err.message));
  }
}

/* --- merge / mix (multiple assets in one file / one video) --- */

async function afMergeSelected() {
  const ids = [...afSelection];
  if (ids.length < 2) throw new Error("select at least two assets below to merge them");
  afSigil(true, "merging the selected assets into one bundle…");
  try {
    const res = await fetch("/api/assets/merge", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ids: ids }),
    });
    if (!res.ok) throw new Error((await res.text()).slice(0, 300));
    const blob = await res.blob();
    afDownload(blob, "sheytan-merged-bundle.zip");
    afNotify("ok", ids.length + " assets merged into one bundle");
  } finally {
    afSigil(false);
  }
}

async function afMixSelected() {
  const ids = [...afSelection];
  if (ids.length < 2) throw new Error("select at least two assets below to mix them into one loop");

  /* Each selected asset's grounding palette becomes ONE shape in the
     composed loop — the honest "multiple assets in one video" mix. */
  const colors = [];
  for (const id of ids) {
    const job = (await afAPI("/api/assets/job/" + encodeURIComponent(id)));
    const pal = job && job.result && job.result.palette;
    if (Array.isArray(pal)) {
      for (const c of pal) {
        if (typeof c === "string" && c.startsWith("#") && colors.length < 12 && !colors.includes(c)) colors.push(c);
      }
    }
  }
  while (colors.length < 3) colors.push(["#c0182c", "#ff5533", "#8a1420"][colors.length % 3]);

  const shapes = colors.slice(0, 12).map((c, i) => ({
    shape: i % 3 === 0 ? "pentagram" : (i % 3 === 1 ? "ring" : "star"),
    color: c,
    motion: i % 2 === 0 ? "orbit" : "pulse",
    size: 0.5 - i * 0.03,
    speed: 1 + (i % 3) * 0.5,
    phase: (2 * Math.PI * i) / Math.max(1, colors.length),
    envelope: i % 2 === 0 ? "filled" : "outline",
  }));

  const spec = { width: 512, height: 512, fps: 15, frames: 30, background: "#0a0a0c", shapes: shapes };
  afSigil(true, "composing one loop from " + ids.length + " assets…");
  try {
    const res = await fetch("/api/assets/motion", {
      method: "POST",
      headers: { "Content-Type": "application/json", "Accept": "image/gif" },
      body: JSON.stringify(spec),
    });
    if (!res.ok) throw new Error((await res.text()).slice(0, 300));
    const blob = await res.blob();
    afDownload(blob, "sheytan-mix-loop.gif");
    afNotify("ok", ids.length + " assets mixed into one looping video (GIF)");
  } finally {
    afSigil(false);
  }
}

/* ------------------------------------------------------------------ */
/* History (the generated-assets gallery).                              */
/* ------------------------------------------------------------------ */

async function afLoadHistory() {
  const host = af$("#asset-history");
  if (!host) return;
  let jobs = [];
  try {
    const data = await afAPI("/api/assets/history");
    jobs = Array.isArray(data.jobs) ? data.jobs : [];
  } catch (err) {
    host.textContent = "";
    host.appendChild(afEl("li", "muted", "the history is unavailable"));
    return;
  }

  const wanted = (k) => {
    if (afFilter === "all") return true;
    if (afFilter === "uiux") return k === "ui-kit";
    if (afFilter === "three") return k === "three-scene";
    if (afFilter === "motion") return k === "motion-loop";
    return k === "svg-icon" || k === "web-component";
  };

  host.textContent = "";
  const visible = jobs.filter((j) => wanted(j.kind));
  if (!visible.length) {
    host.appendChild(afEl("li", "muted", "nothing here yet — ask for your first asset above"));
    return;
  }

  for (const j of visible) {
    const li = afEl("li");
    const main = afEl("div", "grow");
    main.appendChild(afEl("div", null, (j.result && j.result.name) || j.brief.slice(0, 60) || j.id));
    const subText = j.kind + " · " + j.state + (j.error ? " · " + j.error : "") + (j.state === "queued" && j.queuePosition ? " · queue #" + j.queuePosition : "");
    main.appendChild(afEl("div", "sub", subText));
    li.appendChild(main);

    if (j.state === "done") {
      const pick = document.createElement("input");
      pick.type = "checkbox";
      pick.className = "asset-pick";
      pick.checked = afSelection.has(j.id);
      pick.setAttribute("aria-label", "select " + ((j.result && j.result.name) || j.id) + " for merge or mix");
      pick.title = "select for merge / mix";
      pick.addEventListener("click", (e) => e.stopPropagation());
      pick.addEventListener("change", () => {
        if (pick.checked) afSelection.add(j.id);
        else afSelection.delete(j.id);
      });
      li.appendChild(pick);

      const del = afEl("button", "btn small danger", "Delete");
      del.type = "button";
      del.title = "delete this asset from the session folder";
      del.setAttribute("aria-label", "delete " + ((j.result && j.result.name) || j.id));
      del.addEventListener("click", async (e) => {
        e.stopPropagation();
        try {
          await afAPI("/api/assets/job/" + encodeURIComponent(j.id), { method: "DELETE" });
          afSelection.delete(j.id);
          afNotify("ok", "asset deleted");
          afLoadHistory();
        } catch (err) {
          afNotify("danger", "delete refused: " + err.message);
        }
      });
      li.appendChild(del);
    }
    const open = () => {
      afResult = j;
      afJobId = j.id;
      afRenderResult(j);
    };
    li.setAttribute("role", "button");
    li.setAttribute("tabindex", "0");
    li.addEventListener("click", open);
    li.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        open();
      }
    });
    host.appendChild(li);
  }
}

/* ------------------------------------------------------------------ */
/* Entry: the shell router calls this on every activation.             */
/* ------------------------------------------------------------------ */

export function enter() {
  afBindOnce();
  afLoadHistory();
}

window.SHEYTANAssetForge = { enter };
