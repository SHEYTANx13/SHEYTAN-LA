// SHEYTAN-LA adaptive web shell — TypeScript source layer (UI-LA-01 §07).
//
// mesh.ts — the Mesh Computing workspace controller (run 46342626805 UI
// update). Renders the READ-ONLY mesh state the core publishes on
// /api/mesh (internal/api/mesh.go over internal/mesh's sanitized
// projections). This module owns presentation ONLY: it never starts,
// stops, configures or dispatches mesh work — the owner's enable flag
// and the coordinator's allowlist/privacy gates stay in Go.
//
// Data discipline (the UI contract):
//   - every value enters the DOM via textContent — API data can never
//     inject markup;
//   - the DTO is validated at the boundary (parseMeshStatus) before any
//     render; a malformed answer degrades to an honest inline message,
//     never a fake panel;
//   - the poll is bounded and lifecycle-aware: one timer at 15 s, active
//     only while the Mesh tab is the active view AND the document is
//     visible; leaving the tab or hiding the window stops it.

export interface MeshJobsSummary {
  pending: number;
  leased: number;
  running: number;
  committed: number;
  failed: number;
  canceled: number;
}

export interface MeshJobSummary {
  id: string;
  type: string;
  state: string;
  attempts: number;
  epoch: number;
  failureCode?: string | undefined;
  createdAt: string;
  updatedAt: string;
}

/** The /api/mesh payload (internal/api/mesh.go) — validated on arrival. */
export interface MeshStatus {
  available: boolean;
  enabled?: boolean | undefined;
  started?: boolean | undefined;
  role?: string | undefined;
  jobs?: MeshJobsSummary | undefined;
  recent?: MeshJobSummary[] | null | undefined;
  note?: string | undefined;
  reason?: string | undefined;
}

const MESH_PATH = "/api/mesh";
const POLL_MS = 15000;

/** Boundary validation: unknown data becomes null, never a fake panel. */
export function parseMeshStatus(data: unknown): MeshStatus | null {
  if (typeof data !== "object" || data === null) return null;
  const d = data as Record<string, unknown>;
  if (typeof d.available !== "boolean") return null;
  const num = (v: unknown): number => (typeof v === "number" && Number.isFinite(v) ? v : 0);
  const optStr = (v: unknown): string | undefined =>
    typeof v === "string" && v.length > 0 ? v : undefined;
  let jobs: MeshJobsSummary | undefined;
  if (typeof d.jobs === "object" && d.jobs !== null) {
    const j = d.jobs as Record<string, unknown>;
    jobs = {
      pending: num(j.pending),
      leased: num(j.leased),
      running: num(j.running),
      committed: num(j.committed),
      failed: num(j.failed),
      canceled: num(j.canceled),
    };
  }
  let recent: MeshJobSummary[] | null = null;
  if (Array.isArray(d.recent)) {
    recent = [];
    for (const raw of d.recent) {
      if (typeof raw !== "object" || raw === null) continue;
      const r = raw as Record<string, unknown>;
      const id = optStr(r.id);
      const type = optStr(r.type);
      const state = optStr(r.state);
      if (!id || !type || !state) continue;
      recent.push({
        id,
        type,
        state,
        attempts: num(r.attempts),
        epoch: num(r.epoch),
        failureCode: optStr(r.failureCode),
        createdAt: typeof r.createdAt === "string" ? r.createdAt : "",
        updatedAt: typeof r.updatedAt === "string" ? r.updatedAt : "",
      });
    }
  }
  return {
    available: d.available,
    enabled: typeof d.enabled === "boolean" ? d.enabled : undefined,
    started: typeof d.started === "boolean" ? d.started : undefined,
    role: optStr(d.role),
    jobs,
    recent,
    note: optStr(d.note),
    reason: optStr(d.reason),
  };
}

function el(tag: string, cls?: string, text?: string): HTMLElement {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== undefined) node.textContent = text;
  return node;
}

/* Key/value rows reuse the shell's existing .kv contract (css/views.css)
   — the migrated modules never invent a second presentation language. */
function kv(host: HTMLElement, key: string, value: string): void {
  const row = el("div", "kv");
  const k = el("span", "k", key);
  const v = el("span", "v", value);
  v.classList.add("mono");
  row.append(k, v);
  host.appendChild(row);
}

function when(iso: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
}

/** The lifecycle sentence the tab leads with — honest in every state. */
function lifecycleLine(st: MeshStatus): string {
  if (!st.available) return st.reason || "the mesh manager is unavailable on this runtime stack";
  if (!st.enabled) return "Mesh computing is OFF — disabled by the owner's configuration (default).";
  if (!st.started) return "Enabled but not started — nothing (listener, discovery, worker) exists yet.";
  return "Running — role: " + (st.role || "unknown") + ".";
}

