/* SHEYTAN-LA adaptive web shell — the application layer.
   Every view renders REAL core data served on the same origin; nothing
   here is decorative. The core is the one authority: this script only
   reads what the core publishes and calls the core's documented routes. */

"use strict";

/* ------------------------------------------------------------------ */
/* The ONE workspace registry: ids, order and grouping shared with the */
/* Go registry in webshell.go — the contract test pins the two sides.   */
/* ------------------------------------------------------------------ */

const ICONS = {
  /* 2026-11-29 (icon polish, operator direction): every glyph redrawn on
     one consistent 24-grid — rounded joins, round caps, 1.6 stroke. The
     models icon previously carried zero-length `v0` segments (degenerate,
     drew nothing); the command palette misused the tools glyph and the
     nav toggle misused the logs glyph — both now have their own mark. */
  chat: "M4 6a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H10l-4.4 3.5c-.5.4-1.2 0-1.2-.6L4.4 16H4V6z",
  agent: "M12 3l2.2 4.9L19 9l-4.8 1.1L12 15l-2.2-4.9L5 9l4.8-1.1L12 3zm6 10l1.2 2.4L22 16l-2.8.6L18 19l-1.2-2.4L14 16l2.8-.6L18 13zM5 14l.9 1.8L8 16l-2.1.4L5 18l-.9-1.6L2 16l2.1-.2L5 14z",
  workspace: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7zm2 4v6h14v-6H5z",
  lab: "M9 3h6v5l4 9a2 2 0 0 1-1.8 3H6.8A2 2 0 0 1 5 17l4-9V3zm2 2v3.6L9.1 13h5.8L13 8.6V5h-2z",
  automation: "M4 6h16v3H4V6zm0 5h10v3H4v-3zm0 5h16v3H4v-3zm13-8l3 1.5L17 11V8z",
  system: "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm-1 5h2v6h-2V7zm0 8h2v2h-2v-2z",
  /* Run 46342626805 UI update: Mesh Computing — three mesh nodes joined
     by links, on the same 24-grid, stroke-only like every glyph. */
  mesh: "M12 3.2a1.8 1.8 0 1 0 0 3.6 1.8 1.8 0 0 0 0-3.6zm-6.5 12a1.8 1.8 0 1 0 0 3.6 1.8 1.8 0 0 0 0-3.6zm13 0a1.8 1.8 0 1 0 0 3.6 1.8 1.8 0 0 0 0-3.6zM10.9 6.9L6.7 15.2M13.1 6.9l4.2 8.3M7.4 17h9.2",
  settings: "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8zm9 4l-2.1-.5-.6-1.5 1.1-1.8-1.6-1.6-1.8 1.1-1.5-.6L14 5h-2.3l-.5 2.1-1.5.6L7.9 6.6 6.3 8.2l1.1 1.8-.6 1.5L5 12v2.3l2.1.5.6 1.5-1.1 1.8 1.6 1.6 1.8-1.1 1.5.6.5 2.1H14l.5-2.1 1.5-.6 1.8 1.1 1.6-1.6-1.1-1.8.6-1.5L21 14v-2z",
  studio: "M12 2l9 5v10l-9 5-9-5V7l9-5zm0 2.3L5 8v8l7 3.9 7-3.9V8l-7-3.7z",
  engines: "M7 4h10v3h3v10h-3v3H7v-3H4V7h3V4zm2 2v3H6v6h3v3h6v-3h3V9h-3V6H9z",
  history: "M13 3a9 9 0 1 1-8.5 12h2.2A7 7 0 1 0 13 5v3H8l5 5 5-5h-3V3h-2zm-2 7v6h-2v-6h2z",
  models: "M12 3l8 4.4-8 4.4-8-4.4L12 3zm-8 8.8l8 4.4 8-4.4M4 16.2l8 4.4 8-4.4",
  tools: "M21 7l-4-4-2 2 4 4 2-2zM11 9l2 2-7 7-2 1 1-2 7-7zM3 21h8v-1H3v1z",
  logs: "M5 3h14v18H5V3zm2 2v2h10V5H7zm0 4v2h10V9H7zm0 4v2h6v-2H7z",
  assetforge: "M12 21 L6.7 4.7 L20.6 14.8 L3.4 14.8 L17.3 4.7 Z",
  blueprint: "M6 3h12v18H6V3zm2 4h8m-8 4h8m-8 4h5",
  palette: "M5 5h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zm3 4l-2 3 2 3m8-6l2 3-2 3m-4-7v1m0 4v1",
  menu: "M4 7h16M4 12h16M4 17h16",
  attach: "M8.1 12.4l6-6a3.2 3.2 0 0 1 4.5 4.5l-7.8 7.8a4.8 4.8 0 0 1-6.8-6.8l7.1-7.1"
};

const REGISTRY = [
  { group: "primary", id: "chat", title: "Chat", key: "1" },
  { group: "primary", id: "agent", title: "Agent", key: "2" },
  { group: "primary", id: "workspace", title: "Workspace", key: "3" },
  { group: "primary", id: "lab", title: "Coding Lab", key: "4" },
  { group: "primary", id: "automation", title: "Automation", key: "5" },
  { group: "primary", id: "system", title: "System", key: "6" },
  /* Run 46342626805 UI update: Mesh Computing joins the primary IA (the
     Go registry in webshell.go pins the same order; the contract suite
     pins BOTH sides). Settings and Studio shift to 8/9; Engines keeps
     its rail slot and stays reachable via the palette. */
  { group: "primary", id: "mesh", title: "Mesh Computing", key: "7" },
  { group: "primary", id: "settings", title: "Settings", key: "8" },
  { group: "primary", id: "studio", title: "3D Studio", key: "9" },
  { group: "primary", id: "assetforge", title: "GUI Asset Creator", key: "" },
  { group: "primary", id: "engines", title: "Engines", key: "" },
  { group: "utility", id: "history", title: "History", key: "" },
  { group: "utility", id: "models", title: "Models", key: "" },
  { group: "utility", id: "tools", title: "My Tools", key: "" },
  { group: "utility", id: "blueprint", title: "Builder Blueprint", key: "" },
  { group: "utility", id: "logs", title: "Logs", key: "" }
];

/* The long-running download progress route (internal/downloader). */
const UpdateCheckPath = "/api/engine/update/check";

/* ------------------------------------------------------------------ */
/* Small DOM + formatting helpers.                                     */
/* ------------------------------------------------------------------ */

const $ = (sel) => document.querySelector(sel);

function el(tag, cls, text) {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== undefined) node.textContent = text;
  return node;
}

function icon(name) {
  const holder = document.createElement("span");
  /* innerHTML is CSP-safe here: the markup carries no script content, and
     the HTML parser routes <svg> into SVG foreign content automatically. */
  holder.innerHTML =
    '<svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor"' +
    ' stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="' +
    (ICONS[name] || ICONS.system) +
    '"></path></svg>';
  /* 2026-11-29 (run 46245169979 — THE reported "desktop UI is still
     broken"): the svg used to carry INLINE width/height:100%, which
     overrides every per-context CSS rule (.rail-item svg 18px, .iconbtn
     svg 20px, .brand-mark svg). Inside containers with an indefinite
     width — every rail item, every icon button — the replaced element
     then resolves to its default object size (300×150): rail icons
     rendered ~200px wide and pushed their labels out of the 220px rail,
     and the topbar palette button measured 612px. Sizes belong to the
     cascade; the SVG itself declares none. */
  return holder.firstChild;
}

function humanBytes(n) {
  if (!Number.isFinite(n) || n < 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let v = n;
  let u = 0;
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024;
    u += 1;
  }
  const digits = v >= 100 || u === 0 ? 0 : v >= 10 ? 1 : 2;
  return v.toFixed(digits) + " " + units[u];
}

/* Binary byte units (B/KiB/MiB/GiB) for capacity and occupancy facts —
   the cache statistics presentation (run 46937940834 work order §7). */
function humanBytesBin(n) {
  if (!Number.isFinite(n) || n < 0) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let v = n;
  let u = 0;
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024;
    u += 1;
  }
  const digits = v >= 100 || u === 0 ? 0 : v >= 10 ? 1 : 2;
  return v.toFixed(digits) + " " + units[u];
}

function when(t) {
  if (!t) return "";
  const d = new Date(t);
  if (Number.isNaN(d.getTime())) return String(t);
  return d.toLocaleString();
}

/* ------------------------------------------------------------------ */
/* Notifications: bounded toasts.                                      */
/* ------------------------------------------------------------------ */

const notes = [];
const MAX_NOTES = 5;

function notify(kind, text) {
  const host = $("#notifications");
  if (!host) return;
  while (notes.length >= MAX_NOTES) {
    const dropped = notes.shift();
    dropped.remove();
  }
  const t = el("div", "toast " + kind);
  const body = el("span", "grow", text);
  const close = el("button", "close");
  close.type = "button";
  close.textContent = "\u00d7";
  close.setAttribute("aria-label", "Dismiss");
  close.addEventListener("click", () => {
    const i = notes.indexOf(t);
    if (i >= 0) notes.splice(i, 1);
    t.remove();
  });
  t.append(body, close);
  notes.push(t);
  host.appendChild(t);
  window.setTimeout(() => close.click(), 8000);
}

/* ------------------------------------------------------------------ */
/* Appearance: the operator owns type and icon density. Text size and  */
/* icon size scale independently (0.85–1.5), persist in localStorage   */
/* and drive the --font-scale / --icon-scale tokens the whole cascade  */
/* consumes (css/tokens.css). Hit targets and spacing stay fixed so    */
/* shrinking never breaks the touch floors.                            */
/* ------------------------------------------------------------------ */

const FONT_SCALE_KEY = "sheytan.ui.fontScale";
const ICON_SCALE_KEY = "sheytan.ui.iconScale";
const FONT_SCALE_MIN = 0.85, FONT_SCALE_MAX = 1.5, FONT_SCALE_STEP = 0.05;
const ICON_SCALE_MIN = 0.85, ICON_SCALE_MAX = 1.5, ICON_SCALE_STEP = 0.1;

function storageGet(key) {
  try { return window.localStorage.getItem(key); } catch (err) { return null; }
}

function storageSet(key, value) {
  try { window.localStorage.setItem(key, value); } catch (err) { /* private mode: session-only */ }
}

function storageDel(key) {
  try { window.localStorage.removeItem(key); } catch (err) { /* no-op */ }
}

function clampScale(value, lo, hi) {
  const n = Number(value);
  if (!Number.isFinite(n)) return 1;
  return Math.min(hi, Math.max(lo, Math.round(n * 100) / 100));
}

function applyAppearance() {
  const font = clampScale(storageGet(FONT_SCALE_KEY) || 1, FONT_SCALE_MIN, FONT_SCALE_MAX);
  const icon = clampScale(storageGet(ICON_SCALE_KEY) || 1, ICON_SCALE_MIN, ICON_SCALE_MAX);
  document.documentElement.style.setProperty("--font-scale", String(font));
  document.documentElement.style.setProperty("--icon-scale", String(icon));
  const fl = $("#font-scale-label");
  if (fl) fl.textContent = Math.round(font * 100) + "%";
  const il = $("#icon-scale-label");
  if (il) il.textContent = Math.round(icon * 100) + "%";
}

function bumpScale(key, delta, lo, hi) {
  const next = clampScale(clampScale(storageGet(key) || 1, lo, hi) + delta, lo, hi);
  storageSet(key, String(next));
  applyAppearance();
}

function resetAppearance() {
  storageDel(FONT_SCALE_KEY);
  storageDel(ICON_SCALE_KEY);
  applyAppearance();
  notify("ok", "text and icon sizes restored to the defaults");
}

function setupAppearance() {
  applyAppearance();
  bindOnce("#font-inc", () => bumpScale(FONT_SCALE_KEY, FONT_SCALE_STEP, FONT_SCALE_MIN, FONT_SCALE_MAX));
  bindOnce("#font-dec", () => bumpScale(FONT_SCALE_KEY, -FONT_SCALE_STEP, FONT_SCALE_MIN, FONT_SCALE_MAX));
  bindOnce("#icon-inc", () => bumpScale(ICON_SCALE_KEY, ICON_SCALE_STEP, ICON_SCALE_MIN, ICON_SCALE_MAX));
  bindOnce("#icon-dec", () => bumpScale(ICON_SCALE_KEY, -ICON_SCALE_STEP, ICON_SCALE_MIN, ICON_SCALE_MAX));
  bindOnce("#appearance-reset", resetAppearance);
  bindOnce("#topbar-font-inc", () => bumpScale(FONT_SCALE_KEY, FONT_SCALE_STEP, FONT_SCALE_MIN, FONT_SCALE_MAX));
  bindOnce("#topbar-font-dec", () => bumpScale(FONT_SCALE_KEY, -FONT_SCALE_STEP, FONT_SCALE_MIN, FONT_SCALE_MAX));
}

