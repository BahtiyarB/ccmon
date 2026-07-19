"use strict";

// ccmon web panel — vanilla JS, SSE-driven. Data comes only from /api/*.
//
// v1.1: task-centric layout mirroring Claude Desktop's "Background tasks"
// pane — Çalışan (running) cards, a collapsed Biten (finished) list, and the
// old status-grouped session list demoted to a collapsed Oturumlar section.

const GROUPS = [
  { key: "working", label: "Çalışıyor", match: (s) => s.status === "working" || s.status === "stale" },
  { key: "waiting_input", label: "Girdi bekliyor", match: (s) => s.status === "waiting_input" },
  { key: "idle", label: "Boşta", match: (s) => s.status === "idle" },
  { key: "ended", label: "Bitti", match: (s) => s.status === "ended" },
];

const TASK_ICON = { shell: "$", subagent: "◆", workflow: "⚙", todo: "☑" };
const TYPE_LABEL = { shell: "Bash", subagent: "Subagent", workflow: "Workflow", todo: "Görev" };

// Display labels only — status keys and CSS classes (st--*, dot--*) are unchanged.
const TASK_STATUS_LABEL = {
  running: "çalışıyor",
  completed: "tamamlandı",
  failed: "başarısız",
  stopped: "durduruldu",
};

const CLEARED_AT_KEY = "ccmon.clearedAt";

const el = {
  running: document.getElementById("running"),
  finished: document.getElementById("finished"),
  sessionsSection: document.getElementById("sessions-section"),
  empty: document.getElementById("empty"),
  conn: document.getElementById("conn"),
  output: document.getElementById("output"),
  outputTitle: document.getElementById("output-title"),
  outputBody: document.getElementById("output-body"),
  outputClose: document.getElementById("output-close"),
};

const expanded = new Set(); // expanded session ids (inside the Oturumlar sub-list)
const expandedWorkflows = new Set(); // workflow task ids whose agent breakdown is open
const taskMetaCache = new Map(); // task id -> { endedAt, tokens, toolUses, agents, agentRows, truncated, status }
const runningMetaIds = new Set(); // task ids rendered as running this pass (live-meta refresh targets)
const RUNNING_META_REFRESH_MS = 30000; // live-meta refresh cadence for running cards
let finishedOpen = false;
let sessionsOpen = false;
let openTaskId = null;      // task id whose output is shown
let lastState = { sessions: [] };

// fmtDur formats a duration in ms as "Xh Y0m", "Xm Y0s", or "Xs". finished
// must be true for a finished/frozen duration that will never advance
// further — only then does a sub-second value render as "<1s". A
// live-ticking running duration (finished=false) renders sub-second as "0s",
// matching a real-time clock that starts at zero and counts up, rather than
// looking already frozen.
function fmtDur(ms, finished) {
  if (ms < 0) ms = 0;
  if (finished && ms < 1000) return "<1s";
  const s = Math.floor(ms / 1000);
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h > 0) return h + "h " + String(m).padStart(2, "0") + "m";
  if (m > 0) return m + "m " + String(sec).padStart(2, "0") + "s";
  return sec + "s";
}

function fmtTokens(n) {
  if (n >= 1000) return (n / 1000).toFixed(1).replace(/\.0$/, "") + "k";
  return String(n);
}

function parseTS(v) {
  const t = Date.parse(v);
  return Number.isNaN(t) ? 0 : t;
}

// A timestamp is "zero" when absent or the Go zero value.
function isZeroTS(v) {
  return !v || v.startsWith("0001-01-01");
}

function getClearedAt() {
  const raw = sessionStorage.getItem(CLEARED_AT_KEY);
  const n = raw ? Number(raw) : 0;
  return Number.isNaN(n) ? 0 : n;
}

function setClearedAt(ms) {
  try {
    sessionStorage.setItem(CLEARED_AT_KEY, String(ms));
  } catch (e) { /* storage unavailable (private mode etc.) — clearing is best-effort */ }
}

// flattenTasks pairs every task with its parent session so cards can fall
// back to the session title/project.
function flattenTasks(sessions) {
  const out = [];
  for (const s of sessions) {
    if (!Array.isArray(s.tasks)) continue;
    for (const t of s.tasks) out.push({ task: t, session: s });
  }
  return out;
}

