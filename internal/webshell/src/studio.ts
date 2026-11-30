// SHEYTAN-LA adaptive web shell — TypeScript source layer (UI-LA-01 §07).
//
// studio.ts — the 3D Studio workspace controller (run 46342626805 UI
// update; blueprint phases P2+P3 applied to the primary shell).
//
// What this module owns (presentation only — Go stays the one authority):
//   - the honest viewer lifecycle surface (start/stop/state, unchanged
//     contract with internal/api/studio.go);
//   - the IN-SHELL topology route: it fetches the ONE validated,
//     read-only topology DTO from /api/studio/topology (same-origin,
//     GET-only, no command route exists for the scene) and renders it
//     through the SHARED vendored Three.js runtime at /vendor/three —
//     the exact same pinned copy AssetForge and the standalone viewer
//     use (ONE version, ONE license authority, no second copy, no CDN).
//
// Scene rules (blueprint §04/§05/§08):
//   - STRICT WebGL2 probe: WebGL1 is not a fallback (unsupported since
//     Three.js r163); no WebGL2 → an explicit reason + the textual
//     topology, which is ALWAYS rendered as the accessible equivalent;
//   - render ON DEMAND: no permanent rAF loop — frames happen on
//     activation, refresh, interaction and screen-change only; a hidden
//     document never draws;
//   - ONE renderer lifecycle per activation; leaving the tab disposes
//     geometry, materials and the renderer; context loss disposes and
//     falls back to the textual view with the reason;
//   - pixel ratio capped at 2 — the scene never renders 4K because the
//     window is large;
//   - node/edge render counts are bounded with an honest overflow note;
//   - the scene never probes hardware, never reads files, never calls
//     a command route — it renders exactly the evidence the core serves.

type ThreeModule = Record<string, unknown>;

/** Minimal structural surface the scene uses from the vendored module. */
interface SceneLike {
  add(object: unknown): void;
}
interface CameraLike {
  position: { set(x: number, y: number, z: number): void };
  lookAt(target: unknown): void;
  aspect: number;
  updateProjectionMatrix(): void;
}
interface RendererLike {
  setPixelRatio(ratio: number): void;
  setSize(w: number, h: number): void;
  render(scene: unknown, camera: unknown): void;
  dispose(): void;
  domElement: HTMLCanvasElement;
}
interface MeshLike {
  position: { set(x: number, y: number, z: number): void };
}
interface Disposable {
  dispose(): void;
}

/** The pinned vendored Three.js, narrowed to the constructors in use. */
interface ThreeApi {
  Scene: new () => SceneLike;
  PerspectiveCamera: new (fov: number, aspect: number, near: number, far: number) => CameraLike;
  WebGLRenderer: new (opts: Record<string, unknown>) => RendererLike;
  SphereGeometry: new (r: number, ws: number, hs: number) => Disposable;
  BoxGeometry: new (a: number, b: number, c: number) => Disposable;
  ConeGeometry: new (r: number, h: number, s: number) => Disposable;
  BufferGeometry: new () => Disposable & { setFromPoints(points: unknown[]): void };
  MeshBasicMaterial: new (opts: Record<string, unknown>) => Disposable;
  LineBasicMaterial: new (opts: Record<string, unknown>) => Disposable;
  Mesh: new (geometry: unknown, material: unknown) => MeshLike;
  LineSegments: new (geometry: unknown, material: unknown) => unknown;
  Vector3: new (x: number, y: number, z: number) => unknown;
  Color: new (color: number) => unknown;
}

interface TopologyNode {
  id: string;
  kind: string;
  label: string;
  detail?: string | undefined;
  status?: string | undefined;
  metrics?: Record<string, string> | undefined;
}

interface TopologyEdge {
  from: string;
  to: string;
  relation: string;
}

interface Topology {
  generatedAt: string;
  appVersion: string;
  source: string;
  nodes: TopologyNode[];
  edges: TopologyEdge[];
}

/** Render bounds (the Go DTO is bounded too; the scene adds its own). */
const MAX_NODES = 512;
const MAX_EDGES = 2048;
const DPR_CAP = 2;
const STATE_POLL_MS = 10000;

/** The default node color (the viewer's model tone) — a real constant,
 * because a Record lookup under noUncheckedIndexedAccess can be
 * undefined and the strict build refuses to hand that to a constructor. */
const MODEL_COLOR = 0xe6e9ef;
const EDGE_COLOR = 0x59616e;