/* ------------------------------------------------------------------ */
/* API layer: same-origin JSON. Errors surface as notifications.       */
/* ------------------------------------------------------------------ */

async function api(path, options) {
  const opts = Object.assign({ headers: { "Accept": "application/json" } }, options);
  if (opts.body && typeof opts.body !== "string") {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(opts.body);
  }
  /* quiet: true — background pollers (sessions, health, models, download
     progress…) never toast. A poll failure repeats every few seconds and
     a dead core used to bury the operator under identical toasts; user-
     initiated actions keep the loud answer. */
  const quiet = !!opts.quiet;
  let res;
  try {
    res = await fetch(path, opts);
  } catch (err) {
    if (!quiet) notify("danger", "core unreachable: " + err.message);
    throw err;
  }
  const text = await res.text();
  let data = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch (err) {
    data = { raw: text };
  }
  if (!res.ok) {
    const why = data && (data.error || data.message) ? String(data.error || data.message) : res.status + " " + res.statusText;
    if (!quiet) notify("danger", path + " refused: " + why);
    const e = new Error(why);
    e.status = res.status;
    throw e;
  }
  return data;
}

/* Defensive key/value rendering for endpoints whose shape may grow.
   Structured values are NEVER dumped as inline raw JSON into the ordinary
   view (run 46937940834 work order §7): each one collapses into a
   developer-only <details> disclosure carrying the pretty-printed JSON —
   every fact stays reachable, nothing technical clutters the surface. */
function renderKV(host, data, skipKeys) {
  host.textContent = "";
  const skip = new Set(skipKeys || []);
  if (data === null || data === undefined) {
    host.appendChild(el("span", "muted", "no data"));
    return;
  }
  if (typeof data !== "object") {
    host.appendChild(el("span", "v", String(data)));
    return;
  }
  for (const [k, v] of Object.entries(data)) {
    if (skip.has(k)) continue;
    if (v !== null && typeof v === "object") {
      const details = document.createElement("details");
      details.className = "raw-json";
      details.appendChild(el("summary", "k", k));
      const pre = document.createElement("pre");
      pre.className = "mono";
      pre.textContent = JSON.stringify(v, null, 2);
      details.appendChild(pre);
      host.appendChild(details);
      continue;
    }
    const row = el("div", "kv");
    row.appendChild(el("span", "k", k));
    row.appendChild(el("span", "v mono", String(v)));
    host.appendChild(row);
  }
}

/* Cache Statistics: the context-cache counters rendered as readable
   data rows with binary byte units and correct percentages (run
   46937940834 work order §7 — the raw {"entries":0,...} object is no
   longer acceptable UI). Missing or invalid fields degrade to an em
   dash; the card only renders when the core actually published the
   block. */
function renderCacheStats(host, stats) {
  if (!host || !stats || typeof stats !== "object" || Array.isArray(stats)) return false;
  const num = (v) => (Number.isFinite(Number(v)) ? Number(v).toLocaleString() : "—");
  const bytes = (v) => (Number.isFinite(Number(v)) && Number(v) >= 0 ? humanBytesBin(Number(v)) : "—");
  const pct = (ratio) => (Number.isFinite(ratio) ? Math.round(ratio * 100) + "%" : "—");
  const used = Number(stats.bytes);
  const cap = Number(stats.maxBytes);

  const card = el("div", "gpu-card cache-stats-card");
  card.appendChild(el("div", "gpu-name", "Cache statistics"));
  const put = (k, v) => {
    const row = el("div", "kv");
    row.appendChild(el("span", "k", k));
    row.appendChild(el("span", "v mono", v));
    card.appendChild(row);
  };
  put("Cache entries", num(stats.entries));
  put("Memory used", bytes(stats.bytes));
  put("Maximum capacity", bytes(stats.maxBytes));
  put("Cache utilization", cap > 0 && used >= 0 ? pct(used / cap) : "—");
  put("Cache hits", num(stats.hits));
  put("Cache misses", num(stats.misses));
  put("Evictions", num(stats.evictions));
  put("Insertions", num(stats.inserts));
  put("Coalesced requests", num(stats.coalesced));
  put("Oversized requests rejected", num(stats.oversizedRejected));
  put("Hit rate", pct(Number(stats.hitRatio)));
  host.appendChild(card);
  return true;
}

function badge(text, kind) {
  const b = el("span", "badge" + (kind ? " " + kind : ""), text);
  return b;
}

/* ------------------------------------------------------------------ */
/* Loading experience.                                                 */
/* Skeletons only fill a surface that has never rendered (first paint), */
/* so polling refreshes never flash. Every helper degrades to a no-op   */
/* when its host is absent.                                             */
/* ------------------------------------------------------------------ */

function skeleton(host, rows) {
  if (!host || host.childElementCount) return;
  for (let i = 0; i < (rows || 3); i++) {
    const li = el("li", "skeleton-row");
    li.appendChild(el("div", "skeleton skeleton-line"));
    li.appendChild(el("div", "skeleton skeleton-sub"));
    host.appendChild(li);
  }
}

async function withBusy(btn, fn) {
  if (btn) {
    btn.disabled = true;
    btn.setAttribute("aria-busy", "true");
  }
  try {
    return await fn();
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.removeAttribute("aria-busy");
    }
  }
}

/* The boot splash covers first paint while the core handshake settles. */
/* It is dismissed on the FIRST healthy core answer and by a safety      */
/* timeout, so a slow or absent core can never trap the operator behind  */
/* an overlay.                                                           */
function splashStage(text) {
  const stage = $("#boot-stage");
  if (stage) stage.textContent = text;
}

function dismissSplash() {
  const splash = $("#boot-splash");
  if (!splash || splash.dataset.done) return;
  splash.dataset.done = "1";
  splash.classList.add("splash-done");
  window.setTimeout(() => splash.remove(), 500);
}

/* ------------------------------------------------------------------ */
/* Core status dot + status bar.                                       */
/* ------------------------------------------------------------------ */

let healthTimer = null;

async function refreshHealth() {
  const dot = $("#core-dot");
  const label = $("#core-state");
  try {
    const h = await api("/api/health", { quiet: true });
    if (dot) dot.className = "status-dot ok";
    if (label) label.textContent = "core " + (h && h.status ? h.status : "ok");
    setStatusRight(h);
    splashStage("core ready — shell live");
    dismissSplash();
  } catch (err) {
    if (dot) dot.className = "status-dot bad";
    if (label) label.textContent = "core unreachable";
  }
}

function setStatusRight(h) {
  const right = $("#status-right");
  if (!right) return;
  if (h && h.version) right.textContent = "v" + h.version + (h.uptime ? " · up " + h.uptime : "");
}

function startHealth() {
  stopHealth();
  refreshHealth();
  healthTimer = window.setInterval(refreshHealth, 10000);
}

function stopHealth() {
  if (healthTimer !== null) {
    window.clearInterval(healthTimer);
    healthTimer = null;
  }
}

/* ------------------------------------------------------------------ */
/* Download-progress polling (engine update surface).                 */
/* Shared lifecycle contract: polling runs ONLY while visible and only */
/* while the surface is mounted.                                       */
/* ------------------------------------------------------------------ */

let dlTimer = null;
let dlPhase = "idle";

function renderDownload(d) {
  const bar = $("#dl-bar");
  const wrap = $("#dl-wrap");
  if (!bar || !wrap) return;
  const phase = d && d.phase ? String(d.phase) : "idle";
  const done = d && Number(d.bytesDone) || 0;
  const total = d && Number(d.bytesTotal) || 0;
  const speed = d && Number(d.bytesPerSec) || 0;
  const running = phase !== "idle" && phase !== "done" && phase !== "error";
  const pct = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;
  bar.style.width = pct + "%";
  wrap.setAttribute("aria-valuenow", String(pct));
  dlPhase = phase;
  const phaseEl = $("#dl-phase");
  const bytesEl = $("#dl-bytes");
  const speedEl = $("#dl-speed");
  const statusEl = $("#dl-status");
  if (phaseEl) phaseEl.textContent = phase;
  if (bytesEl) bytesEl.textContent = humanBytes(done) + " / " + humanBytes(total);
  if (speedEl) speedEl.textContent = humanBytes(speed) + "/s";
  if (statusEl) {
    statusEl.textContent = d && d.message ? d.message : running ? "downloading" : phase;
  }
  return running;
}

/* The download poll runs ONLY where it can change what the operator
   sees: the Engines surface, or while a download is actually in flight.
   The old behavior fetched /api/engine/update/check every 1.5 s from
   every surface for the whole session — background chatter the core
   answers forever (run 46245169979: speed and stability). */
function downloadPollNeeded() {
  return currentRoute() === "engines" || (dlPhase !== "idle" && dlPhase !== "done" && dlPhase !== "error");
}

async function pollDownload() {
  if (document.hidden || !downloadPollNeeded()) return;
  try {
    const d = await api(UpdateCheckPath, { quiet: true });
    renderDownload(d);
  } catch (err) {
    renderDownload(null);
  }
}

function startPolling() {
  if (dlTimer !== null) return;
  pollDownload();
  dlTimer = window.setInterval(pollDownload, 1500);
}

function stopPolling() {
  if (dlTimer !== null) {
    window.clearInterval(dlTimer);
    dlTimer = null;
  }
}

document.addEventListener("visibilitychange", () => {
  if (document.hidden) {
    stopPolling();
    stopHealth();
  } else {
    startPolling();
  }
});

/* ------------------------------------------------------------------ */
/* Module views — each loader reads REAL core routes.                  */
/* ------------------------------------------------------------------ */

const loaders = new Map();
const activeTimers = [];

function clearLoaders() {
  while (activeTimers.length) window.clearInterval(activeTimers.pop());
}

function every(ms, fn) {
  fn();
  activeTimers.push(window.setInterval(fn, ms));
}

/* --- chat ----------------------------------------------------------- */

let currentSession = "";

loaders.set("chat", () => {
  every(5000, loadSessions);
  refreshChatModelPicker();
});

/* --- attachments: staged by the core, sent with the message ---------- */

let pendingAttachments = [];

function renderAttachStrip() {
  const strip = $("#attach-strip");
  if (!strip) return;
  strip.textContent = "";
  strip.hidden = pendingAttachments.length === 0;
  for (const a of pendingAttachments) {
    const chip = el("span", "attach-chip");
    const name = el("span", "name", a.name || a.id);
    name.title = (a.name || a.id) + (a.kind ? " · " + a.kind : "");
    chip.appendChild(name);
    chip.appendChild(el("span", "size", a.size ? humanBytes(Number(a.size)) : ""));
    const rm = el("button", "remove", "\u00d7");
    rm.type = "button";
    rm.setAttribute("aria-label", "Remove attachment " + (a.name || a.id));
    rm.title = "Remove this attachment from the message";
    rm.addEventListener("click", () => withBusy(rm, async () => {
      await api("/api/attachments/" + encodeURIComponent(a.id), { method: "DELETE" });
      pendingAttachments = pendingAttachments.filter((x) => x.id !== a.id);
      renderAttachStrip();
    }));
    chip.appendChild(rm);
    strip.appendChild(chip);
  }
  const ctx = $("#composer-context");
  if (ctx) ctx.textContent = pendingAttachments.length
    ? pendingAttachments.length + " file(s) staged"
    : "";
}

/* Upload through the core's staging pipeline (validate → safe staging →
   inspect → chunk → cache → associate). Failed files come back with
   their exact refusal reason — the core owns every rejection. */
function setupAttach() {
  const btn = $("#attach-open");
  const input = $("#attach-input");
  if (!btn || !input) return;
  btn.appendChild(icon("attach"));
  btn.addEventListener("click", () => input.click());
  input.addEventListener("change", async () => {
    const files = Array.from(input.files || []);
    input.value = "";
    if (!files.length) return;
    const fd = new FormData();
    for (const f of files) fd.append("files", f, f.name);
    await withBusy(btn, async () => {
      try {
        const q = currentSession ? "?sessionId=" + encodeURIComponent(currentSession) : "";
        const res = await fetch("/api/attachments" + q, { method: "POST", body: fd });
        const text = await res.text();
        let data = null;
        try { data = text ? JSON.parse(text) : null; } catch (err) { data = null; }
        if (!res.ok) {
          throw new Error(data && (data.error || data.message) ? String(data.error || data.message) : res.status + " " + res.statusText);
        }
        const staged = data && Array.isArray(data.attachments) ? data.attachments : [];
        const failed = data && Array.isArray(data.failed) ? data.failed : [];
        pendingAttachments = pendingAttachments.concat(staged);
        renderAttachStrip();
        if (staged.length) notify("ok", staged.length + " file(s) staged — they send with your next message");
        for (const f of failed) notify("warn", (f.name || "a file") + " refused: " + (f.error || "unknown reason"));
      } catch (err) {
        notify("danger", "attach failed: " + String(err.message || err));
      }
    });
  });
}