function projectFolder(project) {
  if (!project) return "";
  const norm = project.replace(/[\\/]+$/, "");
  const parts = norm.split(/[\\/]/);
  return parts[parts.length - 1] || project;
}

// clip returns the first n code points of s (rune-safe, so multi-byte titles
// are not split mid-character).
function clip(s, n) {
  if (!s) return "";
  const r = Array.from(s);
  return r.length > n ? r.slice(0, n).join("") : s;
}

// shortId returns the first 8 code points of a session id — a compact stand-in
// for the full ~17-char id used when a session has no title.
function shortId(id) {
  if (!id) return "";
  const r = Array.from(id);
  return r.length > 8 ? r.slice(0, 8).join("") : id;
}

// System-generated prompts ("<task-notification>…", "<command-message>…") make
// ugly fallback titles; strip tag-like tokens for display only (data untouched).
function sanitizeTitle(s) {
  if (!s) return "";
  return s.replace(/<[^>]*>?/g, " ").replace(/\s+/g, " ").trim();
}

// preferMetaName swaps a generic agent_type token (a single word with no
// spaces — e.g. "general-purpose", "workflow-subagent") for the readable name
// meta derived from the agent's first prompt, once that meta resolves. A title
// that already has spaces is a real description and is kept as-is.
function preferMetaName(task, raw) {
  if (raw && !/\s/.test(raw)) {
    const entry = taskMetaFor(task);
    if (entry.name) return entry.name;
  }
  return raw;
}

function taskCardTitle(task, session) {
  let raw = sanitizeTitle(task.title);
  if (task.type === "subagent") raw = preferMetaName(task, raw);
  return raw || sanitizeTitle(session.title) || task.id;
}

// groupBySession buckets task/session pairs by their session, orders tasks
// within each group newest-first (by tsOf), and orders the groups by their
// freshest task — the session-grouped layout mirroring Claude Desktop.
function groupBySession(pairs, tsOf) {
  const bySession = new Map();
  const order = [];
  for (const p of pairs) {
    const id = p.session.id;
    if (!bySession.has(id)) {
      bySession.set(id, { session: p.session, tasks: [] });
      order.push(id);
    }
    bySession.get(id).tasks.push(p.task);
  }
  const groups = order.map((id) => bySession.get(id));
  for (const g of groups) {
    g.tasks.sort((a, b) => tsOf(b) - tsOf(a));
    g.freshest = g.tasks.reduce((mx, t) => Math.max(mx, tsOf(t)), -Infinity);
  }
  groups.sort((a, b) => b.freshest - a.freshest);
  return groups;
}

// renderSessionGroupHeader renders a "▾ <session title ≤48> · <project leaf>"
// row above a session's task cards. Not interactive — a label, not a toggle.
// A title-less session never shows a bare id: it falls back to the project leaf
// (bold) plus a short id (dim).
function renderSessionGroupHeader(session) {
  const h = document.createElement("p");
  h.className = "session-group";
  const title = clip(sanitizeTitle(session.title), 48);
  const proj = projectFolder(session.project);
  if (title) {
    h.textContent = "▾ " + title + (proj ? " · " + proj : "");
    return h;
  }
  h.append(document.createTextNode("▾ "));
  const leaf = document.createElement("span");
  leaf.className = "session-group__leaf";
  leaf.textContent = proj || "session";
  h.append(leaf);
  const sid = document.createElement("span");
  sid.className = "session-group__id";
  sid.textContent = " " + shortId(session.id);
  h.append(sid);
  return h;
}

function render(state) {
  lastState = state;
  // Rebuilt every pass: taskMetaFor re-adds the id of each running card it
  // resolves, so the 30s sweep only ever refetches cards still on screen.
  runningMetaIds.clear();
  const sessions = Array.isArray(state.sessions) ? state.sessions : [];
  el.running.replaceChildren();
  el.finished.replaceChildren();
  el.sessionsSection.replaceChildren();

  if (sessions.length === 0) {
    el.empty.hidden = false;
    return;
  }
  el.empty.hidden = true;

  const pairs = flattenTasks(sessions);
  renderRunning(pairs.filter((p) => p.task.status === "running"));
  renderFinished(pairs.filter((p) => p.task.status !== "running"));
  renderSessionsSection(sessions);
  updateDurations();
}

