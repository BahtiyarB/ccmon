"use strict";

// ccmon web panel — vanilla JS, SSE-driven. Data comes only from /api/*.

const GROUPS = [
  { key: "working", label: "Çalışıyor", match: (s) => s.status === "working" || s.status === "stale" },
  { key: "waiting_input", label: "Girdi bekliyor", match: (s) => s.status === "waiting_input" },
  { key: "idle", label: "Boşta", match: (s) => s.status === "idle" },
  { key: "ended", label: "Bitti", match: (s) => s.status === "ended" },
];

const TASK_ICON = { shell: "$", subagent: "◆", workflow: "⚙" };

// Display labels only — status keys and CSS classes (st--*, dot--*) are unchanged.
const TASK_STATUS_LABEL = {
  running: "çalışıyor",
  completed: "tamamlandı",
  failed: "başarısız",
  stopped: "durduruldu",
};

const el = {
  sessions: document.getElementById("sessions"),
  empty: document.getElementById("empty"),
  conn: document.getElementById("conn"),
  output: document.getElementById("output"),
  outputTitle: document.getElementById("output-title"),
  outputBody: document.getElementById("output-body"),
  outputClose: document.getElementById("output-close"),
};

const expanded = new Set(); // expanded session ids
let openTaskId = null;      // task id whose output is shown
let lastState = { sessions: [] };

function fmtDur(ms) {
  if (ms < 0) ms = 0;
  const s = Math.floor(ms / 1000);
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h > 0) return h + "h " + String(m).padStart(2, "0") + "m";
  if (m > 0) return m + "m " + String(sec).padStart(2, "0") + "s";
  return sec + "s";
}

function parseTS(v) {
  const t = Date.parse(v);
  return Number.isNaN(t) ? 0 : t;
}

// A timestamp is "zero" when absent or the Go zero value.
function isZeroTS(v) {
  return !v || v.startsWith("0001-01-01");
}

function render(state) {
  lastState = state;
  const sessions = Array.isArray(state.sessions) ? state.sessions : [];
  el.sessions.replaceChildren();

  if (sessions.length === 0) {
    el.empty.hidden = false;
    return;
  }
  el.empty.hidden = true;

  for (const g of GROUPS) {
    const items = sessions.filter(g.match);
    if (items.length === 0) continue;

    const group = document.createElement("section");
    group.className = "group";
    const head = document.createElement("h2");
    head.className = "group__head";
    head.textContent = g.label;
    const count = document.createElement("span");
    count.className = "group__count";
    count.textContent = "(" + items.length + ")";
    head.append(count);
    group.append(head);

    for (const s of items) group.append(renderSession(s));
    el.sessions.append(group);
  }
  updateDurations();
}

function renderSession(s) {
  const card = document.createElement("div");
  card.className = "session";

  const head = document.createElement("button");
  head.className = "session__head";
  head.type = "button";

  const dot = document.createElement("span");
  dot.className = "dot dot--" + s.status;
  head.append(dot);

  const title = document.createElement("span");
  title.className = "session__title";
  title.textContent = s.title || s.id;
  head.append(title);

  if (s.project) {
    const proj = document.createElement("span");
    proj.className = "session__project";
    proj.textContent = s.project;
    head.append(proj);
  }

  if (s.status === "stale") {
    const badge = document.createElement("span");
    badge.className = "badge";
    badge.textContent = "durgun";
    head.append(badge);
  }

  const dur = document.createElement("span");
  dur.className = "dur";
  dur.dataset.start = String(parseTS(s.last_activity));
  head.append(dur);

  head.addEventListener("click", () => {
    if (expanded.has(s.id)) expanded.delete(s.id);
    else expanded.add(s.id);
    render(lastState);
  });
  card.append(head);

  if (expanded.has(s.id) && Array.isArray(s.tasks) && s.tasks.length > 0) {
    const list = document.createElement("ul");
    list.className = "tasks";
    for (const t of s.tasks) list.append(renderTask(t));
    card.append(list);
  }
  return card;
}

function renderTask(t) {
  const li = document.createElement("li");
  const btn = document.createElement("button");
  btn.className = "task";
  btn.type = "button";

  const icon = document.createElement("span");
  icon.className = "task__icon";
  icon.textContent = TASK_ICON[t.type] || "•";
  btn.append(icon);

  const title = document.createElement("span");
  title.className = "task__title";
  title.textContent = t.title || t.id;
  btn.append(title);

  const status = document.createElement("span");
  status.className = "task__status st--" + t.status;
  status.textContent = TASK_STATUS_LABEL[t.status] || t.status;
  btn.append(status);

  const dur = document.createElement("span");
  dur.className = "dur";
  dur.dataset.start = String(parseTS(t.started_at));
  if (!isZeroTS(t.ended_at)) dur.dataset.end = String(parseTS(t.ended_at));
  btn.append(dur);

  btn.addEventListener("click", () => openOutput(t));
  li.append(btn);
  return li;
}

function updateDurations() {
  const now = Date.now();
  for (const d of document.querySelectorAll(".dur")) {
    const start = Number(d.dataset.start) || 0;
    if (start === 0) { d.textContent = ""; continue; }
    const end = d.dataset.end ? Number(d.dataset.end) : now;
    d.textContent = fmtDur(end - start);
  }
}

function openOutput(t) {
  openTaskId = t.id;
  el.output.hidden = false;
  el.outputTitle.textContent = t.title || t.id;
  loadOutput();
}

async function loadOutput() {
  if (openTaskId === null) return;
  try {
    const resp = await fetch("/api/tasks/" + encodeURIComponent(openTaskId) + "/output?tail=200");
    if (!resp.ok) {
      el.outputBody.textContent = resp.status === 404 ? "(task not found)" : "(no output)";
      return;
    }
    const text = await resp.text();
    el.outputBody.textContent = text.length ? text : "(no output yet)";
    el.outputBody.scrollTop = el.outputBody.scrollHeight;
  } catch (e) {
    el.outputBody.textContent = "(failed to load output)";
  }
}

function closeOutput() {
  openTaskId = null;
  el.output.hidden = true;
}
el.outputClose.addEventListener("click", closeOutput);

function setConn(on) {
  el.conn.textContent = on ? "bağlı" : "bağlantı koptu";
  el.conn.className = "conn " + (on ? "conn--on" : "conn--off");
}

function connect() {
  const es = new EventSource("/api/events");
  es.addEventListener("open", () => setConn(true));
  es.addEventListener("error", () => setConn(false));
  es.addEventListener("state", (ev) => {
    try {
      render(JSON.parse(ev.data));
      if (openTaskId !== null) loadOutput();
    } catch (e) { /* ignore malformed frame */ }
  });
}

// Initial snapshot, then live updates.
fetch("/api/state").then((r) => r.json()).then(render).catch(() => {});
connect();
setInterval(updateDurations, 1000);