/* --- run settings (the Playground-style right panel) ------------------ */

/* v1.11.5 (2026-12-09 work order §A): the per-request controls the core
   ACTUALLY supports — model (selection drives the engine chain), thinking
   depth (the reasoning-depth ladder with REAL numeric budgets), tool mode
   (the real tool policy) and net search (per-request authorization,
   server-enforced). Read at send time, sent with THIS message only; no
   decorative or invented controls. */
function setupRunSettings() {
  const toggle = $("#rs-toggle");
  const panel = $("#run-settings");
  if (!toggle || !panel) return;
  toggle.addEventListener("click", () => {
    const collapsed = panel.classList.toggle("rs-collapsed");
    toggle.setAttribute("aria-expanded", collapsed ? "false" : "true");
    toggle.textContent = collapsed ? "Expand" : "Collapse";
  });
}

function runSettingsForRun() {
  const out = {};
  const thinking = $("#rs-thinking");
  if (thinking && thinking.value) out.thinking = thinking.value;
  const toolMode = $("#rs-toolmode");
  if (toolMode && toolMode.value) out.toolMode = toolMode.value;
  const netSearch = $("#rs-netsearch");
  if (netSearch && netSearch.checked) out.netSearch = true;
  return out;
}

/* --- the composer's model picker -------------------------------------- */

let chatModelBound = false;

async function refreshChatModelPicker() {
  const sel = $("#chat-model");
  if (!sel) return;
  let current = "";
  try {
    const cfg = await api("/api/config", { quiet: true });
    current = cfg && cfg.llm && cfg.llm.model ? cfg.llm.model : "";
  } catch (err) { /* core down — the picker still fills when it returns */ }
  try {
    await fillModelSelect(sel, current);
  } catch (err) { /* models list unavailable */ }
  if (!chatModelBound) {
    chatModelBound = true;
    sel.addEventListener("change", () => withBusy(sel, async () => {
      if (!sel.value) {
        notify("warn", "'auto' keeps the core's current selection — pick a model to switch");
        await refreshChatModelPicker();
        return;
      }
      await selectModel(sel.value);
    }));
  }
}

async function fillModelSelect(sel, currentModel) {
  const data = await api("/api/models", { quiet: true });
  const models = Array.isArray(data && data.local) ? data.local : [];
  sel.textContent = "";
  const auto = el("option", null, "auto — keep current");
  auto.value = "";
  sel.appendChild(auto);
  for (const m of models.slice(0, 60)) {
    const o = el("option", null, m.name || m.id || "model");
    o.value = m.name || m.id || "";
    sel.appendChild(o);
  }
  sel.value = currentModel || "";
  if (sel.value !== (currentModel || "")) sel.value = "";
}

async function selectModel(name) {
  await api("/api/models/select", { method: "POST", body: { model: name } });
  notify("ok", "model selected: " + name + " — the core validates, configures, loads and verifies it");
}

/* copyMessageText copies the FULL intended message content (never the
   truncated display text) with a brief, accessible result notice. */
async function copyMessageText(text) {
  const value = typeof text === "string" ? text : String(text || "");
  if (!value) {
    notify("danger", "nothing to copy");
    return;
  }
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(value);
    } else {
      const ta = document.createElement("textarea");
      ta.value = value;
      ta.setAttribute("readonly", "");
      ta.style.position = "fixed";
      ta.style.opacity = "0";
      document.body.appendChild(ta);
      ta.select();
      const ok = document.execCommand("copy");
      ta.remove();
      if (!ok) throw new Error("clipboard unavailable");
    }
    notify("ok", "message copied");
  } catch (err) {
    notify("danger", "copy failed: " + err.message);
  }
}

/* appendChatMessage renders ONE message bubble with its copy action —
   the single renderer for transcript messages (persisted and optimistic).
   The copy action carries the COMPLETE content, so re-renders never
   hand it a truncated snapshot. */
function appendChatMessage(log, role, content, attachments) {
  const who = role === "user" ? "user" : "core";
  const div = el("div", "msg " + who);
  div.appendChild(el("span", "who", who));
  div.appendChild(el("span", null, content || ""));
  // v1.11.5: an attachment-only send renders as its staged file chips —
  // the transcript must show the turn even when no caption was typed.
  if (Array.isArray(attachments) && attachments.length) {
    const strip = el("div", "msg-attachments");
    for (const name of attachments) strip.appendChild(el("span", "msg-attachment-chip", name));
    div.appendChild(strip);
  }
  const copy = el("button", "msg-copy");
  copy.type = "button";
  copy.textContent = "Copy";
  copy.setAttribute("aria-label", "Copy this " + who + " message");
  copy.addEventListener("click", () => copyMessageText(content || ""));
  div.appendChild(copy);
  log.appendChild(div);
  return div;
}

/* --- AI instructions (work order §7, v1.11.4) ----------------------------- */
/* Per-conversation AI instructions: a plain, Google-AI-Studio-style
   editor for the system prompt that travels WITH the conversation
   (sessions.Context.systemPrompt — one GET, modify ONLY the systemPrompt
   field, one PUT; the core applies it with the next request). Instructions
   never render as chat messages, never leak between conversations, and a
   conversation without any stays untouched. For a brand-new conversation
   the panel holds the text locally and applies it the moment the first
   message creates the session. */
let instructionsActiveFor = ""; // session id the rendered state belongs to
let pendingInstructions = ""; // instructions waiting for the first message's session

function instructionsHosts() {
  return {
    toggle: $("#chat-instructions"),
    panel: $("#instructions-panel"),
    input: $("#instructions-input"),
    count: $("#instructions-count"),
    save: $("#instructions-save"),
    reset: $("#instructions-reset"),
  };
}

function renderInstructionsState(session) {
  const h = instructionsHosts();
  if (!h.toggle) return;
  const sid = session && session.id ? session.id : "";
  instructionsActiveFor = sid;
  pendingInstructions = "";
  const active = !!(session && session.context && session.context.systemPrompt);
  h.toggle.classList.toggle("accent-outline", active);
  h.toggle.textContent = active ? "Instructions ✓" : "Instructions";
  if (h.input && sid && h.input.getAttribute("data-for") !== sid) {
    h.input.value = session.context.systemPrompt || "";
    h.input.setAttribute("data-for", sid);
    updateInstructionsCount();
  }
}

function updateInstructionsCount() {
  const h = instructionsHosts();
  if (!h.input || !h.count) return;
  const len = h.input.value.length;
  const est = Math.ceil(len / 4); // rough token estimate, labelled as such
  h.count.textContent = len ? len + " chars · ~" + est + " tokens" : "";
}

async function saveInstructions() {
  const h = instructionsHosts();
  if (!h.input) return;
  const text = h.input.value.trim();
  let sid = currentSession;
  if (!sid) {
    pendingInstructions = text;
    updateInstructionsCount();
    notify("ok", text ? "instructions saved — they apply to the conversation your next message starts" : "no instructions — the next conversation starts plain");
    return;
  }
  try {
    // GET-modify-PUT of ONLY the systemPrompt field: the context PUT
    // replaces the whole context object, so the other fields are read
    // from the live session and carried through untouched.
    const s = await api("/api/sessions/" + encodeURIComponent(sid));
    const ctx = Object.assign({}, s && s.context ? s.context : {}, { systemPrompt: text });
    await api("/api/sessions/" + encodeURIComponent(sid), { method: "PUT", body: { context: ctx } });
    h.input.setAttribute("data-for", sid);
    renderInstructionsState({ id: sid, context: ctx });
    notify("ok", text ? "AI instructions saved — applied from the next message" : "AI instructions cleared");
  } catch (err) {
    notify("danger", "instructions save failed: " + err.message);
  }
}

function setupInstructionsPanel() {
  const h = instructionsHosts();
  if (!h.toggle || !h.panel) return;
  h.toggle.addEventListener("click", () => {
    const openNow = h.panel.hidden;
    h.panel.hidden = !openNow;
    h.toggle.setAttribute("aria-expanded", openNow ? "true" : "false");
    if (openNow) {
      if (!currentSession) {
        if (h.input && h.input.getAttribute("data-for") !== "__new__") {
          h.input.value = pendingInstructions;
          h.input.setAttribute("data-for", "__new__");
        }
      }
      if (h.input) h.input.focus();
      updateInstructionsCount();
    }
  });
  if (h.input) {
    h.input.addEventListener("input", updateInstructionsCount);
  }
  if (h.save) h.save.addEventListener("click", saveInstructions);
  if (h.reset) {
    h.reset.addEventListener("click", () => {
      if (!h.input) return;
      h.input.value = "";
      updateInstructionsCount();
    });
  }
}

async function loadSessions() {
  const list = $("#chat-session-list");
  if (!list) return;
  skeleton(list, 4);
  const data = await api("/api/sessions", { quiet: true });
  const sessions = Array.isArray(data) ? data : data && data.sessions ? data.sessions : [];
  list.textContent = "";
  if (!sessions.length) {
    list.appendChild(el("li", "muted", "no sessions yet"));
    return;
  }
  for (const s of sessions) {
    const li = el("li");
    li.setAttribute("role", "button");
    li.setAttribute("tabindex", "0");
    const main = el("div", "grow");
    main.appendChild(el("div", null, s.title || s.id));
    main.appendChild(el("div", "sub", (s.model || "") + (s.updatedAt ? " · " + when(s.updatedAt) : "")));
    li.appendChild(main);
    if (s.id === currentSession) li.appendChild(badge("open", "accent"));
    const open = () => openSession(s.id);
    li.addEventListener("click", open);
    li.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        open();
      }
    });
    list.appendChild(li);
  }
}

async function openSession(id) {
  currentSession = id;
  closeChatSocket(); // a session switch must never leave a live run's frames writing into the old view
  hideChatStatus();
  const log = $("#chat-log");
  const titleEl = $("#chat-title");
  const badgeEl = $("#chat-session-badge");
  if (!log) return;
  try {
    const s = await api("/api/sessions/" + encodeURIComponent(id));
    if (titleEl) titleEl.textContent = s.title || id;
    if (badgeEl) {
      badgeEl.textContent = s.model || "";
      badgeEl.className = "badge accent";
    }
    log.textContent = "";
    const msgs = Array.isArray(s.messages) ? s.messages : [];
    if (!msgs.length) log.appendChild(el("span", "muted", "this session has no messages yet"));
    for (const m of msgs) appendChatMessage(log, m.role, m.content, m.attachments);
    renderInstructionsState(s);
    log.scrollTop = log.scrollHeight;
    loadSessions();
  } catch (err) {
    notify("danger", "session open failed: " + err.message);
  }
}