function renderRunning(items) {
  if (items.length === 0) return;

  const section = document.createElement("section");
  section.className = "group";
  const head = document.createElement("h2");
  head.className = "group__head";
  head.textContent = "Çalışan";
  section.append(head);

  for (const g of groupBySession(items, (t) => parseTS(t.started_at))) {
    section.append(renderSessionGroupHeader(g.session));
    for (const task of g.tasks) section.append(renderTaskCard(task, g.session, false));
  }
  el.running.append(section);
}

function renderFinished(items) {
  if (items.length === 0) return; // nothing has finished yet — nothing to show or clear

  const clearedAt = getClearedAt();
  const visible = items.filter((p) => parseTS(p.task.ended_at) > clearedAt);

  const section = document.createElement("section");
  section.className = "group";

  const head = document.createElement("div");
  head.className = "finished__head";

  const toggle = document.createElement("button");
  toggle.type = "button";
  toggle.className = "finished__toggle";
  toggle.textContent = (finishedOpen ? "▾ " : "▸ ") + "Biten (" + visible.length + ")";
  toggle.addEventListener("click", () => {
    finishedOpen = !finishedOpen;
    render(lastState);
  });
  head.append(toggle);

  const clear = document.createElement("button");
  clear.type = "button";
  clear.className = "finished__clear";
  clear.textContent = "Temizle";
  clear.addEventListener("click", () => {
    setClearedAt(Date.now());
    render(lastState);
  });
  head.append(clear);

  section.append(head);

  if (finishedOpen) {
    const list = document.createElement("div");
    list.className = "finished__list";
    for (const g of groupBySession(visible, (t) => parseTS(t.ended_at))) {
      list.append(renderSessionGroupHeader(g.session));
      for (const task of g.tasks) list.append(renderTaskCard(task, g.session, true));
    }
    section.append(list);
  }
  el.finished.append(section);
}

function renderSessionsSection(sessions) {
  const waitingCount = sessions.filter((s) => s.status === "waiting_input").length;

  const section = document.createElement("section");
  section.className = "group";

  const toggle = document.createElement("button");
  toggle.type = "button";
  toggle.className = "sessions__toggle";
  let label = (sessionsOpen ? "▾ " : "▸ ") + "Oturumlar (" + sessions.length + ")";
  if (waitingCount > 0) label += " · " + waitingCount + " girdi bekliyor";
  toggle.textContent = label;
  toggle.addEventListener("click", () => {
    sessionsOpen = !sessionsOpen;
    render(lastState);
  });
  section.append(toggle);

  if (sessionsOpen) {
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
      section.append(group);
    }
  }
  el.sessionsSection.append(section);
}

// renderTaskCard builds one compact task card inside a session group:
// title / type+elapsed(+status chip when finished) / usage. Workflow cards
// gain an "N agents · X tokens" summary plus an expandable agent breakdown;
// subagent cards gain a tokens·tool-uses line. The session project lives in
// the group header, so it is not repeated per card.
function renderTaskCard(task, session, finished) {
  const card = document.createElement("div");
  card.className = "task-card";

  const title = document.createElement("p");
  title.className = "task-card__title";
  title.textContent = taskCardTitle(task, session);
  card.append(title);

  const metaLine = document.createElement("p");
  metaLine.className = "task-card__meta-line";

  const type = document.createElement("span");
  type.className = "task-card__type";
  type.textContent = TYPE_LABEL[task.type] || task.type;
  metaLine.append(type);

  const dur = document.createElement("span");
  dur.className = "dur";
  dur.dataset.start = String(parseTS(task.started_at));
  if (finished && !isZeroTS(task.ended_at)) {
    dur.dataset.end = String(parseTS(task.ended_at));
  } else if (!finished && task.type === "workflow" && task.children_done) {
    // The engine still reports the card as running (the async Workflow tool
    // call has no further completion signal), but every bound child has
    // finished — freeze the display at the last child's end instead of
    // ticking forever. updateDurations() renders end-start once dataset.end
    // is set, same as a finished card.
    const end = lastChildEnd(task.children);
    if (end !== null) dur.dataset.end = String(end);
  }
  metaLine.append(dur);

  if (finished) {
    const chip = document.createElement("span");
    chip.className = "task-card__status st--" + task.status;
    chip.textContent = TASK_STATUS_LABEL[task.status] || task.status;
    metaLine.append(chip);
    // An early-ended workflow whose engine status stays "stopped" but whose
    // bound children all finished gets a clarifying suffix — no fake "done".
    if (task.type === "workflow" && task.status === "stopped" && task.children_done) {
      const note = document.createElement("span");
      note.className = "task-card__children-done";
      note.textContent = "(çocuklar tamam)";
      metaLine.append(note);
    }
  } else if (task.type === "subagent" || task.type === "workflow") {
    const badge = ghostBadge(task);
    if (badge) metaLine.append(badge);
  }
  card.append(metaLine);

  if (task.type === "workflow") {
    if (finished) appendWorkflowMeta(card, task);
    else appendWorkflowChildren(card, task);
  } else {
    const usage = renderTaskUsageLine(task);
    if (usage) card.append(usage);
  }

  // A workflow's output_ref is its transcript dir (surfaced via the agent
  // breakdown), so no raw-output link for it.
  if (task.output_ref && task.type !== "workflow") {
    const link = document.createElement("button");
    link.type = "button";
    link.className = "task-card__output";
    link.textContent = task.type === "subagent" ? "Transcript'i gör" : "Çıktıyı gör";
    link.addEventListener("click", () => openOutput(task));
    card.append(link);
  }

  return card;
}