/** The kind→color mapping of the standalone viewer — one brand. */
const KIND_COLORS: Record<string, number> = {
  host: 0x5aa9e6, cpu: 0x7fbf7f, ram: 0x9aa3b2, gpu: 0xe0a458,
  npu: 0xc084fc, engine: 0xd66a6a, governor: 0x64c7c7,
  sessions: 0x8fd18f, tools: 0xd0b060, model: 0xe6e9ef,
};

/** Boundary validation for the topology DTO (fail closed, honestly). */
function parseTopology(data: unknown): Topology | null {
  if (typeof data !== "object" || data === null) return null;
  const d = data as Record<string, unknown>;
  if (!Array.isArray(d.nodes) || d.nodes.length === 0) return null;
  if (d.edges !== undefined && !Array.isArray(d.edges)) return null;
  const ids = new Set<string>();
  const nodes: TopologyNode[] = [];
  for (const raw of d.nodes) {
    if (typeof raw !== "object" || raw === null) return null;
    const n = raw as Record<string, unknown>;
    if (typeof n.id !== "string" || n.id.length === 0) return null;
    if (typeof n.label !== "string" || n.label.length === 0) return null;
    if (ids.has(n.id)) return null;
    ids.add(n.id);
    nodes.push({
      id: n.id,
      kind: typeof n.kind === "string" ? n.kind : "default",
      label: n.label,
      detail: typeof n.detail === "string" ? n.detail : undefined,
      status: typeof n.status === "string" ? n.status : undefined,
      metrics:
        typeof n.metrics === "object" && n.metrics !== null
          ? (n.metrics as Record<string, string>)
          : undefined,
    });
  }
  const edges: TopologyEdge[] = [];
  if (Array.isArray(d.edges)) {
    for (const raw of d.edges) {
      if (typeof raw !== "object" || raw === null) return null;
      const e = raw as Record<string, unknown>;
      if (
        typeof e.from !== "string" || !ids.has(e.from) ||
        typeof e.to !== "string" || !ids.has(e.to) ||
        typeof e.relation !== "string"
      ) {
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
    edges,
  };
}

function el(tag: string, cls?: string, text?: string): HTMLElement {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== undefined) node.textContent = text;
  return node;
}

/* ------------------------------------------------------------------ */
/* Viewer lifecycle (start / stop / state) — same contract as before.  */
/* ------------------------------------------------------------------ */

async function apiState(): Promise<Record<string, unknown> | null> {
  try {
    const res = await fetch("/api/studio/state", { headers: { Accept: "application/json" } });
    const data: unknown = await res.json();
    if (!res.ok) return null;
    return typeof data === "object" && data !== null ? (data as Record<string, unknown>) : null;
  } catch {
    return null;
  }
}

async function apiAction(path: string): Promise<boolean> {
  try {
    const res = await fetch(path, { method: "POST", headers: { Accept: "application/json" } });
    return res.ok;
  } catch {
    return false;
  }
}

/* Key/value rows reuse the shell's existing .kv contract (css/views.css). */
function kvInto(host: HTMLElement, data: Record<string, unknown>): void {
  host.textContent = "";
  for (const [key, value] of Object.entries(data)) {
    const row = el("div", "kv");
    const k = el("span", "k", key);
    const v = el("span", "v");
    v.classList.add("mono");
    v.textContent = typeof value === "boolean" ? (value ? "yes" : "no") : String(value ?? "—");
    row.append(k, v);
    host.appendChild(row);
  }
}

async function loadStudioState(stateHost: HTMLElement | null): Promise<void> {
  if (!stateHost) return;
  const data = await apiState();
  if (!data) {
    stateHost.textContent = "";
    stateHost.appendChild(el("span", "muted", "studio state unavailable"));
    return;
  }
  kvInto(stateHost, data);
}

/* ------------------------------------------------------------------ */
/* The in-shell scene host.                                            */
/* ------------------------------------------------------------------ */

class TopologyScene {
  private host: HTMLElement;
  private canvas: HTMLCanvasElement | null = null;
  private renderer: RendererLike | null = null;
  private scene: SceneLike | null = null;
  private camera: CameraLike | null = null;
  private three: ThreeModule | null = null;
  private theta = Math.PI / 4;
  private phi = Math.PI / 3;
  private radius = 14;
  private nodeCount = 0;
  private edgeCount = 0;
  capped = false;
  disposed = false;
  private frame = 0;
  private drag: { x: number; y: number } | null = null;

  constructor(host: HTMLElement) {
    this.host = host;
  }

  /** STRICT probe (blueprint §04): WebGL2 or nothing — r163 dropped WebGL1. */
  static webgl2Available(): boolean {
    try {
      const c = document.createElement("canvas");
      return Boolean(c.getContext("webgl2"));
    } catch {
      return false;
    }
  }

  private static threePromise: Promise<ThreeModule> | null = null;

  /**
   * ONE dynamic import of the ONE vendored same-origin module. The URL
   * is carried in a constant (not a literal specifier) so the strict
   * type-check does not try to resolve a runtime-only path at build
   * time; the value is fixed and the module is cached for the page's
   * lifetime — every scene shares this single copy.
   */
  static loadThree(): Promise<ThreeModule> {
    if (!TopologyScene.threePromise) {
      const url = "/vendor/three/three.module.js";
      TopologyScene.threePromise = import(url)
        .then((m) => m as ThreeModule)
        .catch(() => {
          TopologyScene.threePromise = null;
          throw new Error("the vendored Three.js module failed to load");
        });
    }
    return TopologyScene.threePromise;
  }

  async render(topo: Topology, note: HTMLElement): Promise<void> {
    if (this.disposed) return;
    note.textContent = "";
    this.capped =
      topo.nodes.length > MAX_NODES || topo.edges.length > MAX_EDGES;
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

    if (!TopologyScene.webgl2Available()) {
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
      this.three = await TopologyScene.loadThree();
    } catch (err) {
      this.disposeScene();
      note.appendChild(el("span", "muted", (err as Error).message));
      return;
    }
    if (this.disposed) return;

    this.buildScene(topo);
    this.draw();
  }

  private buildScene(topo: Topology): void {
    const THREE = this.three as unknown as ThreeApi;

    this.disposeScene();

    const scene = new THREE.Scene();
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

    // Node placement: deterministic ring layout (no physics, no jitter).
    const nodes = topo.nodes.slice(0, MAX_NODES);
    this.nodeCount = nodes.length;
    this.edgeCount = 0;
    const positions = new Map<string, [number, number, number]>();
    const ring = (i: number, count: number, level: number): [number, number, number] => {
      const angle = (i / Math.max(1, count)) * Math.PI * 2;
      const r = 3 + level * 3.2;
      return [Math.cos(angle) * r, level * 2.4 - 2.4, Math.sin(angle) * r];
    };
    const meshes: unknown[] = [];
    const geoms: Array<{ dispose: () => void }> = [];
    const mats: Array<{ dispose: () => void }> = [];
    nodes.forEach((node, i) => {
      const known = KIND_COLORS[node.kind];
      const color = new THREE.Color(known ?? MODEL_COLOR);
      let geometry: Disposable;
      if (node.kind === "host") geometry = new THREE.BoxGeometry(1.6, 1.6, 1.6);
      else if (node.kind === "engine") geometry = new THREE.ConeGeometry(0.8, 1.5, 24);
      else geometry = new THREE.SphereGeometry(0.55, 24, 18);
      const material = new THREE.MeshBasicMaterial({ color });
      const pos = ring(i, nodes.length, i % 3);
      const mesh = new THREE.Mesh(geometry, material);
      mesh.position.set(pos[0], pos[1], pos[2]);
      positions.set(node.id, pos);
      scene.add(mesh);
      meshes.push(mesh);
      geoms.push(geometry);
      mats.push(material);
    });

    const edges = topo.edges.slice(0, MAX_EDGES);
    this.edgeCount = edges.length;
    if (edges.length > 0) {
      const pts: unknown[] = [];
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
        scene.add(lines);
        geoms.push(lg);
        mats.push(lm);
      }
    }

    this.scene = scene;
    this.camera = camera;
    this.renderer = renderer;
    this.track(geoms, mats);
    this.bindPointer();
  }

  private disposables: {
    geoms: Disposable[];
    mats: Disposable[];
  } = { geoms: [], mats: [] };

  private track(geoms: Disposable[], mats: Disposable[]): void {
    this.disposables = { geoms, mats };
  }

  /** Camera from the spherical orbit + one paint. On demand only. */
  draw(): void {
    if (!this.renderer || !this.scene || !this.camera || this.disposed) return;
    const sinPhi = Math.sin(this.phi);
    const THREE = this.three as unknown as ThreeApi;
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
  scheduleDraw(): void {
    if (this.frame || this.disposed) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.draw();
    });
  }

  private bindPointer(): void {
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
      this.theta += dx * 0.008;
      this.phi = Math.min(Math.PI - 0.2, Math.max(0.2, this.phi - dy * 0.008));
      this.scheduleDraw();
    });
    const end = (): void => {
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
  resize(): void {
    if (!this.renderer || !this.camera || this.disposed) return;
    const width = Math.max(1, this.host.clientWidth);
    const height = Math.max(1, this.host.clientHeight);
    this.camera.aspect = width / height;
    this.camera.updateProjectionMatrix();
    this.renderer.setSize(width, height);
    this.scheduleDraw();
  }

  private disposeScene(): void {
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
  dispose(): void {
    this.disposed = true;
    if (this.frame) cancelAnimationFrame(this.frame);
    this.frame = 0;
    this.disposeScene();
    this.host.textContent = "";
  }
}

/* ------------------------------------------------------------------ */
/* Textual equivalent — ALWAYS rendered (the canvas is never the only  */
/* presentation of system state; UI contract + blueprint §10).          */
/* ------------------------------------------------------------------ */

function renderTextual(topo: Topology, listHost: HTMLElement, metaHost: HTMLElement): void {
  metaHost.textContent = "";
  const bits: string[] = [];
  if (topo.generatedAt) bits.push("generated " + new Date(topo.generatedAt).toLocaleString());
  if (topo.source) bits.push("source: " + topo.source);
  bits.push(topo.nodes.length + " nodes, " + topo.edges.length + " relations");
  metaHost.appendChild(el("span", "muted small mono", bits.join(" · ")));

  listHost.textContent = "";
  const ul = el("ul", "studio-nodelist");
  for (const node of topo.nodes) {
    const li = el("li");
    const title = el("span", "studio-node-label", node.label);
    const kind = el("span", "mono muted", node.kind + (node.status ? " · " + node.status : ""));
    li.append(title, document.createTextNode(" "), kind);
    if (node.detail) li.appendChild(el("div", "muted small", node.detail));
    if (node.metrics) {
      const parts = Object.entries(node.metrics)
        .map(([k, v]) => k + ": " + v)
        .join(" · ");
      if (parts) li.appendChild(el("div", "muted small", parts));
    }
    ul.appendChild(li);
  }
  listHost.appendChild(ul);
  if (topo.edges.length > 0) {
    const eul = el("ul", "studio-nodelist");
    for (const edge of topo.edges) {
      eul.appendChild(el("li", "muted small", edge.from + " —" + edge.relation + "→ " + edge.to));
    }
    listHost.appendChild(eul);
  }
}

async function loadTopology(
  scene: TopologyScene | null,
  note: HTMLElement | null,
  listHost: HTMLElement | null,
  metaHost: HTMLElement | null
): Promise<void> {
  if (!note || !listHost || !metaHost) return;
  let parsed: Topology | null = null;
  let error = "";
  try {
    const res = await fetch("/api/studio/topology", { headers: { Accept: "application/json" } });
    const data: unknown = await res.json();
    if (typeof data === "object" && data !== null && (data as Record<string, unknown>).enabled === false) {
      const reason = (data as Record<string, unknown>).reason;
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
  renderTextual(parsed, listHost, metaHost);
  if (scene) await scene.render(parsed, note);
}

/* ------------------------------------------------------------------ */
/* Boot: bind once; load on activation; bounded state poll; screen     */
/* changes re-render the scene; leaving the tab disposes it.           */
/* ------------------------------------------------------------------ */

let bound = false;
let stateTimer = 0;
let scene: TopologyScene | null = null;
let stageHost: HTMLElement | null = null;
let noteHost: HTMLElement | null = null;
let listHost: HTMLElement | null = null;
let metaHost: HTMLElement | null = null;
let stateHost: HTMLElement | null = null;

function stopStatePoll(): void {
  if (stateTimer) window.clearInterval(stateTimer);
  stateTimer = 0;
}

function boot(): void {
  if (bound) return;
  stageHost = document.getElementById("studio-stage");
  noteHost = document.getElementById("studio-note");
  listHost = document.getElementById("studio-textual");
  metaHost = document.getElementById("studio-meta");
  stateHost = document.getElementById("studio-state");
  if (!stageHost || !noteHost || !listHost || !metaHost) return;
  bound = true;

  const bindButton = (id: string, path: string): void => {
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
    const id = (ev as CustomEvent<{ id?: string }>).detail?.id;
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
    // The screen system re-reads the environment; the scene repaints
    // into the new box (and only if it is alive and on screen).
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
