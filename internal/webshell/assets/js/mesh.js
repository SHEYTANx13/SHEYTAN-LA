const MESH_PATH = "/api/mesh";
const POLL_MS = 15e3;
function parseMeshStatus(data) {
  if (typeof data !== "object" || data === null) return null;
  const d = data;
  if (typeof d.available !== "boolean") return null;
  const num = (v) => typeof v === "number" && Number.isFinite(v) ? v : 0;
  const optStr = (v) => typeof v === "string" && v.length > 0 ? v : void 0;
  let jobs;
  if (typeof d.jobs === "object" && d.jobs !== null) {
    const j = d.jobs;
    jobs = {
      pending: num(j.pending),
      leased: num(j.leased),
      running: num(j.running),
      committed: num(j.committed),
      failed: num(j.failed),
      canceled: num(j.canceled)
    };
  }
  let recent = null;
  if (Array.isArray(d.recent)) {
    recent = [];
    for (const raw of d.recent) {
      if (typeof raw !== "object" || raw === null) continue;
      const r = raw;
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
        updatedAt: typeof r.updatedAt === "string" ? r.updatedAt : ""
      });
    }
  }
  return {
    available: d.available,
    enabled: typeof d.enabled === "boolean" ? d.enabled : void 0,
    started: typeof d.started === "boolean" ? d.started : void 0,
    role: optStr(d.role),
    jobs,
    recent,
    note: optStr(d.note),
    reason: optStr(d.reason)
  };
}
function el(tag, cls, text) {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== void 0) node.textContent = text;
  return node;
}
function kv(host, key, value) {
  const row = el("div", "kv");
  const k = el("span", "k", key);
  const v = el("span", "v", value);
  v.classList.add("mono");
  row.append(k, v);
  host.appendChild(row);
}
function when(iso) {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
}
function lifecycleLine(st) {
  if (!st.available) return st.reason || "the mesh manager is unavailable on this runtime stack";
  if (!st.enabled) return "Mesh computing is OFF — disabled by the owner's configuration (default).";
  if (!st.started) return "Enabled but not started — nothing (listener, discovery, worker) exists yet.";
  return "Running — role: " + (st.role || "unknown") + ".";
}
function renderStatus(host, st) {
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
function renderJobs(host, st) {
  host.textContent = "";
  const j = st.jobs;
  if (!st.available || !j) {
    host.appendChild(el("span", "muted", "No job ledger — mesh is not running."));
    return;
  }
  const rows = [
    ["Pending", j.pending],
    ["Leased", j.leased],
    ["Running", j.running],
    ["Committed", j.committed],
    ["Failed", j.failed],
    ["Canceled", j.canceled]
  ];
  for (const [key, value] of rows) kv(host, key, String(value));
}
function renderRecent(host, st) {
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
      when(job.updatedAt)
    ];
    for (const cell of cells) {
      const td = el("td", void 0, cell);
      if (cell === short || cell === job.type || cell === job.state) td.classList.add("mono");
      tr.appendChild(td);
    }
    tbody.appendChild(tr);
  }
  table.append(thead, tbody);
  host.appendChild(table);
}
async function loadMesh(hosts2, quiet) {
  let parsed = null;
  try {
    const res = await fetch(MESH_PATH, { headers: { Accept: "application/json" } });
    const data = await res.json();
    if (!res.ok) throw new Error(String(res.status));
    parsed = parseMeshStatus(data);
  } catch {
    parsed = null;
  }
  if (!parsed) {
    hosts2.status.textContent = "";
    hosts2.jobs.textContent = "";
    hosts2.recent.textContent = "";
    hosts2.status.appendChild(
      el("span", "muted", quiet ? "mesh state unavailable" : "mesh state unavailable — the core refused or the answer was malformed")
    );
    return;
  }
  renderStatus(hosts2.status, parsed);
  renderJobs(hosts2.jobs, parsed);
  renderRecent(hosts2.recent, parsed);
}
function hosts() {
  const status = document.getElementById("mesh-status");
  const jobs = document.getElementById("mesh-jobs");
  const recent = document.getElementById("mesh-recent");
  if (!status || !jobs || !recent) return null;
  return { status, jobs, recent };
}
let bound = false;
let timer = 0;
let active = false;
function stopPoll() {
  if (timer) window.clearInterval(timer);
  timer = 0;
  active = false;
}
function startPoll(h) {
  if (timer) return;
  active = true;
  timer = window.setInterval(() => {
    if (!active || document.hidden) return;
    void loadMesh(h, true);
  }, POLL_MS);
}
function boot() {
  if (bound) return;
  const h = hosts();
  if (!h) return;
  bound = true;
  const refresh = document.getElementById("mesh-refresh");
  refresh?.addEventListener("click", () => {
    void loadMesh(h, false);
  });
  document.addEventListener("sheytan:view", (ev) => {
    const id = ev.detail?.id;
    if (id === "mesh") {
      void loadMesh(h, true);
      startPoll(h);
    } else {
      stopPoll();
    }
  });
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && active) void loadMesh(h, true);
  });
}
if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", boot, { once: true });
} else {
  boot();
}
export {
  parseMeshStatus
};