// appendWorkflowMeta adds the finished-workflow summary ("N agents · X tokens")
// and a collapsible per-agent breakdown to a workflow card, once the directory
// meta resolves. Renders nothing until then (no fabricated numbers).
function appendWorkflowMeta(card, task) {
  const entry = taskMetaFor(task);
  if (entry.agents == null) return;

  const summary = document.createElement("p");
  summary.className = "task-card__usage";
  const parts = [entry.agents + " agents"];
  if (entry.tokens != null) parts.push(fmtTokens(entry.tokens) + " tokens");
  summary.textContent = parts.join(" · ");
  card.append(summary);

  const rows = Array.isArray(entry.agentRows) ? entry.agentRows : [];
  if (rows.length === 0) return;

  const open = expandedWorkflows.has(task.id);
  const toggle = document.createElement("button");
  toggle.type = "button";
  toggle.className = "wf-toggle";
  toggle.textContent = (open ? "▾ " : "▸ ") + "Ajanlar (" + entry.agents + ")";
  toggle.addEventListener("click", () => {
    if (expandedWorkflows.has(task.id)) expandedWorkflows.delete(task.id);
    else expandedWorkflows.add(task.id);
    render(lastState);
  });
  card.append(toggle);

  if (open) {
    const list = document.createElement("ul");
    list.className = "wf-agents";
    for (const row of rows) list.append(renderAgentRow(row));
    if (entry.truncated) {
      const more = document.createElement("li");
      more.className = "wf-agent wf-agent--more";
      more.textContent = "… (kırpıldı)";
      list.append(more);
    }
    card.append(list);
  }
}

// appendWorkflowChildren renders a RUNNING workflow card's bound subagent
// children as live rows (name · live tokens · live elapsed) — the hook-based
// stand-in for Desktop's live Phases view. Children come nested in the state
// (removed from the top-level lists), so nothing renders until at least one is
// bound.
function appendWorkflowChildren(card, task) {
  const children = Array.isArray(task.children) ? task.children : [];
  if (children.length === 0) return;

  const summary = document.createElement("p");
  summary.className = "task-card__usage";
  // The engine still reports the workflow running (async Workflow tool call,
  // no completion signal), but once every bound child has finished the "(canlı)"
  // suffix is misleading — switch it to "(çocuklar tamam)". Only a genuinely-
  // running child keeps "(canlı)".
  const suffix = task.children_done ? "(çocuklar tamam)" : "(canlı)";
  summary.textContent = children.length + " agents " + suffix;
  card.append(summary);

  const list = document.createElement("ul");
  list.className = "wf-agents";
  for (const child of children) list.append(renderLiveChildRow(child));
  card.append(list);
}