async function setupComposer() {
  const form = $("#composer");
  const input = $("#composer-input");
  const newBtn = $("#chat-new");
  if (!form || !input) return;
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const text = input.value.trim();
    // v1.11.5 (attachment workstream): an attachment-only send is a REAL
    // turn — empty text refuses only when no staged files ride along.
    // The core owns the same contract (message OR staged attachments OR
    // regenerate); the UI mirrors it so the paperclip flow never silently
    // discards the user's files.
    if (!text && pendingAttachments.length === 0) return;
    if (chatRunActive) {
      // One authoritative run per session (§6.A): a second submit while a
      // run is live would duplicate the message the backend then rejects.
      notify("ok", "a response is still running — stop or wait for it first");
      return;
    }
    input.value = "";
    try {
      if (!currentSession) {
        const created = await api("/api/sessions", { method: "POST", body: {} });
        currentSession = created && (created.id || created.ID) ? created.id : "";
        if (!currentSession) throw new Error("the core refused to create a session");
        // Instructions written before the first message ride the session
        // the moment it exists (§7: the new-conversation flow owns them).
        const pending = pendingInstructions;
        if (pending) {
          try {
            const ctx = { systemPrompt: pending };
            await api("/api/sessions/" + encodeURIComponent(currentSession), { method: "PUT", body: { context: ctx } });
            renderInstructionsState({ id: currentSession, context: ctx });
          } catch (insErr) { /* the message itself must not fail on this */ }
        }
      }
      const log = $("#chat-log");
      if (log) {
        appendChatMessage(log, "user", text, pendingAttachments.map((a) => a.name || a.id));
        log.scrollTop = log.scrollHeight;
      }
      const res = await api("/api/run", {
        method: "POST",
        body: {
          sessionId: currentSession,
          message: text,
          attachmentIds: pendingAttachments.map((a) => a.id),
          // v1.11.5: the Run settings panel rides THIS request only — the
          // core validates every value server-side; nothing is faked here.
          ...runSettingsForRun(),
        },
      });
      pendingAttachments = [];
      renderAttachStrip();
      if (res && res.sessionId) currentSession = res.sessionId;
      // Live status (§4): attach the ONE authoritative activity socket for
      // this conversation the moment the run is accepted. The 2s settle
      // poll below stays as the FALLBACK renderer for persisted messages
      // when WebSocket delivery is unavailable.
      const runId = res && (res.runId || res.runID) ? (res.runId || res.runID) : "";
      chatRunActive = true;
      showChatStatus("Preparing request…", { stoppable: true });
      openChatSocket(currentSession, runId);
      notify("ok", "run " + (res && res.runId ? res.runId : "") + " " + (res && res.state ? res.state : "accepted"));
      let polls = 0;
      const watch = window.setInterval(async () => {
        polls += 1;
        try {
          await openSessionQuiet(currentSession);
        } catch (err) { /* transient */ }
        if (polls >= 30) window.clearInterval(watch);
      }, 2000);
      activeTimers.push(watch);
    } catch (err) {
      notify("danger", "send failed: " + err.message);
    }
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      form.requestSubmit();
    }
  });
  const stopBtn = $("#chat-status-stop");
  if (stopBtn) {
    stopBtn.addEventListener("click", async () => {
      if (!currentSession) return;
      try {
        await api("/api/abort", { method: "POST", body: { sessionId: currentSession } });
        showChatStatus("Cancelling…", { error: false });
      } catch (err) {
        notify("danger", "cancel failed: " + err.message);
      }
    });
  }
  // v1.11.4 (work order §6.C): Pause/Resume — the REAL generation control
  // lives in the core (the orchestrator stops at safe boundaries; the
  // resumed run continues the SAME response through its durable
  // checkpoint). This surface only sends the request and renders the
  // authoritative phase the frames carry back.
  const pauseBtn = $("#chat-status-pause");
  if (pauseBtn) {
    pauseBtn.addEventListener("click", async () => {
      if (!currentSession || !chatRunId) return;
      if (pauseBtn.textContent === "Resume") {
        try {
          await api("/api/run/resume", {
            method: "POST",
            body: { sessionId: currentSession, runId: chatRunId, revision: chatPausedRevision },
          });
          showChatStatus("Resuming…", { stoppable: true });
        } catch (err) {
          notify("danger", "resume failed: " + err.message);
        }
        return;
      }
      try {
        const res = await api("/api/run/pause", {
          method: "POST",
          body: { sessionId: currentSession, runId: chatRunId },
        });
        if (res && typeof res.revision === "number") chatPausedRevision = res.revision;
        showChatStatus(CHAT_PHASE_LABEL.paused, { stoppable: true, resumable: true });
      } catch (err) {
        notify("danger", "pause failed: " + err.message);
      }
    });
  }
  setupInstructionsPanel();
  if (newBtn) {
    newBtn.addEventListener("click", async () => {
      try {
        const created = await api("/api/sessions", { method: "POST", body: {} });
        currentSession = created && created.id ? created.id : "";
        closeChatSocket(); // a new conversation owns a fresh socket lifecycle
        hideChatStatus();
        clearChatLiveBubbles();
        const log = $("#chat-log");
        if (log) log.textContent = "";
        const titleEl = $("#chat-title");
        if (titleEl) titleEl.textContent = "Conversation";
        const badgeEl = $("#chat-session-badge");
        if (badgeEl) badgeEl.textContent = "";
        const pendingNew = pendingInstructions;
        if (currentSession && pendingNew) {
          try {
            const ctxNew = { systemPrompt: pendingNew };
            await api("/api/sessions/" + encodeURIComponent(currentSession), { method: "PUT", body: { context: ctxNew } });
            renderInstructionsState({ id: currentSession, context: ctxNew });
          } catch (insErr) { renderInstructionsState({ id: currentSession, context: {} }); }
        } else {
          renderInstructionsState({ id: currentSession, context: {} });
        }
        notify("ok", "new session created");
        loadSessions();
      } catch (err) {
        notify("danger", "session create failed: " + err.message);
      }
    });
  }
}

async function openSessionQuiet(id) {
  if (!id) return;
  const s = await api("/api/sessions/" + encodeURIComponent(id));
  const log = $("#chat-log");
  if (!log) return;
  // Preserve the in-flight live bubbles (§4): the settle re-render must
  // not flicker away the streamed answer while the run is still active.
  const liveNodes = Array.from(log.querySelectorAll("[data-live]"));
  const msgs = Array.isArray(s.messages) ? s.messages : [];
  log.textContent = "";
  for (const m of msgs) appendChatMessage(log, m.role, m.content, m.attachments);
  for (const n of liveNodes) log.appendChild(n);
  log.scrollTop = log.scrollHeight;
}

/* --- live run status (run 46937940834 work order §4) ------------------- */
/* The authoritative lifecycle lives in the core (runstate.go): every run
   publishes phase + cumulative response/reasoning snapshots over the
   /ws/activity hub with a run_snapshot replay on attach. This surface
   RENDERS that truth — it never invents a state: an idle connection is
   reported as preparing/waiting, never "Thinking", until real
   generation activity arrives. Frames are attributed by runId so an
   older run's late events can never overwrite a newer conversation's
   status, and every socket/timer is closed on terminal + session switch
   (no leaked listeners, no indefinite spinner). */

let chatWS = null;
let chatRunId = "";
let chatElapsedTimer = null;
let chatStartedAtMs = 0;
/* v1.11.4 (work order §6.C): the chat-side pause/resume controls. The
   backend owns the real generation-control boundary (POST /api/run/pause,
   POST /api/run/resume with the CAS revision the frames carry) — this
   surface only RENDERS that truth: pausable is set while a live run is
   generating, and the paused revision rides every pause transition. */
let chatPausedRevision = 0;
/* v1.11.4 (work order §6.A): one authoritative run per session — while a
   run is live, a second submit is refused locally instead of duplicating
   the message the backend would reject anyway. */
let chatRunActive = false;
/* The tool-boundary truth helpers (2026-12-06 work order §4): the strip
   always renders the phase the backend is ACTUALLY in. A tool call runs
   INSIDE the current phase (runstate.go keeps it — the run keeps
   generating around tool calls), so tool_end must restore the phase the
   run actually returns to (Thinking or Generating), never claim one the
   backend did not report. Pause stays available through a tool activity
   window: the orchestrator honors the request at the next safe boundary
   ("Paused before the next tool call"), so hiding the control would
   deny the documented capability. */
let chatStatusLabel = "";
let chatPreToolLabel = "";

const CHAT_PHASE_LABEL = {
  preparing: "Preparing context…",
  waiting: "Waiting for the model…",
  thinking: "Thinking…",
  generating: "Generating…",
  pausing: "Pausing…",
  paused: "Paused — Resume to continue the same response",
  resuming: "Resuming…",
};

function chatStatusHosts() {
  return {
    strip: $("#chat-status"),
    text: $("#chat-status-text"),
    elapsed: $("#chat-status-elapsed"),
    stop: $("#chat-status-stop"),
    pause: $("#chat-status-pause"),
    log: $("#chat-log"),
  };
}

function showChatStatus(label, opts) {
  const o = opts || {};
  const h = chatStatusHosts();
  if (!h.strip || !h.text) return;
  h.strip.hidden = false;
  chatStatusLabel = label;
  h.strip.classList.toggle("chat-status-error", !!o.error);
  h.text.textContent = label;
  if (h.stop) h.stop.hidden = !o.stoppable;
  if (h.pause) {
    h.pause.hidden = !o.pausable && !o.resumable;
    h.pause.textContent = o.resumable ? "Resume" : "Pause";
    h.pause.setAttribute("aria-label", o.resumable ? "Resume the paused response" : "Pause the active response");
  }
  if (o.startedAtMs && Number.isFinite(o.startedAtMs)) {
    chatStartedAtMs = o.startedAtMs;
    if (!chatElapsedTimer) {
      const tick = () => {
        if (!chatStartedAtMs) return;
        const secs = Math.max(0, Math.floor((Date.now() - chatStartedAtMs) / 1000));
        if (h.elapsed) h.elapsed.textContent = secs >= 60 ? Math.floor(secs / 60) + "m " + (secs % 60) + "s" : secs + "s";
      };
      tick();
      chatElapsedTimer = window.setInterval(tick, 500);
    }
  }
}

function hideChatStatus() {
  const h = chatStatusHosts();
  if (h.strip) h.strip.hidden = true;
  if (h.elapsed) h.elapsed.textContent = "";
  if (h.pause) h.pause.hidden = true;
  if (chatElapsedTimer) {
    window.clearInterval(chatElapsedTimer);
    chatElapsedTimer = null;
  }
  chatStartedAtMs = 0;
  chatPausedRevision = 0;
  chatStatusLabel = "";
  chatPreToolLabel = "";
}

/* The live answer bubble: one cumulative-snapshot message rendered in
   place (idempotent — snapshots are cumulative by contract). The muted
   reasoning line only appears when the backend actually streams
   reasoning captions. */
function upsertChatLiveBubble(kind, text) {
  const h = chatStatusHosts();
  if (!h.log || !text) return;
  let bubble = h.log.querySelector('[data-live="' + kind + '"]');
  if (!bubble) {
    bubble = el("div", "msg core" + (kind === "reasoning" ? " live-reasoning" : ""));
    bubble.setAttribute("data-live", kind);
    bubble.appendChild(el("span", "who", kind === "reasoning" ? "reasoning" : "core"));
    const body = el("span", null, text);
    bubble.appendChild(body);
    h.log.appendChild(bubble);
  } else {
    const body = bubble.querySelector("span:last-child");
    if (body) body.textContent = text;
  }
  h.log.scrollTop = h.log.scrollHeight;
}

function clearChatLiveBubbles() {
  const h = chatStatusHosts();
  if (!h.log) return;
  h.log.querySelectorAll('[data-live]').forEach((n) => n.remove());
}

/* Terminal-frame lifecycle (run 47247596066 work order §4): every
   terminal frame — done, aborted, error — must END the live-status
   lifecycle identically: stop the elapsed timer, hide the stop control,
   keep the outcome readable for a moment, then release the socket and
   refresh the transcript. The pre-fix surface settled "done" but let an
   "error" frame leave the strip mid-lifecycle (timer running, socket
   open, transcript stale) and ignored "aborted" entirely — an aborted or
   failed run left the status on its last phase (Preparing/Thinking)
   indefinitely. */
function finishChatTerminalStrip() {
  if (chatElapsedTimer) {
    window.clearInterval(chatElapsedTimer);
    chatElapsedTimer = null;
  }
  // Keep the strip readable for a beat (same grace as settleChatRun),
  // then release the socket and reload the persisted transcript. The
  // close is bound to THIS run's socket: a newer run that attached
  // inside the grace window is never torn down by the older terminal.
  const sockAtTerminal = chatWS;
  window.setTimeout(() => {
    if (chatWS !== null && chatWS === sockAtTerminal) {
      closeChatSocket();
      if (currentSession) openSessionQuiet(currentSession).catch(() => {});
    }
  }, 2500);
}

function settleChatRun(outcome) {
  const h = chatStatusHosts();
  chatRunActive = false;
  if (h.text) {
    if (outcome === "done") h.text.textContent = "Completed";
    else if (outcome === "aborted") h.text.textContent = "Cancelled";
    else if (outcome === "error") h.text.textContent = "Failed — see the message below";
  }
  if (h.stop) h.stop.hidden = true;
  if (h.pause) h.pause.hidden = true;
  if (chatElapsedTimer) {
    window.clearInterval(chatElapsedTimer);
    chatElapsedTimer = null;
  }
  // The persisted messages land via the settle refresh; keep the strip
  // visible for a moment so the outcome is readable, then hide it.
  window.setTimeout(() => {
    if (chatWS === null) hideChatStatus();
  }, 2500);
}

function closeChatSocket() {
  if (chatWS) {
    const sock = chatWS;
    chatWS = null;
    try { sock.close(); } catch (err) { /* already closing */ }
  }
  chatRunId = "";
  if (chatElapsedTimer) {
    window.clearInterval(chatElapsedTimer);
    chatElapsedTimer = null;
  }
  chatStartedAtMs = 0;
}

/* ONE socket per conversation, attached when a run is accepted. Frame
   attribution: only frames stamped with THIS run's id (or unattributed
   frames before the first snapshot) may touch the status surface. */
