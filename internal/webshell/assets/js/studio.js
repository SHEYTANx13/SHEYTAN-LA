const MAX_NODES = 512;
const MAX_EDGES = 2048;
const DPR_CAP = 2;
const STATE_POLL_MS = 1e4;
const MODEL_COLOR = 15133167;
const EDGE_COLOR = 5857646;
const KIND_COLORS = {
  host: 5941734,
  cpu: 8372095,
  ram: 10134450,
  gpu: 14722136,
  npu: 12616956,
  engine: 14051946,
  governor: 6604743,
  sessions: 9425295,
  tools: 13676640,
  model: 15133167
};
function parseTopology(data) {
  if (typeof data !== "object" || data === null) return null;
  const d = data;
  if (!Array.isArray(d.nodes) || d.nodes.length === 0) return null;
  if (d.edges !== void 0 && !Array.isArray(d.edges)) return null;
  const ids = /* @__PURE__ */ new Set();
  const nodes = [];
  for (const raw of d.nodes) {
    if (typeof raw !== "object" || raw === null) return null;
    const n = raw;
    if (typeof n.id !== "string" || n.id.length === 0) return null;
    if (typeof n.label !== "string" || n.label.length === 0) return null;
    if (ids.has(n.id)) return null;
    ids.add(n.id);
    nodes.push({
      id: n.id,
      kind: typeof n.kind === "string" ? n.kind : "default",
      label: n.label,
      detail: typeof n.detail === "string" ? n.detail : void 0,
      status: typeof n.status === "string" ? n.status : void 0,
      metrics: typeof n.metrics === "object" && n.metrics !== null ? n.metrics : void 0
    });
  }
  const edges = [];
  if (Array.isArray(d.edges)) {
    for (const raw of d.edges) {
      if (typeof raw !== "object" || raw === null) return null;
      const e = raw;
      if (typeof e.from !== "string" || !ids.has(e.from) || typeof e.to !== "string" || !ids.has(e.to) || typeof e.relation !== "string") {
        return null;
      }
      edges.push({ from: e.from, to: e.to, relation: e.relation });
    }
  }
  return {
    generatedAt: typeof d.generatedAt === "string" ? d.generatedAt : "",
    appVersion: typeof d.appVersion === "string" ? d.appVersion : "",
    source: typeof d.source === "string" ? d.source : "",
    nodes,
    edges
  };
}
function el(tag, cls, text) {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== void 0) node.textContent = text;
  return node;
}
async function apiState() {
  try {
    const res = await fetch("/api/studio/state", { headers: { Accept: "application/json" } });
    const data = await res.json();
    if (!res.ok) return null;
    return typeof data === "object" && data !== null ? data : null;
  } catch {
    return null;
  }
}
async function apiAction(path) {
  try {
    const res = await fetch(path, { method: "POST", headers: { Accept: "application/json" } });
    return res.ok;
  } catch {
    return false;
  }
}
function kvInto(host, data) {
  host.textContent = "";
  for (const [key, value] of Object.entries(data)) {
    const row = el("div", "kv");
    const k = el("span", "k", key);
    const v = el("span", "v");
    v.classList.add("mono");
    v.textContent = typeof value === "boolean" ? value ? "yes" : "no" : String(value ?? "—");
    row.append(k, v);
    host.appendChild(row);
  }
}
async function loadStudioState(stateHost2) {
  if (!stateHost2) return;
  const data = await apiState();
  if (!data) {
    stateHost2.textContent = "";
    stateHost2.appendChild(el("span", "muted", "studio state unavailable"));
    return;
  }
  kvInto(stateHost2, data);
}
const _TopologyScene = class _TopologyScene {
  constructor(host) {
    this.canvas = null;
    this.renderer = null;
    this.scene = null;
    this.camera = null;
    this.three = null;
    this.theta = Math.PI / 4;
    this.phi = Math.PI / 3;
    this.radius = 14;
    this.nodeCount = 0;
    this.edgeCount = 0;
    this.capped = false;
    this.disposed = false;
    this.frame = 0;
    this.drag = null;
    this.disposables = { geoms: [], mats: [] };
    this.host = host;
  }
  /** STRICT probe (blueprint §04): WebGL2 or nothing — r163 dropped WebGL1. */
  static webgl2Available() {
    try {
      const c = document.createElement("canvas");
      return Boolean(c.getContext("webgl2"));
    } catch {
      return false;
    }
  }
  /**
   * ONE dynamic import of the ONE vendored same-origin module. The URL
   * is carried in a constant (not a literal specifier) so the strict
   * type-check does not try to resolve a runtime-only path at build
   * time; the value is fixed and the module is cached for the page's
   * lifetime — every scene shares this single copy.
   */
  static loadThree() {
    if (!_TopologyScene.threePromise) {
      const url = "/vendor/three/three.module.js";
      _TopologyScene.threePromise = import(url).then((m) => m).catch(() => {
        _TopologyScene.threePromise = null;
        throw new Error("the vendored Three.js module failed to load");
      });
    }
    return _TopologyScene.threePromise;
  }
  async render(topo, note) {
    if (this.disposed) return;
    note.textContent = "";
    this.capped = topo.nodes.length > MAX_NODES || topo.edges.length > MAX_EDGES;
    if (this.capped) {
      this.nodeCount = Math.min(topo.nodes.length, MAX_NODES);
      this.edgeCount = Math.min(topo.edges.length, MAX_EDGES);
      note.appendChild(
        el(
          "span",
          "muted small",
          "Large topology: rendering the first " + this.nodeCount + " nodes / " + this.edgeCount + " edges — the textual list below is always complete."
        )
      );
    }
    if (!_TopologyScene.webgl2Available()) {
      this.disposeScene();
      note.appendChild(
        el(
          "span",
          "muted",
          "WebGL2 is unavailable in this WebView — the 3D stage stays dark and the textual topology below is the complete view."
        )
      );
      return;
    }
    try {
      this.three = await _TopologyScene.loadThree();
    } catch (err) {
      this.disposeScene();
      note.appendChild(el("span", "muted", err.message));
      return;
    }
    if (this.disposed) return;
    this.buildScene(topo);
    this.draw();
  }
  buildScene(topo) {
    const THREE = this.three;
    this.disposeScene();
    const scene2 = new THREE.Scene();
    const width = Math.max(1, this.host.clientWidth);
    const height = Math.max(1, this.host.clientHeight);
    const camera = new THREE.PerspectiveCamera(50, width / height, 0.1, 400);
    const renderer = new THREE.WebGLRenderer({ antialias: true, alpha: false });
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, DPR_CAP));
    renderer.setSize(width, height);
    this.canvas = renderer.domElement;
    this.canvas.className = "studio-canvas";
    this.canvas.setAttribute("aria-hidden", "true");
    this.host.textContent = "";
    this.host.appendChild(this.canvas);
    this.canvas.addEventListener("webglcontextlost", (ev) => {
      ev.preventDefault();
      this.disposeScene();
      const note = document.getElementById("studio-note");
      if (note) {
        note.textContent = "";
        note.appendChild(
          el("span", "muted", "WebGL context lost — the scene was disposed to recover memory. Refresh re-renders it.")
        );
      }
    });
    const nodes = topo.nodes.slice(0, MAX_NODES);
    this.nodeCount = nodes.length;
    this.edgeCount = 0;
    const positions = /* @__PURE__ */ new Map();
    const ring = (i, count, level) => {
      const angle = i / Math.max(1, count) * Math.PI * 2;
      const r = 3 + level * 3.2;
      return [Math.cos(angle) * r, level * 2.4 - 2.4, Math.sin(angle) * r];
    };
    const meshes = [];
    const geoms = [];
    const mats = [];
    nodes.forEach((node, i) => {
      const known = KIND_COLORS[node.kind];
      const color = new THREE.Color(known ?? MODEL_COLOR);
      let geometry;
      if (node.kind === "host") geometry = new THREE.BoxGeometry(1.6, 1.6, 1.6);
      else if (node.kind === "engine") geometry = new THREE.ConeGeometry(0.8, 1.5, 24);
      else geometry = new THREE.SphereGeometry(0.55, 24, 18);
      const material = new THREE.MeshBasicMaterial({ color });
      const pos = ring(i, nodes.length, i % 3);
      const mesh = new THREE.Mesh(geometry, material);
      mesh.position.set(pos[0], pos[1], pos[2]);
      positions.set(node.id, pos);
      scene2.add(mesh);
      meshes.push(mesh);
      geoms.push(geometry);
      mats.push(material);
    });
    const edges = topo.edges.slice(0, MAX_EDGES);
    this.edgeCount = edges.length;
    if (edges.length > 0) {
      const pts = [];
      for (const edge of edges) {
        const a = positions.get(edge.from);
        const b = positions.get(edge.to);
        if (a && b) {
          pts.push(new THREE.Vector3(a[0], a[1], a[2]));
          pts.push(new THREE.Vector3(b[0], b[1], b[2]));
        }
      }
      if (pts.length > 0) {
        const lg = new THREE.BufferGeometry();
        lg.setFromPoints(pts);
        const lm = new THREE.LineBasicMaterial({ color: EDGE_COLOR });
        const lines = new THREE.LineSegments(lg, lm);
        scene2.add(lines);
        geoms.push(lg);
        mats.push(lm);
      }
    }
    this.scene = scene2;
    this.camera = camera;
    this.renderer = renderer;
    this.track(geoms, mats);
    this.bindPointer();
  }
  track(geoms, mats) {
    this.disposables = { geoms, mats };
  }
  /** Camera from the spherical orbit + one paint. On demand only. */
  draw() {
    if (!this.renderer || !this.scene || !this.camera || this.disposed) return;
    const sinPhi = Math.sin(this.phi);
    const THREE = this.three;
    const target = new THREE.Vector3(0, 0, 0);
    this.camera.position.set(
      this.radius * sinPhi * Math.cos(this.theta),
      this.radius * Math.cos(this.phi),
      this.radius * sinPhi * Math.sin(this.theta)
    );
    this.camera.lookAt(target);
    this.renderer.render(this.scene, this.camera);
  }
  /** Coalesced draw for interaction bursts (one frame, never a loop). */
  scheduleDraw() {
    if (this.frame || this.disposed) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.draw();
    });
  }
  bindPointer() {
    const c = this.canvas;
    if (!c) return;
    c.addEventListener("pointerdown", (ev) => {
      this.drag = { x: ev.clientX, y: ev.clientY };
      c.setPointerCapture(ev.pointerId);
    });
    c.addEventListener("pointermove", (ev) => {
      if (!this.drag) return;
      const dx = ev.clientX - this.drag.x;
      const dy = ev.clientY - this.drag.y;
      this.drag = { x: ev.clientX, y: ev.clientY };
      this.theta += dx * 8e-3;
      this.phi = Math.min(Math.PI - 0.2, Math.max(0.2, this.phi - dy * 8e-3));
      this.scheduleDraw();
    });
    const end = () => {
      this.drag = null;
    };
    c.addEventListener("pointerup", end);
    c.addEventListener("pointercancel", end);
    c.addEventListener(
      "wheel",
      (ev) => {
        ev.preventDefault();
        this.radius = Math.min(60, Math.max(4, this.radius + Math.sign(ev.deltaY) * 1.2));
        this.scheduleDraw();
      },
      { passive: false }
    );
  }
  /** Resize to the host box (called by the screen-change listener). */
  resize() {
    if (!this.renderer || !this.camera || this.disposed) return;
    const width = Math.max(1, this.host.clientWidth);
    const height = Math.max(1, this.host.clientHeight);
    this.camera.aspect = width / height;
    this.camera.updateProjectionMatrix();
    this.renderer.setSize(width, height);
    this.scheduleDraw();
  }
  disposeScene() {
    for (const g of this.disposables.geoms) g.dispose();
    for (const m of this.disposables.mats) m.dispose();
    this.disposables = { geoms: [], mats: [] };
    if (this.renderer) {
      this.renderer.dispose();
      this.renderer = null;
    }
    this.scene = null;
    this.camera = null;
    if (this.canvas && this.canvas.parentElement === this.host) {
      this.canvas.remove();
    }
    this.canvas = null;
    this.nodeCount = 0;
    this.edgeCount = 0;
  }
  /** Leaving the tab: everything goes back (resource isolation rule). */
  dispose() {
    this.disposed = true;
    if (this.frame) cancelAnimationFrame(this.frame);
    this.frame = 0;
    this.disposeScene();
    this.host.textContent = "";
  }
};
_TopologyScene.threePromise = null;
let TopologyScene = _TopologyScene;
function renderTextual(topo, listHost2, metaHost2) {
  metaHost2.textContent = "";
  const bits = [];
  if (topo.generatedAt) bits.push("generated " + new Date(topo.generatedAt).toLocaleString());
  if (topo.source) bits.push("source: " + topo.source);
  bits.push(topo.nodes.length + " nodes, " + topo.edges.length + " relations");
  metaHost2.appendChild(el("span", "muted small mono", bits.join(" · ")));
  listHost2.textContent = "";
  const ul = el("ul", "studio-nodelist");
  for (const node of topo.nodes) {
    const li = el("li");
    const title = el("span", "studio-node-label", node.label);
    const kind = el("span", "mono muted", node.kind + (node.status ? " · " + node.status : ""));
    li.append(title, document.createTextNode(" "), kind);
    if (node.detail) li.appendChild(el("div", "muted small", node.detail));
    if (node.metrics) {
      const parts = Object.entries(node.metrics).map(([k, v]) => k + ": " + v).join(" · ");
      if (parts) li.appendChild(el("div", "muted small", parts));
    }
    ul.appendChild(li);
  }
  listHost2.appendChild(ul);
  if (topo.edges.length > 0) {
    const eul = el("ul", "studio-nodelist");
    for (const edge of topo.edges) {
      eul.appendChild(el("li", "muted small", edge.from + " —" + edge.relation + "→ " + edge.to));
    }
    listHost2.appendChild(eul);
  }
}
async function loadTopology(scene2, note, listHost2, metaHost2) {
  if (!note || !listHost2 || !metaHost2) return;
  let parsed = null;
  let error = "";
  try {
    const res = await fetch("/api/studio/topology", { headers: { Accept: "application/json" } });
    const data = await res.json();
    if (typeof data === "object" && data !== null && data.enabled === false) {
      const reason = data.reason;
      note.textContent = "";
      note.appendChild(el("span", "muted", typeof reason === "string" ? reason : "the 3D Studio is disabled in Settings"));
      return;
    }
    if (!res.ok) throw new Error("HTTP " + res.status);
    parsed = parseTopology(data);
    if (!parsed) error = "the topology answer failed validation — nothing was fabricated";
  } catch (err) {
    error = "topology unavailable: " + (err instanceof Error ? err.message : String(err));
  }
  if (!parsed) {
    note.textContent = "";
    note.appendChild(el("span", "muted", error || "topology unavailable"));
    return;
  }
  renderTextual(parsed, listHost2, metaHost2);
  if (scene2) await scene2.render(parsed, note);
}
let bound = false;
let stateTimer = 0;
let scene = null;
let stageHost = null;
let noteHost = null;
let listHost = null;
let metaHost = null;
let stateHost = null;
function stopStatePoll() {
  if (stateTimer) window.clearInterval(stateTimer);
  stateTimer = 0;
}
function boot() {
  if (bound) return;
  stageHost = document.getElementById("studio-stage");
  noteHost = document.getElementById("studio-note");
  listHost = document.getElementById("studio-textual");
  metaHost = document.getElementById("studio-meta");
  stateHost = document.getElementById("studio-state");
  if (!stageHost || !noteHost || !listHost || !metaHost) return;
  bound = true;
  const bindButton = (id, path) => {
    const btn = document.getElementById(id);
    if (!btn || btn.dataset.studioBound === "1") return;
    btn.dataset.studioBound = "1";
    btn.addEventListener("click", () => {
      void apiAction(path).then(() => loadStudioState(stateHost));
    });
  };
  bindButton("studio-start", "/api/studio/start");
  bindButton("studio-stop", "/api/studio/stop");
  const refresh = document.getElementById("studio-refresh");
  refresh?.addEventListener("click", () => {
    void loadStudioState(stateHost);
    void loadTopology(scene, noteHost, listHost, metaHost);
  });
  document.addEventListener("sheytan:view", (ev) => {
    const id = ev.detail?.id;
    const stage = stageHost;
    const note = noteHost;
    const list = listHost;
    const meta = metaHost;
    const state = stateHost;
    if (!stage || !note || !list || !meta) return;
    if (id === "studio") {
      void loadStudioState(state);
      if (!scene) scene = new TopologyScene(stage);
      scene.disposed = false;
      void loadTopology(scene, note, list, meta);
      if (!stateTimer) {
        stateTimer = window.setInterval(() => {
          if (!document.hidden) void loadStudioState(state);
        }, STATE_POLL_MS);
      }
    } else {
      stopStatePoll();
      scene?.dispose();
      scene = null;
    }
  });
  document.addEventListener("sheytan:screen", () => {
    if (scene && !scene.disposed) scene.resize();
  });
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && stateTimer) void loadStudioState(stateHost);
  });
}
if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", boot, { once: true });
} else {
  boot();
}