// renderLiveChildRow renders one bound child of a running workflow: its title
// (or agent type), a live token count from the child's own /meta, and a live
// elapsed timer.
function renderLiveChildRow(child) {
  const li = document.createElement("li");
  li.className = "wf-agent";

  const name = document.createElement("span");
  name.className = "wf-agent__name";
  name.textContent = preferMetaName(child, sanitizeTitle(child.title)) || TYPE_LABEL[child.type] || child.type;
  li.append(name);

  const meta = document.createElement("span");
  meta.className = "wf-agent__meta";
  const entry = taskMetaFor(child);
  if (entry.tokens != null) {
    const tok = document.createElement("span");
    tok.textContent = fmtTokens(entry.tokens) + " tok";
    meta.append(tok);
  }
  const dur = document.createElement("span");
  dur.className = "dur";
  dur.dataset.start = String(parseTS(child.started_at));
  if (!isZeroTS(child.ended_at)) dur.dataset.end = String(parseTS(child.ended_at));
  meta.append(dur);
  li.append(meta);

  return li;
}

// renderAgentRow renders one workflow agent's "name · tokens · tools · time"
// row (the Desktop tokens·tools·time triple; missing pieces are dropped).
function renderAgentRow(row) {
  const li = document.createElement("li");
  li.className = "wf-agent";

  const name = document.createElement("span");
  name.className = "wf-agent__name";
  name.textContent = row.name || "";
  li.append(name);

  const meta = document.createElement("span");
  meta.className = "wf-agent__meta";
  const parts = [];
  if (typeof row.tokens === "number") parts.push(fmtTokens(row.tokens) + " tok");
  if (typeof row.tool_uses === "number") parts.push(row.tool_uses + " tools");
  if (typeof row.seconds === "number" && row.seconds > 0) parts.push(fmtDur(row.seconds * 1000, true));
  meta.textContent = parts.join(" · ");
  li.append(meta);

  return li;
}

// ghostBadge flags a running subagent/workflow card whose transcript has gone
// quiet — its meta.last_activity_unix is more than 15 minutes old (a "ghost
// runner": e.g. a subagent whose SubagentStop never arrived, so it shows
// running for hours while its transcript file stopped advancing). Display-only,
// no engine/status change. Returns null when meta carries no last_activity
// (e.g. workflow directory meta) or it is recent.
function ghostBadge(task) {
  const entry = taskMetaFor(task);
  if (entry.lastActivity == null) return null;
  const idleSec = Math.floor(Date.now() / 1000) - entry.lastActivity;
  if (idleSec <= 15 * 60) return null;
  const span = document.createElement("span");
  span.className = "task-card__idle";
  span.textContent = "(hareketsiz " + Math.floor(idleSec / 60) + "dk)";
  return span;
}

// renderTaskUsageLine renders "X tokens · Y tool uses" for subagent tasks
// once /api/tasks/{id}/meta resolves non-null fields. Returns null (no line)
// when the task isn't a subagent or the meta hasn't resolved to any data —
// graceful degradation, never fabricated numbers.
function renderTaskUsageLine(task) {
  if (task.type !== "subagent") return null;
  const entry = taskMetaFor(task);
  if (entry.tokens == null && entry.toolUses == null) return null;

  const parts = [];
  if (entry.tokens != null) parts.push(fmtTokens(entry.tokens) + " tokens");
  if (entry.toolUses != null) parts.push(entry.toolUses + " tool uses");

  const p = document.createElement("p");
  p.className = "task-card__usage";
  p.textContent = parts.join(" · ");
  return p;
}

// taskMetaFor returns the cached meta entry for task, kicking off a fetch the
// first time this task id is seen and again whenever ended_at changes (so a
// task that finishes after its first render gets a fresh count).
function taskMetaFor(task) {
  const endedKey = task.ended_at || "";
  let entry = taskMetaCache.get(task.id);
  if (!entry || entry.endedAt !== endedKey) {
    entry = {
      endedAt: endedKey,
      tokens: null, toolUses: null,
      name: null, lastActivity: null,
      agents: null, agentRows: null, truncated: false,
      status: "idle",
    };
    taskMetaCache.set(task.id, entry);
  }
  if (entry.status === "idle") {
    entry.status = "loading";
    fetchTaskMeta(task.id, entry);
  }
  // A running card's ended_at never changes, so the endedAt-keyed cache above
  // would freeze its token count at the first fetch. Track it for the 30s sweep
  // (refreshRunningMeta) so live counts keep advancing.
  if (task.status === "running") runningMetaIds.add(task.id);
  return entry;
}

async function fetchTaskMeta(id, entry) {
  await loadTaskMetaInto(id, entry);
  render(lastState);
}