function openChatSocket(sessionId, runId) {
  closeChatSocket();
  chatRunId = runId || "";
  if (!window.WebSocket) return;
  const proto = window.location.protocol === "https:" ? "wss://" : "ws://";
  let sock;
  try {
    sock = new WebSocket(proto + window.location.host + "/ws/activity?sessionId=" + encodeURIComponent(sessionId));
  } catch (err) {
    return; // the 2s session poll stays the fallback
  }
  chatWS = sock;

  const mine = (frameRunId) => !frameRunId || !chatRunId || frameRunId === chatRunId;

  sock.onmessage = (m) => {
    let frame = null;
    try { frame = JSON.parse(m.data); } catch (err) { return; }
    if (!frame || chatWS !== sock) return;

    switch (frame.type) {
      case "run_snapshot": {
        if (!mine(frame.runId)) return;
        if (typeof frame.revision === "number" && frame.revision > 0) chatPausedRevision = frame.revision;
        if (frame.startedAt) {
          const t = new Date(frame.startedAt).getTime();
          showChatStatus(CHAT_PHASE_LABEL[frame.phase] || "Working…", { startedAtMs: Number.isFinite(t) ? t : 0, stoppable: !!frame.running, pausable: !!frame.running && frame.phase !== "paused", resumable: frame.phase === "paused" });
        } else {
          showChatStatus(CHAT_PHASE_LABEL[frame.phase] || "Working…", { stoppable: !!frame.running, pausable: !!frame.running && frame.phase !== "paused", resumable: frame.phase === "paused" });
        }
        if (frame.latestReasoning) upsertChatLiveBubble("reasoning", frame.latestReasoning);
        if (frame.latestResponse) upsertChatLiveBubble("response", frame.latestResponse);
        if (!frame.running) settleChatRun(frame.terminalOutcome || "done");
        break;
      }
      case "idle": {
        settleChatRun(frame.lastRun && frame.lastRun.outcome ? frame.lastRun.outcome : "done");
        clearChatLiveBubbles();
        closeChatSocket();
        if (currentSession) openSessionQuiet(currentSession).catch(() => {});
        break;
      }
      default: {
        // Live activity events (raw Activity frames: type/caption/runId).
        if (!mine(frame.runId)) return;
        switch (frame.type) {
          case "thinking":
          case "reasoning":
            showChatStatus("Thinking…", { stoppable: true, pausable: true });
            if (frame.caption) upsertChatLiveBubble("reasoning", frame.caption);
            break;
          case "tool_start":
            if (chatStatusLabel === CHAT_PHASE_LABEL.thinking || chatStatusLabel === CHAT_PHASE_LABEL.generating) {
              chatPreToolLabel = chatStatusLabel;
            }
            showChatStatus("Executing tool" + (frame.caption ? ": " + frame.caption : "…"), { stoppable: true, pausable: true });
            break;
          case "tool_end":
            showChatStatus(chatPreToolLabel || CHAT_PHASE_LABEL.generating, { stoppable: true, pausable: true });
            chatPreToolLabel = "";
            break;
          case "response":
            showChatStatus("Generating…", { stoppable: true, pausable: true });
            if (frame.caption) upsertChatLiveBubble("response", frame.caption);
            break;
          case "error":
            showChatStatus("Failed: " + (frame.caption || "the run reported an error"), { error: true });
            finishChatTerminalStrip();
            break;
          case "aborted":
            settleChatRun("aborted");
            finishChatTerminalStrip();
            break;
          case "done":
            settleChatRun("done");
            finishChatTerminalStrip();
            break;
          default:
            break; // plan/other captions never fabricate a state
        }
      }
    }
  };

  sock.onerror = () => { /* the session poll remains the fallback */ };
  sock.onclose = () => {
    if (chatWS === sock) {
      chatWS = null;
      chatRunId = "";
    }
  };
}

/* --- agent ----------------------------------------------------------- */

loaders.set("agent", () => {
  bindOnce("#agent-refresh", loadGoals);
  bindOnce("#run-paused-btn", loadPaused);
  bindOnce("#run-abort-btn", async () => {
    if (!currentSession) {
      notify("warn", "no open session to abort");
      return;
    }
    await withBusy($("#run-abort-btn"), async () => {
      await api("/api/abort", { method: "POST", body: { sessionId: currentSession } });
      notify("ok", "abort requested for " + currentSession);
    });
  });
  bindOnce("#goal-form", async (e) => {
    e.preventDefault();
    const input = $("#goal-input");
    const text = input && input.value.trim();
    if (!text) return;
    const submit = e.currentTarget && e.currentTarget.querySelector ? e.currentTarget.querySelector("button") : null;
    await withBusy(submit, async () => {
      await api("/api/goals", { method: "POST", body: { title: text } });
    });
    if (input) input.value = "";
    loadGoals();
  });
  every(8000, loadGoals);
});

async function loadGoals() {
  const list = $("#goal-list");
  if (!list) return;
  skeleton(list, 3);
  const data = await api("/api/goals", { quiet: true });
  const goals = Array.isArray(data) ? data : data && data.goals ? data.goals : [];
  list.textContent = "";
  if (!goals.length) {
    list.appendChild(el("li", "muted", "no goals recorded"));
    return;
  }
  for (const g of goals) {
    const li = el("li");
    li.appendChild(el("div", "grow", g.title || g.name || g.id || "goal"));
    const state = g.status || g.state || "open";
    li.appendChild(badge(state, state === "done" || state === "completed" ? "ok" : state === "paused" || state === "blocked" ? "warn" : ""));
    list.appendChild(li);
  }
}

async function loadPaused() {
  const host = $("#agent-run-state");
  if (!host) return;
  const data = await api("/api/run/paused", { quiet: true });
  const runs = Array.isArray(data) ? data : data && data.runs ? data.runs : [];
  host.textContent = "";
  host.appendChild(el("div", "kv")).append(el("span", "k", "paused runs"), el("span", "v", String(runs.length)));
  for (const r of runs.slice(0, 5)) {
    host.appendChild(el("div", "sub mono", (r.runId || "") + " " + (r.sessionId || "")));
  }
}

/* --- workspace -------------------------------------------------------- */

loaders.set("workspace", () => {
  bindOnce("#ws-refresh", loadRepoIndex);
  bindOnce("#ws-search-form", async (e) => {
    e.preventDefault();
    const input = $("#ws-search-input");
    const q = input && input.value.trim();
    const out = $("#ws-results");
    if (!out) return;
    out.textContent = "";
    if (!q) return;
    const data = await api("/api/repo/search?q=" + encodeURIComponent(q));
    const results = Array.isArray(data) ? data : data && data.results ? data.results : [];
    if (!results.length) out.appendChild(el("li", "muted", "no matches"));
    for (const r of results.slice(0, 20)) {
      const li = el("li");
      li.appendChild(el("div", "grow mono", r.path || r.file || JSON.stringify(r)));
      if (r.score !== undefined) li.appendChild(badge(String(r.score)));
      out.appendChild(li);
    }
  });
  every(20000, loadRepoIndex);
  loadWorkspaceModels();
});

/* The model-files explorer: the managed models folder listed right on the
   Workspace surface (operator direction: "add model selector from the file
   explorer so it would be much easier to work with the app") — pick the
   engine's model without leaving the working file surface. */
async function loadWorkspaceModels() {
  const list = $("#ws-models");
  if (!list) return;
  try {
    const data = await api("/api/models", { quiet: true });
    const local = Array.isArray(data && data.local) ? data.local : [];
    list.textContent = "";
    if (!local.length) {
      list.appendChild(el("li", "muted", "no model files in the managed folder yet — import one from the Models surface"));
      return;
    }
    for (const m of local.slice(0, 30)) {
      const li = el("li");
      li.appendChild(el("div", "grow mono", m.name || m.id || "model"));
      li.appendChild(el("span", "sub", m.sizeBytes ? humanBytes(Number(m.sizeBytes)) : ""));
      const selectBtn = el("button", "btn small");
      selectBtn.type = "button";
      selectBtn.textContent = "Select";
      selectBtn.title = "Select this model — the core runs analyze → configure → load → verify";
      selectBtn.addEventListener("click", () => withBusy(selectBtn, async () => {
        await selectModel(m.name || m.id);
        loadWorkspaceModels();
      }));
      li.appendChild(selectBtn);
      list.appendChild(li);
    }
  } catch (err) {
    list.textContent = "";
    list.appendChild(el("li", "muted", "models folder unavailable"));
  }
}

async function loadRepoIndex() {
  const host = $("#ws-index-state");
  if (!host) return;
  try {
    const data = await api("/api/repo/index", { quiet: true });
    renderKV(host, data);
  } catch (err) {
    host.textContent = "";
    host.appendChild(el("span", "muted", "index unavailable"));
  }
}

/* --- lab --------------------------------------------------------------- */

loaders.set("lab", () => {
  bindOnce("#lab-refresh", loadLab);
  every(15000, loadLab);
});

async function loadLab() {
  const host = $("#lab-state");
  if (!host) return;
  const data = await api("/api/lab", { quiet: true });
  host.textContent = "";
  const items = Array.isArray(data) ? data : data && data.experiments ? data.experiments : [];
  if (!items.length) {
    renderKV(host, data);
    return;
  }
  for (const it of items.slice(0, 12)) {
    const row = el("div", "kv");
    row.appendChild(el("span", "k", it.id || it.name || "experiment"));
    row.appendChild(el("span", "v", it.status || it.state || ""));
    host.appendChild(row);
  }
}

/* --- automation --------------------------------------------------------- */

loaders.set("automation", () => {
  bindOnce("#auto-refresh", loadAutomation);
  every(12000, loadAutomation);
});

async function loadAutomation() {
  let tasks = [];
  const list = $("#automation-list");
  if (list) {
    const data = await api("/api/automation/tasks", { quiet: true });
    tasks = Array.isArray(data) ? data : data && data.tasks ? data.tasks : [];
    list.textContent = "";
    if (!tasks.length) list.appendChild(el("li", "muted", "no tasks"));
    for (const t of tasks.slice(0, 15)) {
      const li = el("li");
      const main = el("div", "grow");
      main.appendChild(el("div", null, t.title || t.name || t.id));
      main.appendChild(el("div", "sub", t.schedule || t.cron || t.id || ""));
      li.appendChild(main);
      const state = t.state || t.status || "";
      if (state) li.appendChild(badge(state, state === "running" ? "ok" : state === "failed" ? "danger" : ""));
      list.appendChild(li);
    }
  }
  const artifacts = $("#artifact-list");
  if (artifacts) {
    /* v1.11.2 (run 47247596066 work order §9, app.log 05:40:40): the
       artifact registry is PER-TASK — the core answers
       GET /api/automation/artifacts only with ?task=<id> and refuses the
       bare call with 400. The pre-fix surface called the endpoint
       WITHOUT the parameter on every Automation load: a guaranteed 400
       plus an unhandled client exception (api() throws even when quiet).
       The card now follows the first known task and degrades to an
       honest hint when no task exists or the listing fails. */
    const firstTask = tasks.find((t) => t && (t.id || t.name));
    if (!firstTask) {
      artifacts.textContent = "";
      artifacts.appendChild(el("li", "muted", "no artifacts"));
    } else {
      try {
        const data = await api(
          "/api/automation/artifacts?task=" + encodeURIComponent(firstTask.id || firstTask.name),
          { quiet: true },
        );
        const arts = Array.isArray(data) ? data : data && data.artifacts ? data.artifacts : [];
        artifacts.textContent = "";
        if (!arts.length) artifacts.appendChild(el("li", "muted", "no artifacts"));
        for (const a of arts.slice(0, 15)) {
          const li = el("li");
          li.appendChild(el("div", "grow", a.name || a.id || "artifact"));
          li.appendChild(el("span", "sub", a.createdAt ? when(a.createdAt) : ""));
          artifacts.appendChild(li);
        }
      } catch (err) {
        artifacts.textContent = "";
        artifacts.appendChild(el("li", "muted", "artifacts unavailable"));
      }
    }
  }
}

/* --- system -------------------------------------------------------------- */

loaders.set("system", () => {
  bindOnce("#sys-refresh", loadSystem);
  bindOnce("#netcheck-btn", () => withBusy($("#netcheck-btn"), async () => {
    const host = $("#sys-netcheck");
    if (host) host.textContent = "";
    const data = await api("/api/netcheck", { method: "GET" });
    if (host) renderKV(host, data);
  }));
  every(15000, loadSystem);
});

/* Hardware & driver facts: the REAL GPU probe payload (vendor, name,
 * driver version, VRAM) rendered as readable cards, each carrying its
 * official driver-update surface. The honesty contract is the product's
 * own: detection is the first stage of
 * DETECTED → AVAILABLE → SELECTED → EXECUTED → VERIFIED, and OS driver
 * installation is never performed by this app — the check hands the
 * operator the vendor's official page and the installed version. */
