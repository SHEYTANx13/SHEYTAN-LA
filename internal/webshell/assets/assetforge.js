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
];

const AF_FILTERS = [
  { id: "all", label: "All" },
  { id: "uiux", label: "UI/UX" },
  { id: "three", label: "3D" },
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
    });
    host.appendChild(chip);
  }
}

function afBindOnce() {
  if (afBound) return;
  afBound = true;

  afRenderKinds();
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

  const file = af$("#asset-image");
  if (file) file.addEventListener("change", () => afUploadImage(file.files && file.files[0]).catch((err) => afNotify("danger", "picture refused: " + err.message)));

  const clear = af$("#asset-image-clear");
  if (clear) clear.addEventListener("click", () => afClearImage().catch((err) => afNotify("danger", "clear failed: " + err.message)));

  const copy = af$("#asset-copy");
  if (copy) copy.addEventListener("click", () => afCopyCode().catch((err) => afNotify("danger", "copy refused: " + err.message)));

  const png = af$("#asset-png");
  if (png) png.addEventListener("click", () => afExportPNG().catch((err) => afNotify("danger", "PNG export refused: " + err.message)));

  const zip = af$("#asset-zip");
  if (zip) zip.addEventListener("click", () => afExportZip());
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
    thumb.src = afImageURL;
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

  try {
    const started = await afAPI("/api/assets/generate", {
      method: "POST",
      body: { kind: afKind, prompt: prompt, vision: !!afImageURL },
    });

    afJobId = started.jobId || "";
    afPolls = 0;
    afStartPolling();
  } catch (err) {
    afSigil(false);
    afBusy(af$("#asset-generate"), false);
    if (note) note.textContent = "";
    throw err;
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
        if (note) note.textContent = "verified by the core review";
        afResult = job;
        afRenderResult(job);
        afLoadHistory();
      } else if (job.state === "failed") {
        afStopPolling();
        afSigil(false);
        afBusy(af$("#asset-generate"), false);
        if (note) note.textContent = "";
        afNotify("danger", "the laboratory refused this output: " + (job.error || "unknown"));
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

  if (res.kind === "svg-icon" && svgFile) {
    const holder = afEl("div", "asset-svg-stage");
    const img = document.createElement("img");
    img.alt = res.name || "generated SVG";
    img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svgFile.content);
    holder.appendChild(img);
    preview.appendChild(holder);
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
    li.appendChild(afEl("div", "grow mono", f.path));
    li.appendChild(afEl("span", "sub", (f.content.length / 1024).toFixed(1) + " KB"));
    files.appendChild(li);
  }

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

async function afExportPNG() {
  if (!afResult || !afResult.result) throw new Error("nothing to export yet");
  const res = afResult.result;

  const svgFile = (res.files || []).find((f) => f.path.endsWith(".svg"));
  if (svgFile) {
    await afRasterizeSVG(svgFile.content, (res.name || "asset") + "-4k.png");
    return;
  }

  if (res.kind === "three-scene" && res.scene) {
    await afSnapshot3D(res.scene, (res.name || "asset") + "-4k.png");
    return;
  }

  throw new Error("this asset kind has no raster source — export the zip for the code");
}

const AF_4K_WIDTH = 3840;
const AF_4K_HEIGHT = 2160;

async function afRasterizeSVG(svgContent, name) {
  const img = new Image();
  img.decoding = "async";
  const loaded = new Promise((resolve, reject) => {
    img.onload = () => resolve();
    img.onerror = () => reject(new Error("the SVG could not be rasterized"));
    img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svgContent);
  });
  await loaded;

  const canvas = document.createElement("canvas");
  canvas.width = AF_4K_WIDTH;
  canvas.height = AF_4K_HEIGHT;

  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("the 2D raster surface is unavailable");
  ctx.imageSmoothingQuality = "high";
  ctx.fillStyle = "#00000000";
  ctx.clearRect(0, 0, AF_4K_WIDTH, AF_4K_HEIGHT);

  /* Preserve aspect: fit the mark inside the 4K frame, centered. */
  const ratio = Math.min(AF_4K_WIDTH / (img.naturalWidth || 1), AF_4K_HEIGHT / (img.naturalHeight || 1));
  const w = Math.max(1, Math.round((img.naturalWidth || 1) * ratio));
  const h = Math.max(1, Math.round((img.naturalHeight || 1) * ratio));
  ctx.drawImage(img, Math.floor((AF_4K_WIDTH - w) / 2), Math.floor((AF_4K_HEIGHT - h) / 2), w, h);

  const blob = await new Promise((resolve) => canvas.toBlob(resolve, "image/png"));
  if (!blob) throw new Error("the PNG encoder returned nothing");
  afDownload(blob, name);
  afNotify("ok", "4K PNG exported: " + name);
}

async function afSnapshot3D(spec, name) {
  afSigil(true, "rendering the 4K frame…");
  try {
    const THREE = await afEnsureThree();
    const canvas = document.createElement("canvas");
    canvas.width = AF_4K_WIDTH;
    canvas.height = AF_4K_HEIGHT;

    const renderer = new THREE.WebGLRenderer({ canvas: canvas, antialias: true, preserveDrawingBuffer: true });
    renderer.setSize(AF_4K_WIDTH, AF_4K_HEIGHT, false);

    const scene = new THREE.Scene();
    scene.background = new THREE.Color(spec.background || "#10141c");
    const camera = new THREE.PerspectiveCamera(spec.camera && spec.camera.fov ? spec.camera.fov : 45, AF_4K_WIDTH / AF_4K_HEIGHT, 0.1, 2000);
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
      const mat = o.material || {};
      const mesh = new THREE.Mesh(
        new THREE.BoxGeometry(1, 1, 1),
        new THREE.MeshStandardMaterial({ color: new THREE.Color(mat.color || "#888888"), metalness: mat.metalness || 0, roughness: mat.roughness === undefined ? 0.5 : mat.roughness })
      );
      const p = o.position || [0, 0, 0];
      mesh.position.set(p[0], p[1], p[2]);
      scene.add(mesh);
    }

    renderer.render(scene, camera);
    const blob = await new Promise((resolve) => canvas.toBlob(resolve, "image/png"));
    renderer.dispose();

    if (!blob) throw new Error("the 4K WebGL frame could not be captured");
    afDownload(blob, name);
    afNotify("ok", "4K PNG exported: " + name);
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
    li.setAttribute("role", "button");
    li.setAttribute("tabindex", "0");
    const main = afEl("div", "grow");
    main.appendChild(afEl("div", null, (j.result && j.result.name) || j.brief.slice(0, 60) || j.id));
    main.appendChild(afEl("div", "sub", j.kind + " · " + j.state + (j.error ? " · " + j.error : "")));
    li.appendChild(main);
    const open = () => {
      afResult = j;
      afJobId = j.id;
      afRenderResult(j);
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
}

/* ------------------------------------------------------------------ */
/* Entry: the shell router calls this on every activation.             */
/* ------------------------------------------------------------------ */

export function enter() {
  afBindOnce();
  afLoadHistory();
}

window.SHEYTANAssetForge = { enter };