function renderStatus(host: HTMLElement, st: MeshStatus): void {
  host.textContent = "";
  kv(host, "State", lifecycleLine(st));
  if (st.available) {
    kv(host, "Enabled", st.enabled ? "yes" : "no");
    kv(host, "Started", st.started ? "yes" : "no");
    kv(host, "Role", st.role || "—");
  }
  if (st.note) {
    const note = el("p", "muted small", st.note);
    host.appendChild(note);
  }
}

function renderJobs(host: HTMLElement, st: MeshStatus): void {
  host.textContent = "";
  const j = st.jobs;
  if (!st.available || !j) {
    host.appendChild(el("span", "muted", "No job ledger — mesh is not running."));
    return;
  }
  const rows: Array<[string, number]> = [
    ["Pending", j.pending],
    ["Leased", j.leased],
    ["Running", j.running],
    ["Committed", j.committed],
    ["Failed", j.failed],
    ["Canceled", j.canceled],
  ];
  for (const [key, value] of rows) kv(host, key, String(value));
}

function renderRecent(host: HTMLElement, st: MeshStatus): void {
  host.textContent = "";
  const list = st.available ? st.recent ?? [] : [];
  if (list.length === 0) {
    host.appendChild(
      el("span", "muted", "No mesh jobs recorded. Jobs appear here when the coordinator dispatches AI-inference work.")
    );
    return;
  }
  const table = el("table", "mesh-table");
  const thead = el("thead");
  const headRow = el("tr");
  for (const label of ["Job", "Type", "State", "Attempts", "Epoch", "Updated"]) {
    const th = document.createElement("th");
    th.scope = "col";
    th.textContent = label;
    headRow.appendChild(th);
  }
  thead.appendChild(headRow);
  const tbody = el("tbody");
  for (const job of list) {
    const tr = el("tr");
    const short = job.id.length > 12 ? job.id.slice(0, 12) + "…" : job.id;
    const cells = [
      short,
      job.type,
      job.state + (job.failureCode ? " (" + job.failureCode + ")" : ""),
      String(job.attempts),
      String(job.epoch),
      when(job.updatedAt),
    ];
    for (const cell of cells) {
      const td = el("td", undefined, cell);
      if (cell === short || cell === job.type || cell === job.state) td.classList.add("mono");
      tr.appendChild(td);
    }
    tbody.appendChild(tr);
  }
  table.append(thead, tbody);
  host.appendChild(table);
}

async function loadMesh(hosts: MeshHosts, quiet: boolean): Promise<void> {
  let parsed: MeshStatus | null = null;
  try {
    const res = await fetch(MESH_PATH, { headers: { Accept: "application/json" } });
    const data: unknown = await res.json();
    if (!res.ok) throw new Error(String(res.status));
    parsed = parseMeshStatus(data);
  } catch {
    parsed = null;
  }
  if (!parsed) {
    hosts.status.textContent = "";
    hosts.jobs.textContent = "";
    hosts.recent.textContent = "";
    hosts.status.appendChild(
      el("span", "muted", quiet ? "mesh state unavailable" : "mesh state unavailable — the core refused or the answer was malformed")
    );
    return;
  }
  renderStatus(hosts.status, parsed);
  renderJobs(hosts.jobs, parsed);
  renderRecent(hosts.recent, parsed);
}

interface MeshHosts {
  status: HTMLElement;
  jobs: HTMLElement;
  recent: HTMLElement;
}

function hosts(): MeshHosts | null {
  const status = document.getElementById("mesh-status");
  const jobs = document.getElementById("mesh-jobs");
  const recent = document.getElementById("mesh-recent");
  if (!status || !jobs || !recent) return null;
  return { status, jobs, recent };
}

// Boot: bind once (the shell may boot the module exactly once per page),
// then load on view activation + a bounded, visibility-aware poll.
let bound = false;
let timer = 0;
let active = false;

function stopPoll(): void {
  if (timer) window.clearInterval(timer);
  timer = 0;
  active = false;
}

function startPoll(h: MeshHosts): void {
  if (timer) return;
  active = true;
  timer = window.setInterval(() => {
    if (!active || document.hidden) return;
    void loadMesh(h, true);
  }, POLL_MS);
}

function boot(): void {
  if (bound) return;
  const h = hosts();
  if (!h) return;
  bound = true;

  const refresh = document.getElementById("mesh-refresh");
  refresh?.addEventListener("click", () => {
    void loadMesh(h, false);
  });

  document.addEventListener("sheytan:view", (ev) => {
    const id = (ev as CustomEvent<{ id?: string }>).detail?.id;
    if (id === "mesh") {
      void loadMesh(h, true);
      startPoll(h);
    } else {
      stopPoll();
    }
  });

  document.addEventListener("visibilitychange", () => {
    // Hidden: the poll skips silently; visible + active: refresh once so
    // the panel never shows stale data after a long background period.
    if (!document.hidden && active) void loadMesh(h, true);
  });
}

if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", boot, { once: true });
} else {
  boot();
}