function renderGpus(host, env) {
  if (!host) return;
  host.textContent = "";
  const gpus = env && Array.isArray(env.gpus) ? env.gpus : [];
  if (!gpus.length) {
    host.appendChild(el("span", "muted", "no GPU detected — CPU execution"));
  }
  for (const g of gpus) {
    const card = el("div", "gpu-card");
    card.appendChild(el("div", "gpu-name", [g.vendor, g.name].filter(Boolean).join(" ") || "GPU"));
    const facts = el("div", "chiprow");
    facts.appendChild(el("span", "chip mono", g.driverVer ? "driver " + g.driverVer : "driver version unknown"));
    if (g.vramBytes) facts.appendChild(el("span", "chip mono", humanBytes(Number(g.vramBytes))));
    /* 2026-11-29 (operator direction: check for driver updates): the
       official vendor driver page per detected adapter — the URL comes
       from the core's probe payload, never hardcoded here, and the app
       NEVER installs drivers itself. */
    if (g.driverUpdate) {
      if (g.driverUpdate.url) {
        const a = document.createElement("a");
        a.className = "chip driver-link";
        a.href = g.driverUpdate.url;
        a.target = "_blank";
        a.rel = "noopener noreferrer";
        a.textContent = "check driver updates";
        a.title = g.driverUpdate.note || "The vendor's official driver page";
        facts.appendChild(a);
      } else {
        const hint = el("span", "chip", "driver check");
        hint.title = g.driverUpdate.note || "";
        facts.appendChild(hint);
      }
    }
    card.appendChild(facts);
    host.appendChild(card);
  }
  host.appendChild(el("p", "muted small", "Driver facts come from the system probe. “Check driver updates” opens the vendor's OFFICIAL page in your browser so you can compare the installed version above; the app never installs operating-system drivers itself."));
}

async function loadSystem() {
  const health = $("#sys-health");
  if (health) {
    try {
      renderKV(health, await api("/api/health", { quiet: true }));
    } catch (err) {
      renderKV(health, { status: "unreachable" });
    }
  }
  const env = $("#sys-environment");
  if (env) {
    try {
      const envData = await api("/api/environment", { quiet: true });
      renderKV(env, envData, ["gpus"]);
      renderGpus($("#sys-gpus"), envData);
    } catch (err) {
      env.textContent = "";
      env.appendChild(el("span", "muted", "environment unavailable"));
      renderGpus($("#sys-gpus"), null);
    }
  }
  const perf = $("#sys-perf");
  if (perf) {
    try {
      renderKV(perf, await api("/api/perf", { quiet: true }));
    } catch (err) {
      perf.textContent = "";
      perf.appendChild(el("span", "muted", "performance data unavailable"));
    }
  }
  const sys = $("#sys-netcheck");
  if (sys && !sys.childElementCount) sys.appendChild(el("span", "muted", "run a check to see connectivity truth"));
}

/* --- settings ------------------------------------------------------------- */

let settingsDoc = null;

loaders.set("settings", () => {
  bindOnce("#settings-reload", loadSettings);
  bindOnce("#settings-save", saveSettings);
  every(30000, loadSettings);
});

async function loadSettings() {
  const host = $("#settings-body");
  if (!host) return;
  settingsDoc = await api("/api/config");
  host.textContent = "";
  if (!settingsDoc || typeof settingsDoc !== "object") {
    host.appendChild(el("span", "muted", "the core published no configuration"));
    return;
  }
  for (const [k, v] of Object.entries(settingsDoc)) {
    const row = el("div", "inline-form");
    row.style.marginTop = "0";
    const label = el("label", null, k);
    label.setAttribute("for", "cfg-" + k);
    label.style.minWidth = "160px";
    label.style.color = "var(--fg-muted)";
    if (v !== null && typeof v === "object") {
      const pre = el("span", "mono", JSON.stringify(v));
      pre.className = "sub mono";
      row.appendChild(label);
      row.appendChild(pre);
    } else {
      const input = el("input");
      input.id = "cfg-" + k;
      input.dataset.key = k;
      input.value = v === null || v === undefined ? "" : String(v);
      input.readOnly = typeof v === "boolean";
      row.appendChild(label);
      row.appendChild(input);
    }
    host.appendChild(row);
  }
}

async function saveSettings() {
  if (!settingsDoc) return;
  const patch = {};
  for (const input of document.querySelectorAll("#settings-body input[data-key]")) {
    const key = input.dataset.key;
    const original = settingsDoc[key];
    if (typeof original === "number") {
      const n = Number(input.value);
      if (Number.isFinite(n) && n !== original) patch[key] = n;
    } else if (typeof original === "string") {
      if (input.value !== original) patch[key] = input.value;
    }
  }
  if (!Object.keys(patch).length) {
    notify("warn", "nothing changed");
    return;
  }
  /* POST, not PATCH: handleConfig accepts GET/PUT/POST — a PATCH hits
     the 405 default (the Settings Save button has never worked). Same
     defect class as the load-options Apply button, fixed in the same
     pass (run 46245169979). */
  await api("/api/config", { method: "POST", body: patch });
  notify("ok", "configuration updated (the core validated it)");
  loadSettings();
}

/* --- studio ----------------------------------------------------------------- */
/* Run 46342626805 UI update: the 3D Studio view is migrated to the
   TypeScript layer (internal/webshell/src/studio.ts → /js/studio.js):
   viewer lifecycle + the IN-SHELL topology stage over /api/studio/topology
   through the ONE vendored Three.js runtime. No loader here — the module
   subscribes to the sheytan:view activation event (CSP-clean, no
   globals). */

/* --- engines ------------------------------------------------------------------ */

loaders.set("engines", () => {
  bindOnce("#engine-refresh", loadEngines);
  bindOnce("#engine-rediscover", () => withBusy($("#engine-rediscover"), async () => {
    await api("/api/engine/rediscover", { method: "POST" });
    notify("ok", "engine rediscovery requested");
    loadEngines();
  }));
  bindOnce("#engine-update", () => withBusy($("#engine-update"), async () => {
    const check = await api(UpdateCheckPath);
    renderDownload(check);
    const running = check && check.phase && check.phase !== "idle" && check.phase !== "done" && check.phase !== "error";
    if (running) {
      notify("warn", "an engine update is already in progress");
      return;
    }
    if (!window.confirm("Start an engine update from the official source now?")) return;
    /* v1.11.2 (run 47247596066 work order §5.A, app.log 05:39:11): the
       endpoint decodes {"tag": …} — a bodyless POST reached the handler
       as EOF and surfaced "decode engine-update body: EOF" twice in the
       operator log. The trigger now sends the documented empty object
       (tag-less = newest matching release). */
    await api("/api/engine/update", { method: "POST", body: {} });
    notify("ok", "engine update started — progress is on this surface");
    startPolling();
  }));
  every(5000, loadEngines);
  pollDownload();
});

async function loadEngines() {
  const host = $("#engine-state");
  if (!host) return;
  try {
    const engine = await api("/api/engine", { quiet: true });
    const llama = await api("/api/llama", { quiet: true }).catch(() => null);
    host.textContent = "";
    const merged = Object.assign({}, engine, llama || {});
    // The context-cache counters are a first-class card with readable
    // data rows (§7) — never a raw JSON object inside the key/value list.
    const cacheStats = merged.cacheStats;
    delete merged.cacheStats;
    renderCacheStats(host, cacheStats);
    renderKV(host, merged);
    // Developer-only expandable diagnostic: the complete raw snapshot,
    // collapsed by default (the ordinary surface stays human-readable).
    const details = document.createElement("details");
    details.className = "raw-json";
    details.appendChild(el("summary", "k", "raw engine snapshot (developer diagnostics)"));
    const pre = document.createElement("pre");
    pre.className = "mono";
    pre.textContent = JSON.stringify(engine, null, 2);
    details.appendChild(pre);
    host.appendChild(details);
  } catch (err) {
    host.textContent = "";
    host.appendChild(el("span", "muted", "engine status unavailable"));
  }
}

/* --- history -------------------------------------------------------------------- */

loaders.set("history", () => {
  bindOnce("#history-form", async (e) => {
    e.preventDefault();
    const input = $("#history-input");
    const q = input && input.value.trim();
    const out = $("#history-results");
    if (!out) return;
    out.textContent = "";
    if (!q) return;
    const data = await api("/api/history/search?limit=20&q=" + encodeURIComponent(q));
    const items = Array.isArray(data) ? data : data && data.results ? data.results : [];
    if (!items.length) out.appendChild(el("li", "muted", "no history matches"));
    for (const h of items.slice(0, 20)) {
      const li = el("li");
      const main = el("div", "grow");
      main.appendChild(el("div", null, h.title || h.summary || h.id || "record"));
      main.appendChild(el("div", "sub", (h.sessionId || "") + (h.at ? " · " + when(h.at) : "")));
      li.appendChild(main);
      out.appendChild(li);
    }
  });
});

/* --- models ------------------------------------------------------------------------ */

loaders.set("models", () => {
  bindOnce("#models-refresh", loadModels);
  bindOnce("#opt-apply", applyLoadOptions);
  bindOnce("#opt-reset", loadModelOptions);
  bindOnce("#models-import", importModelsFromExplorer);
  every(20000, loadModels);
  loadModelOptions();
});

/* LM Studio-style per-model load options (operator direction: "100%
   customization for each model"). EVERY row maps to a REAL validated
   configuration field — the same /api/config PATCH the core's own
   settings surface uses, with the sampling gate rejecting invalid
   values with the exact reason. The spec is declarative so the panel
   and the patch builder can never drift apart. */
const LOAD_OPTION_SPEC = [
  // hardware & context — applied when the model loads
  { key: "numCtx", host: "llm", label: "Context length (tokens)", kind: "number", step: 1, where: "hardware", title: "The context window the model loads with. Empty = the core's measured default." },
  { key: "numBatch", host: "llm", label: "Logical batch size", kind: "number", step: 1, where: "hardware", title: "Prompt-processing batch size." },
  { key: "ubatchSize", host: "root", label: "Physical batch size (ubatch)", kind: "number", step: 1, where: "hardware", title: "Physical micro-batch the engine splits prompt processing into." },
  { key: "numThread", host: "llm", label: "CPU threads", kind: "number", step: 1, where: "hardware", title: "Compute threads for CPU execution. Empty = every logical core." },
  { key: "numGpu", host: "llm", label: "GPU offload layers", kind: "number", step: 1, where: "hardware", title: "How many model layers run on the GPU. 0 forces CPU execution; empty = the core's auto decision from measured hardware." },
  { key: "flashAttention", host: "root", label: "Flash attention", kind: "check", where: "hardware", title: "Faster attention kernels where the engine build supports them." },
  { key: "kvCacheQuant", host: "root", label: "KV cache quantization", kind: "select", where: "hardware", options: [["", "auto (model default)"], ["f16", "f16"], ["q8_0", "q8_0"], ["q4_0", "q4_0"]], title: "Quantize the KV cache to trade context memory for quality." },
  { key: "mlock", host: "root", label: "Lock model in RAM (mlock)", kind: "check", where: "hardware", title: "Prevent the model from being paged out — steadier latency, higher RAM pinning." },
  { key: "cacheReuse", host: "root", label: "KV cache reuse (tokens)", kind: "number", step: 1, where: "hardware", title: "How much of the previous context is reused between runs." },
  { key: "threadsBatch", host: "root", label: "Batch threads", kind: "number", step: 1, where: "hardware", title: "Threads used for prompt processing." },
  { key: "gpuAutoOffload", host: "root", label: "GPU auto-offload posture", kind: "check", where: "hardware", title: "Let the core decide GPU offload from measured hardware; an explicit value here is always honored." },
  { key: "performanceMode", host: "root", label: "Performance mode", kind: "select", where: "hardware", options: [["auto", "auto — measured calibration"], ["manual", "manual — keep my values"]], title: "auto recalculates the profile on model change; manual never silently overwrites your settings." },
  { key: "visionMmprojOffload", host: "root", label: "Projector GPU offload", kind: "select", where: "hardware", options: [["auto", "auto"], ["on", "on"], ["off", "off"]], title: "GPU offload for the vision projector when a vision model is loaded." },
  // sampling — every generation
  { key: "temperature", host: "llm", label: "Temperature", kind: "number", step: 0.05, where: "sampling", title: "Higher = more random, lower = more deterministic." },
  { key: "topP", host: "llm", label: "Top-P", kind: "number", step: 0.01, where: "sampling" },
  { key: "topK", host: "llm", label: "Top-K", kind: "number", step: 1, where: "sampling" },
  { key: "minP", host: "llm", label: "Min-P", kind: "number", step: 0.01, where: "sampling" },
  { key: "maxTokens", host: "llm", label: "Max tokens per reply", kind: "number", step: 1, where: "sampling", title: "Empty = the engine default reply length." },
  { key: "seed", host: "llm", label: "Seed", kind: "number", step: 1, where: "sampling", title: "Deterministic sampling seed. Empty = random." },
  { key: "repeatPenalty", host: "llm", label: "Repeat penalty", kind: "number", step: 0.05, where: "sampling", title: "Must be finite and greater than 0 — the engine rejects 0 outright." },
  { key: "repeatLastN", host: "llm", label: "Repeat last N tokens", kind: "number", step: 1, where: "sampling" },
  { key: "presencePenalty", host: "llm", label: "Presence penalty", kind: "number", step: 0.05, where: "sampling" },
  { key: "frequencyPenalty", host: "llm", label: "Frequency penalty", kind: "number", step: 0.05, where: "sampling" },
  { key: "mirostat", host: "llm", label: "Mirostat mode", kind: "select", where: "sampling", options: [[0, "0 — off"], [1, "1"], [2, "2"]], title: "Adaptive perplexity control; 0 disables it." },
  { key: "mirostatTau", host: "llm", label: "Mirostat tau", kind: "number", step: 0.1, where: "sampling" },
  { key: "mirostatEta", host: "llm", label: "Mirostat eta", kind: "number", step: 0.01, where: "sampling" },
  { key: "stop", host: "llm", label: "Stop sequence", kind: "text", where: "sampling", title: "A generation-stopping string. Empty = none." },
];