// loadTaskMetaInto fetches /api/tasks/{id}/meta and fills entry in place. It
// does NOT re-render, so a batched sweep can update many entries and render
// once (see refreshRunningMeta). Failures leave the prior values untouched.
async function loadTaskMetaInto(id, entry) {
  try {
    const resp = await fetch("/api/tasks/" + encodeURIComponent(id) + "/meta");
    if (resp.ok) {
      const data = await resp.json();
      entry.tokens = typeof data.tokens === "number" ? data.tokens : null;
      entry.toolUses = typeof data.tool_uses === "number" ? data.tool_uses : null;
      entry.name = typeof data.name === "string" ? data.name : null;
      entry.lastActivity = typeof data.last_activity_unix === "number" ? data.last_activity_unix : null;
      entry.agents = typeof data.agents === "number" ? data.agents : null;
      entry.agentRows = Array.isArray(data.agent_rows) ? data.agent_rows : null;
      entry.truncated = data.truncated === true;
    }
  } catch (e) { /* ignore — line simply stays hidden */ }
  entry.status = "done";
}

// refreshRunningMeta re-fetches /meta for every running card currently on
// screen (a running task's tokens/tool-uses/last-activity keep advancing while
// ended_at stays empty). One timer sweeps them all and re-renders once — no
// per-card timer, no fetch storm.
function refreshRunningMeta() {
  const fetches = [];
  for (const id of runningMetaIds) {
    const entry = taskMetaCache.get(id);
    if (entry) fetches.push(loadTaskMetaInto(id, entry));
  }
  if (fetches.length === 0) return;
  Promise.allSettled(fetches).then(() => render(lastState));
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
  // Never a bare id as the primary label, and never an ambiguous one either:
  // title (≤48) when present; else the project leaf plus a short id, so two
  // title-less sessions in the same project stay distinguishable. Mirrors
  // renderSessionGroupHeader / the TUI's sessionFallbackLabel.
  const titleText = clip(sanitizeTitle(s.title), 48);
  if (titleText) {
    title.textContent = titleText;
  } else {
    const leaf = document.createElement("span");
    leaf.className = "session-group__leaf";
    leaf.textContent = projectFolder(s.project) || "session";
    title.append(leaf);
    const sid = document.createElement("span");
    sid.className = "session-group__id";
    sid.textContent = " " + shortId(s.id);
    title.append(sid);
  }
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
  // The session header duration is a live "since last activity" ticker. An
  // ended session accrues no further activity, so pin its end to last_activity
  // — updateDurations then treats it as frozen instead of climbing against the
  // wall clock forever. Live sessions keep ticking (no dataset.end).
  if (s.status === "ended") {
    dur.dataset.end = String(parseTS(s.last_activity));
  }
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
    for (const t of s.tasks) {
      list.append(renderTask(t));
      // The nested state folds workflow-subagent children out of the top-level
      // task list (they ride on the workflow's `children`). Surface them again
      // in the Oturumlar view as indented, read-only rows so the session's
      // agents are not silently missing here. Each child row keeps the same
      // click-to-open-output behavior as any other task row.
      if (t.type === "workflow" && Array.isArray(t.children)) {
        for (const child of t.children) list.append(renderTask(child, true));
      }
    }
    card.append(list);
  }
  return card;
}

function renderTask(t, indented) {
  const li = document.createElement("li");
  const btn = document.createElement("button");
  btn.className = indented ? "task task--child" : "task";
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

// lastChildEnd returns the latest ended_at timestamp (ms since epoch) among a
// workflow's bound children, or null if none have ended yet. Used to freeze a
// running workflow card's elapsed display once children_done (see
// internal/nest and internal/api/nest.go) even though the task itself is
// still "running".
function lastChildEnd(children) {
  if (!Array.isArray(children)) return null;
  let max = null;
  for (const c of children) {
    if (isZeroTS(c.ended_at)) continue;
    const t = parseTS(c.ended_at);
    if (max === null || t > max) max = t;
  }
  return max;
}

function updateDurations() {
  const now = Date.now();
  for (const d of document.querySelectorAll(".dur")) {
    const start = Number(d.dataset.start) || 0;
    if (start === 0) { d.textContent = ""; continue; }
    const finished = Boolean(d.dataset.end);
    const end = finished ? Number(d.dataset.end) : now;
    d.textContent = fmtDur(end - start, finished);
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
setInterval(refreshRunningMeta, RUNNING_META_REFRESH_MS);