let loadOptionsCfg = null;

function loadOptionRow(spec, values) {
  const row = el("label", spec.kind === "check" ? "opt-row opt-check" : "opt-row");
  const label = el("span", null, spec.label);
  if (spec.title) label.title = spec.title;
  row.appendChild(label);
  const current = values[spec.key];
  let input;
  if (spec.kind === "check") {
    input = document.createElement("input");
    input.type = "checkbox";
    input.checked = !!current;
  } else if (spec.kind === "select") {
    input = document.createElement("select");
    for (const pair of spec.options) {
      const o = el("option", null, String(pair[1]));
      o.value = String(pair[0]);
      input.appendChild(o);
    }
    const asString = current === undefined || current === null ? "" : String(current);
    let matched = false;
    for (const o of input.options) {
      if (o.value === asString) { matched = true; break; }
    }
    input.value = matched ? asString : String(spec.options[0][0]);
  } else {
    input = document.createElement("input");
    input.type = spec.kind === "number" ? "number" : "text";
    if (spec.step !== undefined) input.step = String(spec.step);
    if (spec.kind === "number") input.inputMode = "numeric";
    input.placeholder = "auto";
    input.value = current === undefined || current === null ? "" : String(current);
  }
  input.dataset.host = spec.host;
  input.dataset.key = spec.key;
  row.appendChild(input);
  return row;
}

async function loadModelOptions() {
  const state = $("#opt-state");
  try {
    const cfg = await api("/api/config", { quiet: true });
    loadOptionsCfg = cfg || {};
    const llm = loadOptionsCfg.llm || {};
    const hardware = $("#opt-hardware");
    const sampling = $("#opt-sampling");
    if (hardware) {
      hardware.textContent = "";
      for (const spec of LOAD_OPTION_SPEC.filter((s) => s.where === "hardware")) {
        hardware.appendChild(loadOptionRow(spec, spec.host === "llm" ? llm : loadOptionsCfg));
      }
    }
    if (sampling) {
      sampling.textContent = "";
      for (const spec of LOAD_OPTION_SPEC.filter((s) => s.where === "sampling")) {
        sampling.appendChild(loadOptionRow(spec, spec.host === "llm" ? llm : loadOptionsCfg));
      }
    }
    const current = $("#opt-current");
    if (current) {
      current.textContent = llm.model ? "applies to: " + llm.model : "applies to the next selected model";
    }
    if (state) state.textContent = "";
  } catch (err) {
    if (state) state.textContent = "load options unavailable: " + (err.message || err);
  }
}

async function applyLoadOptions() {
  if (!loadOptionsCfg) {
    notify("warn", "load options are still loading — try again in a moment");
    return;
  }
  const llmPatch = {};
  const patch = {};
  for (const spec of LOAD_OPTION_SPEC) {
    const input = document.querySelector('#opt-hardware [data-key="' + spec.key + '"], #opt-sampling [data-key="' + spec.key + '"]');
    if (!input) continue;
    if (input.type === "checkbox") {
      const current = spec.host === "llm" ? (loadOptionsCfg.llm || {})[spec.key] : loadOptionsCfg[spec.key];
      if (!!current !== input.checked) {
        if (spec.host === "llm") llmPatch[spec.key] = input.checked;
        else patch[spec.key] = input.checked;
      }
      continue;
    }
    if (input.value === "") continue; /* empty = keep the stored value (auto) */
    let value = input.value;
    const current = spec.host === "llm" ? (loadOptionsCfg.llm || {})[spec.key] : loadOptionsCfg[spec.key];
    if (typeof current === "number" && typeof value === "string") {
      const n = Number(value);
      if (!Number.isFinite(n)) {
        notify("warn", spec.label + ": " + value + " is not a number");
        return;
      }
      value = n;
    }
    if (spec.host === "llm") llmPatch[spec.key] = value;
    else patch[spec.key] = value;
  }
  if (Object.keys(llmPatch).length) patch.llm = llmPatch;
  if (!Object.keys(patch).length) {
    notify("warn", "nothing to apply — change a value first");
    return;
  }
  const state = $("#opt-state");
  const btn = $("#opt-apply");
  await withBusy(btn, async () => {
    try {
      await api("/api/config", { method: "POST", body: patch });
      if (state) state.textContent = "";
      notify("ok", "load options applied — the core validated and stored them");
      await loadModelOptions();
    } catch (err) {
      /* The core's sampling gate answers with the exact violated rule and
         the fix — surface it verbatim on the panel, not just a toast. */
      if (state) state.textContent = "refused: " + (err.message || err);
      throw err;
    }
  }).catch(() => { /* the state line carries the reason */ });
}

/* File-explorer import: the native platform picker runs inside the core
   (never a browser folder walk), then every picked .gguf streams into the
   managed models directory with header validation. */
async function importModelsFromExplorer() {
  const state = $("#models-import-state");
  const btn = $("#models-import");
  await withBusy(btn, async () => {
    try {
      const pick = await api("/api/models/import/pick", { method: "POST" });
      if (!pick || pick.canceled || !Array.isArray(pick.paths) || !pick.paths.length) {
        if (state) state.textContent = "file explorer closed without a pick";
        return;
      }
      const results = [];
      for (const p of pick.paths) {
        try {
          const r = await api("/api/models/import", { method: "POST", body: { path: p } });
          results.push((r && r.name ? r.name : p) + (r && r.duplicate ? " (already imported)" : ""));
        } catch (err) {
          results.push(p + " — refused: " + (err.message || err));
        }
      }
      if (state) state.textContent = "";
      notify("ok", "import finished: " + results.join(" · "));
      loadModels();
    } catch (err) {
      if (state) state.textContent = "";
      notify("danger", "import failed: " + (err.message || err));
    }
  });
}

async function loadModels() {
  const list = $("#models-list");
  let selectedModel = "";
  if (list) {
    skeleton(list, 4);
    const data = await api("/api/models", { quiet: true });
    const local = Array.isArray(data && data.local) ? data.local : [];
    selectedModel = data && typeof data.selected === "string" ? data.selected : "";
    list.textContent = "";
    if (!local.length) list.appendChild(el("li", "muted", "no local models installed"));
    for (const m of local.slice(0, 20)) {
      const li = el("li");
      li.appendChild(el("div", "grow", m.name || m.id || "model"));
      li.appendChild(el("span", "sub", m.sizeBytes ? humanBytes(Number(m.sizeBytes)) : ""));
      const selectBtn = el("button", "btn");
      selectBtn.type = "button";
      selectBtn.textContent = "Select";
      selectBtn.addEventListener("click", () => withBusy(selectBtn, async () => {
        await selectModel(m.name || m.id);
        loadModels();
      }));
      li.appendChild(selectBtn);
      list.appendChild(li);
    }
    // CodeQL #367 fix: the badge element is now USED — the models
    // backend lands in the conversation badge, refreshed in place. The
    // old code declared badgeEl unused and appended "backend …" onto the
    // shared status line on EVERY 20 s poll (a duplicate pile-up).
    const badgeEl = $("#chat-session-badge");
    if (badgeEl && data && data.backend) {
      badgeEl.textContent = "backend " + data.backend;
      badgeEl.className = "badge accent";
    }
    // The header dropdown mirrors the installed files; the current
    // selection is pre-highlighted.
    const sel = $("#models-select");
    if (sel && !sel.childElementCount) {
      try { await fillModelSelect(sel, selectedModel || null); } catch (err) { /* core down */ }
    }
    const selBind = sel;
    if (selBind && !selBind.dataset.bound) {
      selBind.dataset.bound = "1";
      selBind.addEventListener("change", () => withBusy(selBind, async () => {
        if (!selBind.value) {
          notify("warn", "'auto' keeps the core's current selection — pick a model to switch");
          return;
        }
        await selectModel(selBind.value);
      }));
    }
  }
  const recs = $("#models-recs");
  if (recs) {
    try {
      const data = await api("/api/models/recommendations", { quiet: true });
      const recList = Array.isArray(data) ? data : data && data.recommendations ? data.recommendations : [];
      recs.textContent = "";
      if (!recList.length) recs.appendChild(el("li", "muted", "no recommendations published"));
      for (const r of recList.slice(0, 12)) {
        const li = el("li");
        li.appendChild(el("div", "grow", r.name || r.id || "model"));
        li.appendChild(el("span", "sub", r.reason || r.why || ""));
        recs.appendChild(li);
      }
    } catch (err) {
      recs.textContent = "";
      recs.appendChild(el("li", "muted", "recommendations unavailable"));
    }
  }
}

/* --- assetforge: the GUI Asset Creator lives in its own ES module ---- */

loaders.set("assetforge", () => {
  if (window.SHEYTANAssetForge && typeof window.SHEYTANAssetForge.enter === "function") {
    window.SHEYTANAssetForge.enter();
  }
});

/* --- blueprint: the 0-to-100 builder guide lives in its own module ---- */

loaders.set("blueprint", () => {
  if (window.SHEYTANBlueprint && typeof window.SHEYTANBlueprint.enter === "function") {
    window.SHEYTANBlueprint.enter();
  }
});

/* --- tools --------------------------------------------------------------------------- */

loaders.set("tools", () => {
  bindOnce("#tools-refresh", loadTools);
  every(30000, loadTools);
});

async function loadTools() {
  const list = $("#tools-list");
  if (list) {
    try {
      const data = await api("/api/tools", { quiet: true });
      const tools = Array.isArray(data) ? data : data && data.tools ? data.tools : [];
      list.textContent = "";
      if (!tools.length) list.appendChild(el("li", "muted", "no built-in tools published"));
      for (const t of tools.slice(0, 30)) {
        const li = el("li");
        const main = el("div", "grow");
        main.appendChild(el("div", null, t.name || t.id || "tool"));
        main.appendChild(el("div", "sub", t.description || t.desc || ""));
        li.appendChild(main);
        list.appendChild(li);
      }
    } catch (err) {
      list.textContent = "";
      list.appendChild(el("li", "muted", "tool registry unavailable"));
    }
  }
  const custom = $("#custom-tools-list");
  if (custom) {
    try {
      const data = await api("/api/custom-tools", { quiet: true });
      const tools = Array.isArray(data) ? data : data && data.tools ? data.tools : [];
      custom.textContent = "";
      if (!tools.length) custom.appendChild(el("li", "muted", "no custom tools installed"));
      for (const t of tools.slice(0, 30)) {
        const li = el("li");
        li.appendChild(el("div", "grow", t.name || t.id || "custom tool"));
        custom.appendChild(li);
      }
    } catch (err) {
      custom.textContent = "";
      custom.appendChild(el("li", "muted", "custom tools unavailable"));
    }
  }
}

/* --- logs ------------------------------------------------------------------------------ */

loaders.set("logs", () => {
  bindOnce("#logs-refresh", loadLogs);
  every(6000, loadLogs);
});

async function loadLogs() {
  const view = $("#logs-view");
  if (!view) return;
  try {
    const data = await api("/api/logs?limit=200", { quiet: true });
    const lines = Array.isArray(data)
      ? data
      : data && Array.isArray(data.lines)
        ? data.lines
        : data && typeof data.text === "string"
          ? data.text.split("\n")
          : [];
    view.textContent = lines.length ? lines.join("\n").slice(-20000) : "the core published no log lines";
  } catch (err) {
    view.textContent = "logs unavailable: " + err.message;
  }
}

/* ------------------------------------------------------------------ */
/* bindOnce: attach an event listener exactly once per element.        */
/* ------------------------------------------------------------------ */

const bound = new WeakSet();

function bindOnce(sel, fn) {
  const node = document.querySelector(sel);
  if (!node || bound.has(node)) return;
  bound.add(node);
  const ev = node.tagName === "FORM" ? "submit" : "click";
  node.addEventListener(ev, (e) => {
    if (ev === "submit") e.preventDefault();
    Promise.resolve(fn(e)).catch((err) => notify("danger", String(err.message || err)));
  });
}

/* ------------------------------------------------------------------ */
/* Work order §6 (run 47247596066): the workspace-focused rail.         */
/* ------------------------------------------------------------------ */

/* Chat and Agent are the workspaces where conversation width matters:
   entering either collapses the navigation rail into the compact icon
   rail (the SAME one the medium band renders — no second navigation
   system); leaving restores the navigation state the operator had
   before, SUBJECT to their explicit manual toggle during the focused
   stay (their choice wins, and re-entry starts a fresh focused stay).
   The narrow band (<600px) is a drawer with its own toggle and is
   never touched; the medium band is already the compact rail. */
let railAutoSaved = null;       /* the pre-focus rail state to restore */
let railManualOverride = false; /* the operator toggled the rail manually */

function railFocusedWorkspace(id) {
  return id === "chat" || id === "agent";
}

function railCompactDesired() {
  return document.body.classList.contains("rail-compact");
}

function applyRailCompact(on) {
  document.body.classList.toggle("rail-compact", !!on);
  const shade = $("#rail-shade");
  if (shade) shade.setAttribute("aria-expanded", on ? "false" : "true");
}

function syncRailForRoute(id) {
  if (window.innerWidth < 900) return; /* drawer + medium bands own the rail */

  if (railFocusedWorkspace(id)) {
    if (railAutoSaved === null) {
      railAutoSaved = railCompactDesired() ? "compact" : "full";
    }
    if (!railManualOverride) applyRailCompact(true);
    return;
  }

  if (railAutoSaved !== null) {
    if (!railManualOverride) applyRailCompact(railAutoSaved === "compact");
    railAutoSaved = null;
    railManualOverride = false;
  }
}

function setupRailShade() {
  const shade = $("#rail-shade");
  if (!shade) return;
  shade.appendChild(icon("menu"));
  shade.addEventListener("click", () => {
    applyRailCompact(!railCompactDesired());
    /* An explicit toggle during a focused stay is the operator's own
       navigation preference: it wins over the automatic restore. */
    if (railFocusedWorkspace(currentRoute()) && railAutoSaved !== null) {
      railManualOverride = true;
    }
  });
}

/* ------------------------------------------------------------------ */
/* Router: hash routing, ONE active view, rail state, screen class.    */
/* ------------------------------------------------------------------ */

function resolveClass(width) {
  if (width < 600) return "compact";
  if (width < 900) return "medium";
  if (width < 1280) return "expanded";
  return "wide";
}

function applyClass() {
  const cls = resolveClass(window.innerWidth);
  for (const c of ["compact", "medium", "expanded", "wide"]) {
    document.documentElement.classList.toggle(c, c === cls);
  }
  document.body.classList.toggle("nav-open", document.body.classList.contains("nav-open") && cls === "compact");
}

function currentRoute() {
  const id = window.location.hash.replace(/^#\/?/, "");
  return REGISTRY.some((w) => w.id === id) ? id : "chat";
}

function navigate(id) {
  if (window.location.hash !== "#/" + id) {
    window.location.hash = "#/" + id;
    return;
  }
  show(id);
}

function show(id) {
  clearLoaders();
  for (const w of REGISTRY) {
    const section = document.querySelector('[data-view="' + w.id + '"]');
    if (section) {
      const entering = section.hidden && w.id === id;
      section.hidden = w.id !== id;
      if (entering) {
        section.classList.remove("view-enter");
        void section.offsetWidth; /* restart the CSS animation */
        section.classList.add("view-enter");
      }
    }
    const item = document.getElementById("nav-" + w.id);
    if (item) {
      item.classList.toggle("active", w.id === id);
      if (w.id === id) item.setAttribute("aria-current", "page");
      else item.removeAttribute("aria-current");
    }
  }
  document.body.classList.remove("nav-open");
  const toggle = $("#nav-toggle");
  if (toggle) toggle.setAttribute("aria-expanded", "false");
  /* Work order §6: the workspace-focused rail follows the route. */
  syncRailForRoute(id);
  // CodeQL #366 (js/unvalidated-dynamic-method-call), REPAIRED for good
  // this time: `id` is user-controlled (location.hash) and the query
  // explicitly tracks tainted keys through Map.get() into a
  // maybe-non-function value — a truthiness check is NOT a barrier in
  // that model. The typeof-function guard below is the sanitizer the
  // query itself defines (the FunctionCheck barrier), so the invocation
  // provably leaves the alert class.
  const loader = loaders.get(id);
  if (typeof loader === "function") loader();
  /* Run 46342626805 UI update: the ONE activation event the TypeScript
     layer subscribes to (js/screen.js, js/mesh.js, js/studio.js) — the
     typed boundary between the classic shell and the migrated modules;
     no module reaches into this file's internals. */
  document.dispatchEvent(new CustomEvent("sheytan:view", { detail: { id: String(id) } }));
  const host = $("#view-host");
  if (host) host.focus({ preventScroll: true });
}

function buildRail() {
  const groups = { primary: $("#rail-primary"), utility: $("#rail-utility") };
  for (const w of REGISTRY) {
    const item = el("button", "rail-item");
    item.type = "button";
    item.id = "nav-" + w.id;
    /* Work order §6: the compact rail hides the text labels — the
       destination name must survive as a native tooltip AND an
       accessible name, or the collapsed rail becomes unusable. */
    item.title = w.title;
    item.setAttribute("aria-label", w.title);
    item.appendChild(icon(w.id));
    const label = el("span", "label", w.title);
    item.appendChild(label);
    if (w.key) {
      const kbd = el("span", "kbd", "Ctrl+" + w.key);
      kbd.className = "kbd";
      item.appendChild(kbd);
    }
    item.addEventListener("click", () => navigate(w.id));
    groups[w.group].appendChild(item);
  }
}

/* Keyboard: Ctrl+1..9 jumps across the primary registry, Ctrl+K palette. */

function setupKeys() {
  document.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      openPalette();
      return;
    }
    if ((e.ctrlKey || e.metaKey) && /^[1-9]$/.test(e.key)) {
      const entry = REGISTRY.find((w) => w.key === e.key);
      if (entry) {
        e.preventDefault();
        navigate(entry.id);
      }
    }
  });
}

/* ------------------------------------------------------------------ */
/* Command palette: navigation + the few global commands.              */
/* ------------------------------------------------------------------ */

function paletteCommands(query) {
  const q = query.trim().toLowerCase();
  const nav = REGISTRY.map((w) => ({
    label: "Go to " + w.title,
    run: () => navigate(w.id)
  }));
  const cmds = [
    { label: "Create a web asset (GUI Asset Creator)", run: () => navigate("assetforge") },
    { label: "Open the 0-to-100 Builder Blueprint", run: () => navigate("blueprint") },
    { label: "Refresh core status", run: () => refreshHealth() },
    { label: "Refresh engine state", run: () => loadEngines() },
    { label: "Run network check", run: () => {
      navigate("system");
      const btn = $("#netcheck-btn");
      if (btn) btn.click();
    } },
    { label: "Check for engine update", run: () => {
      navigate("engines");
      const btn = $("#engine-update");
      if (btn) btn.click();
    } }
  ];
  const all = nav.concat(cmds);
  if (!q) return all;
  return all.filter((c) => c.label.toLowerCase().includes(q));
}

let paletteIndex = 0;

function renderPalette() {
  const input = $("#palette-input");
  const list = $("#palette-list");
  if (!input || !list) return;
  const items = paletteCommands(input.value);
  list.textContent = "";
  paletteIndex = Math.min(paletteIndex, Math.max(0, items.length - 1));
  items.forEach((c, i) => {
    const li = el("li", i === paletteIndex ? "selected" : "");
    li.textContent = c.label;
    li.addEventListener("click", () => {
      closePalette();
      c.run();
    });
    list.appendChild(li);
  });
  return items;
}

function openPalette() {
  const backdrop = $("#palette-backdrop");
  if (!backdrop) return;
  backdrop.hidden = false;
  const input = $("#palette-input");
  if (input) {
    input.value = "";
    input.focus();
  }
  paletteIndex = 0;
  renderPalette();
}

function closePalette() {
  const backdrop = $("#palette-backdrop");
  if (backdrop) backdrop.hidden = true;
}

function setupPalette() {
  const openBtn = $("#palette-open");
  if (openBtn) openBtn.appendChild(icon("palette"));
  const backdrop = $("#palette-backdrop");
  const input = $("#palette-input");
  if (openBtn) openBtn.addEventListener("click", openPalette);
  if (input) input.addEventListener("input", () => {
    paletteIndex = 0;
    renderPalette();
  });
  if (backdrop) {
    backdrop.addEventListener("click", (e) => {
      if (e.target === backdrop) closePalette();
    });
  }
  document.addEventListener("keydown", (e) => {
    if (backdrop.hidden) return;
    if (e.key === "Escape") {
      closePalette();
      return;
    }
    const items = paletteCommands(input.value);
    if (e.key === "ArrowDown") {
      e.preventDefault();
      paletteIndex = Math.min(paletteIndex + 1, items.length - 1);
      renderPalette();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      paletteIndex = Math.max(paletteIndex - 1, 0);
      renderPalette();
    } else if (e.key === "Enter" && items[paletteIndex]) {
      e.preventDefault();
      closePalette();
      items[paletteIndex].run();
    }
  });
}

/* ------------------------------------------------------------------ */
/* Client exception catcher (v1.11.3, NEXT-005): exceptions thrown by  */
/* the shell itself reach the same runtime log as API errors through   */
/* POST /api/logs/client. The reporter uses plain fetch — never api(), */
/* never notify(): it must stay silent and non-recursive, and a dead   */
/* core must not turn one exception into a toast/poll storm. Client    */
/* throttling mirrors the server's fixed-window admission budget.      */
/* ------------------------------------------------------------------ */

const clientLogState = { busy: false, last: 0, dropped: 0 };

function reportClientException(payload) {
  const now = Date.now();
  if (clientLogState.busy || now - clientLogState.last < 3000) {
    clientLogState.dropped++;
    return;
  }
  clientLogState.last = now;
  clientLogState.busy = true;
  const body = JSON.stringify(Object.assign(
    { kind: "error", message: "", source: "", line: 0, col: 0, stack: "" },
    payload
  ));
  fetch("/api/logs/client", {
    method: "POST",
    headers: { "Content-Type": "application/json", "Accept": "application/json" },
    body: body
  }).catch(() => {}).finally(() => { clientLogState.busy = false; });
}

function setupClientExceptionCatcher() {
  window.addEventListener("error", (e) => {
    reportClientException({
      message: e && e.message ? String(e.message) : "unknown script error",
      source: e && e.filename ? String(e.filename) : "",
      line: e ? (e.lineno || 0) : 0,
      col: e ? (e.colno || 0) : 0,
      stack: e && e.error && e.error.stack ? String(e.error.stack) : ""
    });
  });
  window.addEventListener("unhandledrejection", (e) => {
    const reason = e && e.reason;
    reportClientException({
      kind: "unhandledrejection",
      message: reason && reason.message ? String(reason.message)
        : reason !== undefined && reason !== null ? String(reason).slice(0, 500)
        : "unhandled promise rejection",
      stack: reason && reason.stack ? String(reason.stack) : ""
    });
  });
}

/* ------------------------------------------------------------------ */
/* Boot.                                                               */
/* ------------------------------------------------------------------ */

function boot() {
  applyAppearance();
  const mark = $("#brand-mark");
  if (mark) mark.appendChild(icon("system"));
  /* The palette button's icon belongs to setupPalette() alone — a boot
     fallback used to append a second glyph next to it. */
  const navToggle = $("#nav-toggle");
  if (navToggle) navToggle.appendChild(icon("menu"));
  buildRail();
  setupRailShade();
  setupComposer();
  setupAttach();
  setupRunSettings();
  setupPalette();
  setupKeys();
  setupAppearance();
  window.addEventListener("hashchange", () => show(currentRoute()));
  window.addEventListener("resize", () => {
    applyClass();
    /* Work order §6: crossing the 900px band changes who owns the rail
       (drawer / medium compact / expanded full). Re-sync against the
       CURRENT route so the state stays coherent after every resize. */
    syncRailForRoute(currentRoute());
  });
  setupClientExceptionCatcher();
  applyClass();
  show(currentRoute());
  splashStage("core handshake");
  startHealth();
  startPolling();
  /* Fail-open: a slow or dead core never traps the operator behind the
   * splash — the shell is still navigable without the core. */
  window.setTimeout(dismissSplash, 6000);
}

document.addEventListener("DOMContentLoaded", boot);
