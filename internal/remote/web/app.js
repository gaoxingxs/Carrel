// The phone page: pairs through the link's fragment, keeps the device's key,
// shows Carrel's agents as Carrel sends them, and one agent at a time to
// read and answer; push alerts where the page is on HTTPS.
import { connect, REMOVED, STOPPED } from "./client.js";
import { newKey, publicKey, b64url, unb64url } from "./noise.js";
import { WORDS } from "./words.js";
import { Detail } from "./detail.js";
import { agentState } from "./status.js";
import { DeviceDirectory, pairingLink } from "./devices.js";
import { DeviceScanner } from "./device-scan.js";
import { ViewState } from "./view-state.js";
import { SessionClient, sessionTree } from "./session-client.js";
import { notificationTarget } from "./notification.js";
import { PhonePush } from "./push.js";
import { el, store } from "./dom.js";

let words = WORDS[store.get("carrel.lang")] || (navigator.language.startsWith("zh") ? WORDS.zh : WORDS.en);
const main = document.getElementById("main");
const hostEl = document.getElementById("host");
const linkEl = document.getElementById("link");
const bellEl = document.getElementById("bell");
const toastEl = document.getElementById("toast");
const tabbarEl = document.getElementById("tabbar");

// The link carries Carrel's key and a pairing code in its fragment, which
// the browser never sends; an alert's link, the agent to open and maybe the
// answer to give. Either leaves the address bar before anything else.
let code = null;
let pending = null; // { id, key, fp }: open this agent, and answer, once shown
let devices = null;
let serverKey = null;
let deviceError = null;
let currentHostName = "Carrel";
try { devices = new DeviceDirectory(localStorage, location.origin); }
catch (error) { deviceError = error; }
function readFragment() {
  const hash = location.hash;
  // Clear before parsing or connecting, including malformed fragments.
  if (hash) history.replaceState(history.state, "", location.pathname + location.search);
  const frag = new URLSearchParams(hash.slice(1));
  try {
    if (!devices) return;
    const received = devices.receive(hash);
    serverKey = received.key;
    code = received.code;
  } catch (error) {
    deviceError = error;
    return;
  }
  if (frag.get("a")) pending = { id: frag.get("a"), key: frag.get("key"), fp: frag.get("fp"), hostId: frag.get("h"), epoch: frag.get("epoch"), runId: frag.get("run") };
}
readFragment();
let viewState = null;
let savedView = null;
try {
  if (serverKey) {
    viewState = new ViewState(localStorage, serverKey);
    savedView = viewState.view();
  }
} catch (error) { deviceError = error; }
let restoreView = true;
addEventListener("hashchange", () => {
  const frag = new URLSearchParams(location.hash.slice(1));
  // A pairing link opened where the page is open already only changes the
  // fragment: start over with it, as a new page would.
  if (frag.has("k") || frag.has("d")) {
    location.reload();
    return;
  }
  readFragment();
  openPending();
});
navigator.serviceWorker?.addEventListener("message", (ev) => {
  if (ev.data?.type !== "carrel-open" || typeof ev.data.hash !== "string") return;
  if (location.hash !== ev.data.hash) location.hash = ev.data.hash;
  else { readFragment(); openPending(); }
});

function renderDevices() {
  hostEl.setAttribute("aria-label", words.device);
  document.getElementById("add-device").setAttribute("aria-label", words.addDevice);
  document.getElementById("save-device").setAttribute("aria-label", words.saveDevice);
  const entries = devices?.entries || [];
  const current = entries.find(e => e.endpoint === location.origin && e.key === serverKey);
  document.getElementById("save-device").hidden = !current;
  hostEl.replaceChildren();
  if (!current) hostEl.append(new Option(currentHostName, ""));
  for (const entry of entries) {
    const option = new Option(entry.name || new URL(entry.endpoint).host, entry.id);
    option.selected = entry === current;
    hostEl.append(option);
  }
}

function leaveDevice() {
  saveView();
  scanner.stop();
  leaving = true;
  connectionGeneration++;
  opening = false;
  clearTimeout(timer);
  clearInterval(pinger);
  if (detail) detail.suspend();
  sessions?.disconnect();
  if (link) {
    link.send({ t: "close" });
    link.send({ t: "visible", on: false });
    link.close();
    link = null;
  }
  setLink("off");
}

function navigateDevice(target, pairingCode = null) {
  const url = devices.navigation(target, pairingCode);
  // Keep this page and its draft if storage is full or unavailable.
  if (!saveView()) throw new Error("deviceStateFailed");
  leaveDevice();
  location.assign(url);
}

hostEl.addEventListener("change", () => {
  const target = devices?.entries.find(e => e.id === hostEl.value);
  if (!target || target.endpoint === location.origin && target.key === serverKey) return;
  try { navigateDevice(target); }
  catch (error) { toast(words[error.code || error.message] || words.deviceDirectoryInvalid); renderDevices(); }
});

const entryDialog = document.getElementById("entry-dialog");
const entryURL = document.getElementById("entry-url");
document.getElementById("save-device").addEventListener("click", () => {
  document.getElementById("entry-title").textContent = words.saveDevice;
  document.getElementById("entry-hint").textContent = words.saveDeviceHint;
  document.getElementById("entry-copy").textContent = words.copyDevice;
  document.getElementById("entry-share").textContent = words.shareDevice;
  document.getElementById("entry-share").hidden = !navigator.share;
  document.getElementById("entry-close").textContent = words.closeDevice;
  entryURL.value = location.origin + "/#k=" + serverKey;
  entryURL.setAttribute("aria-label", words.device);
  entryDialog.showModal();
  entryURL.select();
});
document.getElementById("entry-close").addEventListener("click", () => entryDialog.close());
document.getElementById("entry-copy").addEventListener("click", async () => {
  try { await navigator.clipboard.writeText(entryURL.value); toast(words.deviceCopied); }
  catch { entryURL.focus(); entryURL.select(); toast(words.deviceCopyManually); }
});
document.getElementById("entry-share").addEventListener("click", async () => {
  try { await navigator.share({ title: currentHostName + " · Carrel", url: entryURL.value }); }
  catch (error) { if (error.name !== "AbortError") toast(words.deviceCopyManually); }
});

const deviceDialog = document.getElementById("device-dialog");
function showDeviceError(error) {
  const message = document.getElementById("device-error");
  const key = error?.code || error?.message;
  message.textContent = words[key] || words.deviceCameraUnavailable;
  message.hidden = false;
}
const scanner = new DeviceScanner(document.getElementById("device-camera"), link => {
  document.getElementById("device-link").value = link;
  document.getElementById("device-error").hidden = true;
}, showDeviceError);
document.getElementById("device-scan").addEventListener("click", () => scanner.camera());
document.getElementById("device-image").addEventListener("click", () => document.getElementById("device-image-file").click());
document.getElementById("device-image-file").addEventListener("change", event => {
  const file = event.target.files[0];
  event.target.value = "";
  if (file) scanner.image(file);
});
deviceDialog.addEventListener("close", () => scanner.stop());
document.getElementById("add-device").addEventListener("click", () => {
  document.getElementById("device-title").textContent = words.addDevice;
  document.getElementById("device-link-label").textContent = words.pairingLink;
  document.getElementById("device-cancel").textContent = words.cancelDevice;
  document.getElementById("device-connect").textContent = words.connectDevice;
  document.getElementById("device-scan").textContent = words.scanDevice;
  document.getElementById("device-image").textContent = words.imageDevice;
  document.getElementById("device-link").value = "";
  document.getElementById("device-error").hidden = true;
  deviceDialog.showModal();
  document.getElementById("device-link").focus();
});
document.getElementById("device-cancel").addEventListener("click", () => deviceDialog.close());
document.getElementById("device-connect").addEventListener("click", () => {
  try {
    if (!devices) throw deviceError;
    const { target, code } = pairingLink(document.getElementById("device-link").value);
    navigateDevice(target, code);
    deviceDialog.close();
  } catch (error) {
    const message = document.getElementById("device-error");
    message.textContent = words[error?.code || error?.message] || words.deviceDirectoryInvalid;
    message.hidden = false;
  }
});

// The device's own key, made once and kept on this device.
let device;
{
  const kept = store.get("carrel.device");
  try {
    if (kept) device = { secret: unb64url(kept), public: publicKey(unb64url(kept)) };
  } catch {}
  if (!device) {
    device = newKey();
    store.set("carrel.device", b64url(device.secret));
  }
}

function label() {
  const ua = navigator.userAgent;
  const os = /iPhone/.test(ua) ? "iPhone" : /iPad/.test(ua) ? "iPad" : /Android/.test(ua) ? "Android" : /Mac OS X/.test(ua) ? "Mac" : /Windows/.test(ua) ? "Windows" : /Linux/.test(ua) ? "Linux" : "";
  const browser = /EdgA?\//.test(ua) ? "Edge" : /CriOS|Chrome\//.test(ua) ? "Chrome" : /FxiOS|Firefox\//.test(ua) ? "Firefox" : /Safari\//.test(ua) ? "Safari" : "";
  return [os, browser].filter(Boolean).join(" · ") || "Browser";
}

let toastTimer = 0;
function toast(text) {
  toastEl.textContent = text;
  toastEl.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (toastEl.hidden = true), 3500);
}

let board = null;
let legacyBoard = null;
let sessions = null;
try { sessions = new SessionClient({ state: viewState, send, changed: sessionsChanged, error: key => toast(words[key] || key), preview: showStopPreview }); }
catch (error) { deviceError = error; }
let notice = null;
// view is the board's list in front: "agents", or "projects"; project the
// project opened from it, null for the list.
let view = savedView?.view || (store.get("carrel.view") === "projects" ? "projects" : "agents");
let project = savedView?.project || null;
// launching is what the phone asked to start, { project, agent }, until
// Carrel says it started or why not.
let launching = null;
const createAgents = new Map();
// detail is the agent shown, null for the board.
let detail = null;
// role is this device's: "" answers agents, "watch" only watches them.
let role = "";
const canAnswer = () => role === "";

function sessionEntry(id) { return sessions?.entries.find(e => e.kind === "session" && e.id === id); }
function sessionsChanged() {
  if (sessions?.ready && legacyBoard) {
    const projects = sessions.entries.filter(e => e.kind === "project");
    const agents = sessions.entries.filter(e => e.kind === "session").map(e => {
      const old = legacyBoard.agents.find(a => a.id === e.terminalId || a.id === e.id) || {};
      return { ...old, id: e.id, name: e.name, agent: e.agent, shell: e.agent === "Shell", projectId: e.project,
        project: projects.find(p => p.id === e.project)?.name || "", runId: e.runId, terminalId: e.terminalId,
        lifecycle: e.state, terminal: e.terminal, resume: e.resume, parent: e.parent, checkout: e.checkout,
        capabilities: { ...old.capabilities, conversation: e.chat }, group: old.group ?? 2,
        state: old.state || "idle", since: old.since || e.updated || Date.now(),
        title: e.state === "stopped" ? words.sessionStopped : old.title };
    });
    board = { ...legacyBoard, projects, agents };
  }
  renderOperation();
  render();
  openPending();
  restoreSavedView();
}

function renderOperation() {
  const box = document.getElementById("operation-status");
  if (!box) return;
  box.replaceChildren();
  const p = sessions?.pending;
  box.hidden = !p;
  if (!p) return;
  box.append(el("span", "", (words.operationStates[p.state] || p.state) + (p.error ? " · " + (words[p.error] || p.error) : "")));
  if (p.state === "succeeded" && sessionEntry(p.sessionId)) {
    const open = el("button", "", words.openSession); open.onclick = () => openAgent(p.sessionId); box.append(open);
  }
  if (["succeeded", "failed", "unknown"].includes(p.state)) {
    const reviewed = el("button", "", words.sendReviewed); reviewed.onclick = () => sessions.review(); box.append(reviewed);
  }
}

function showStopPreview(p, scope) {
  const dialog = document.getElementById("stop-dialog");
  document.getElementById("stop-title").textContent = currentHostName + " · " + p.name;
  document.getElementById("stop-description").textContent = words.stopScope;
  const list = document.getElementById("stop-scope"); list.replaceChildren();
  for (const child of scope) if (child.sessionId !== p.id) list.append(el("li", "", child.name + (child.outliveParent ? " · " + words.keepsRunning : "")));
  const cancel = document.getElementById("stop-cancel"), confirm = document.getElementById("stop-confirm");
  cancel.textContent = words.cancelDevice; cancel.onclick = () => dialog.close();
  confirm.textContent = words.stopSession;
  confirm.onclick = () => {
    dialog.close();
    const e = sessionEntry(p.id);
    if (sessions.epoch === p.epoch && e?.runId === p.runId) sessions.submit({ action: "stop", sessionId: p.id, runId: p.runId });
  };
  dialog.showModal();
}

const legacyStreams = new Set();
function sendDetail(msg) {
  if (!link || leaving) return false;
  const capability = msg.t === "open" ? "chat-stream/1" : msg.t === "term" ? "terminal-stream/1" : null;
  if (capability && !sessions?.supports(capability)) {
    if (legacyStreams.has(capability)) {
      // Unlabelled legacy output cannot be assigned to a reopened view. End
      // this connection before opening another stream, even for the same ID.
      const previous = link;
      link = null; connectionGeneration++; clearInterval(pinger);
      sessions?.disconnect(); detail?.suspendTerm(); setLink("off");
      previous.close(); queueMicrotask(open);
      return false;
    }
    legacyStreams.add(capability);
  }
  return sessions ? sessions.sendDetail(msg) : send(msg);
}
// prompts are the menus the agents that need the person show, by agent;
// asked, the state each was asked for in, so a menu is asked for once.
const prompts = new Map();
const asked = new Map();

function ago(ms) {
  const s = Math.max(0, (Date.now() - ms) / 1000);
  if (s < 60) return words.now;
  if (s < 3600) return words.ago(Math.floor(s / 60), "m");
  if (s < 86400) return words.ago(Math.floor(s / 3600), "h");
  return words.ago(Math.floor(s / 86400), "d");
}

function send(msg) {
  return link && !leaving ? link.send(msg) : false;
}

function saveView() {
  try {
    if (detail) {
      if (!detail.saveDraft()) return false;
      viewState?.saveSession(detail.id, { tab: detail.tab, scroll: detail.restoreScroll ?? detail.chatEl.scrollTop });
    }
    viewState?.saveView({ view, project, agent: detail?.id, tab: detail?.tab, scroll: detail?.restoreScroll ?? detail?.chatEl.scrollTop });
    return true;
  } catch (error) { toast(words[error.message] || words.deviceStateFailed); return false; }
}

function answer(id, key, fp) {
  sendDetail({ t: "answer", id, key, fp });
}

function openAgent(id, { tab, fresh, replace = false } = {}) {
  let kept;
  try { kept = viewState?.session(id); }
  catch (error) { toast(words.deviceStateFailed); return; }
  closeAgent();
  const a = board && board.agents.find((x) => x.id === id);
  if (a && a.shell) tab = "term";
  try {
    detail = new Detail({ id, words, send: sendDetail, answer, tab: tab || kept?.tab, fresh,
      state: viewState, scroll: kept?.scroll, onStateError: () => toast(words.deviceStateFailed),
      onBack: () => history.back() });
  } catch (error) { toast(words.deviceStateFailed); render(); return; }
  detail.setTerminalTheme(board?.terminalTheme);
  detail.protocol = sessions?.capabilities || [];
  detail.onLifecycle = () => { const e = sessionEntry(id); if (!e) return; if (e.state === "running") sessions.previewStop(e); else if (e.state === "stopped") sessions.submit({ action: e.resume, sessionId: e.id }); };
  detail.setRole(canAnswer());
  detail.setPrompt(prompts.get(id) || null);
  document.body.classList.add("in-detail");
  tabbarEl.hidden = true;
  main.replaceChildren(detail.element);
  detail.update(a, linkEl.dataset.state);
  if (link) detail.reopen();
  const state = { agent: id, project };
  if (replace) history.replaceState(state, "");
  else history.pushState(state, "");
  saveView();
}

function closeAgent() {
  if (!detail) return;
  saveView();
  detail.close();
  detail = null;
  document.body.classList.remove("in-detail");
}

addEventListener("popstate", (ev) => {
  const st = ev.state || {};
  if (detail && !st.agent) closeAgent();
  project = st.project || null;
  if (st.agent && (!detail || detail.id !== st.agent)) {
    if (board && link) openAgent(st.agent, { replace: true });
    else { savedView = { ...st, view }; restoreView = true; }
  }
  render();
  saveView();
});

// openPending opens the agent an alert named, once the board shows it, and
// gives the answer its button chose.
function openPending() {
  if (!pending || !board || !link) return;
  if (sessions?.supports("directory/1") && !sessions.ready) return;
  const target = notificationTarget(pending, sessions, board.agents, canAnswer());
  pending = null;
  if (target.id && (!detail || detail.id !== target.id)) openAgent(target.id);
  if (target.error) toast(words[target.error]);
  if (target.answer) sendDetail({ t: "answer", ...target.answer });
}

function render() {
  if (detail) {
    detail.setTerminalTheme(board?.terminalTheme);
    detail.operationEnabled = !!sessions?.canOperate() && !sessions.stop;
    detail.update(board && board.agents.find((a) => a.id === detail.id), linkEl.dataset.state);
    return;
  }
  if (!board) return;
  if (project) renderProject();
  else if (view === "projects") renderProjects();
  else renderBoard();
  renderTabbar();
}

// askPrompts asks for the menus of the agents that newly need the person.
function askPrompts() {
  const need = new Set();
  for (const a of board.agents) {
    if (a.group !== 0) continue;
    need.add(a.id);
    const key = a.state + "|" + a.kind + "|" + a.since;
    if (asked.get(a.id) !== key) {
      asked.set(a.id, key);
      sendDetail({ t: "prompt", id: a.id });
    }
  }
  for (const id of [...prompts.keys()]) if (!need.has(id)) prompts.delete(id);
  for (const id of [...asked.keys()]) if (!need.has(id)) asked.delete(id);
}

function choices(a) {
  const p = prompts.get(a.id);
  if (!p || !canAnswer()) return null;
  const list = el("div", "choices");
  for (const o of p.options) {
    const b = el("button", "choice", o.label);
    b.onclick = (ev) => {
      ev.stopPropagation();
      for (const x of list.children) x.disabled = true;
      answer(a.id, o.key, p.fp);
    };
    list.append(b);
  }
  return list;
}

// agentCard is an agent, or a terminal, on a list: its state, its name,
// what it does or asks, where; a tap opens it.
function agentCard(a) {
  // A card is no button: its menu's choices are buttons inside it.
  const card = el("article", "card");
  card.tabIndex = 0;
  card.setAttribute("role", "button");
  card.dataset.state = agentState(a);
  card.onclick = () => openAgent(a.id);
  card.onkeydown = (ev) => {
    if ((ev.key === "Enter" || ev.key === " ") && ev.target === card) {
      ev.preventDefault();
      openAgent(a.id);
    }
  };
  const text = el("div", "text");
  text.append(el("div", "name", a.name));
  if (a.group === 0 && a.status) text.append(el("div", "status", a.status));
  else if (a.title) text.append(el("div", "doing", a.title));
  const where = project ? (a.agent !== a.name ? a.agent : "") : [a.project, a.agent !== a.name ? a.agent : ""].filter(Boolean).join(" · ");
  if (where) text.append(el("div", "where", where));
  const c = a.group === 0 && choices(a);
  if (c) text.append(c);
  const time = el("time", "", ago(a.since));
  time.dateTime = new Date(a.since).toISOString();
  time.dataset.since = String(a.since);
  card.append(el("span", "state"), text, time);
  return card;
}

function section(title, list, group) {
  const s = el("section", "group");
  if (group != null) s.dataset.group = group;
  const h = el("h2");
  h.append(el("span", "", title), el("span", "count", String(list.length)));
  s.append(h);
  for (const a of list) s.append(agentCard(a));
  return s;
}

function renderNotice() {
  if (!notice) return null;
  const bar = el("div", "notice");
  bar.append(el("span", "", notice));
  if (!link && !opening) {
    const b = el("button", "notice-retry", words.retry);
    b.type = "button";
    b.onclick = () => {
      attempt = 0;
      notice = "";
      open();
    };
    bar.append(b);
  }
  return bar;
}

function renderBoard() {
  main.replaceChildren();
  const bar = renderNotice();
  if (bar) main.append(bar);
  const agents = board.agents.filter((a) => !a.shell);
  const shells = board.agents.filter((a) => a.shell);
  if (!agents.length && !shells.length) {
    const empty = el("div", "empty", words.none);
    if (board.projects.length && canAnswer()) {
      const b = el("button", "", words.projectsTab);
      b.onclick = () => setView("projects");
      empty.append(b);
    }
    main.append(empty);
    return;
  }
  for (let g = 0; g < 3; g++) {
    const list = agents.filter((a) => a.group === g && a.lifecycle !== "stopped");
    if (list.length) main.append(section(words.groups[g], list, g));
  }
  const activeShells = shells.filter(a => a.lifecycle !== "stopped");
  if (activeShells.length) main.append(section(words.terminals, activeShells));
  const stopped = board.agents.filter(a => a.lifecycle === "stopped");
  if (stopped.length) main.append(section(words.sessionHistory, stopped));
}

// renderProjects lists the projects: each with what runs in it.
function renderProjects() {
  main.replaceChildren();
  const bar = renderNotice();
  if (bar) main.append(bar);
  if (!board.projects.length) {
    main.append(el("div", "empty", words.noProjects));
    return;
  }
  const list = el("section", "group projects");
  for (const p of board.projects) {
    const running = board.agents.filter((a) => a.projectId === p.id);
    const row = el("button", "project");
    const text = el("div", "text");
    text.append(el("div", "name", p.name));
    text.append(el("div", "where", [p.branch, shortPath(p.path)].filter(Boolean).join(" · ")));
    const marks = el("div", "marks");
    const marked = running.map((a) => agentState(a, true)).filter((state) => state !== "idle");
    for (const state of marked.slice(0, 5)) {
      const m = el("span", "mark-dot");
      m.dataset.state = state;
      marks.append(m);
    }
    if (marked.length > 5) marks.append(el("span", "more", "+" + (marked.length - 5)));
    row.append(text, marks, el("span", "chev", "›"));
    row.onclick = () => openProject(p.id);
    list.append(row);
  }
  main.append(list);
}

// shortPath is a folder by its last two names.
function shortPath(path) {
  const parts = String(path || "").split(/[\/]/).filter(Boolean);
  return parts.length > 2 ? "…/" + parts.slice(-2).join("/") : parts.join("/");
}

function openProject(id) {
  project = id;
  history.pushState({ project: id }, "");
  render();
  scrollTo(0, 0);
}

// renderProject is one project: what to start in it, then what runs there.
function renderProject() {
  const p = board.projects.find((x) => x.id === project);
  if (!p) {
    project = null;
    render();
    return;
  }
  main.replaceChildren();
  const head = el("header", "phead");
  const back = el("button", "back", "‹");
  back.setAttribute("aria-label", words.back);
  back.onclick = () => history.back();
  const title = el("div", "ptitle");
  title.append(el("div", "name", p.name), el("div", "where", [p.branch, p.path].filter(Boolean).join(" · ")));
  head.append(back, title);
  main.append(head);
  if (sessions?.ready) {
    for (const checkout of sessions.entries.filter(e => e.kind === "checkout" && e.project === p.id)) {
      const sectionEl = el("section", "group");
      sectionEl.append(el("h2", "", checkout.name));
      const create = el("div", "device-actions");
      const agent = el("select"); agent.setAttribute("aria-label", words.chooseAgent);
      for (const name of checkout.launch || []) agent.append(new Option(name === "Shell" ? words.shell : name, name));
      if ((checkout.launch || []).includes(createAgents.get(checkout.id))) agent.value = createAgents.get(checkout.id);
      agent.onchange = () => createAgents.set(checkout.id, agent.value);
      const start = el("button", "", words.newSession);
      start.disabled = !sessions.canOperate() || checkout.missing || !agent.options.length;
      start.onclick = () => sessions.submit({ action: "create", project: checkout.project, checkout: checkout.id, agent: agent.value });
      create.append(agent, start); sectionEl.append(create);
      const list = board.agents.filter(a => a.checkout === checkout.id);
      for (const { entry, depth } of sessionTree(list)) {
        const card = agentCard(entry);
        card.style.marginInlineStart = Math.min(depth, 5) * 12 + "px";
        sectionEl.append(card);
      }
      main.append(sectionEl);
    }
    return;
  }
  if (canAnswer()) {
    const start = el("section", "group");
    start.append(el("h2", "", words.start));
    const grid = el("div", "launch");
    for (const agent of ["", ...board.launch]) {
      const b = el("button", "launcher");
      const busy = launching && launching.project === p.id && launching.agent === agent;
      b.disabled = !!launching || linkEl.dataset.state !== "on";
      b.classList.toggle("busy", busy);
      const glyph = el("span", "glyph", agent ? agent[0] : ">_");
      if (!agent) glyph.classList.add("shell");
      b.append(glyph, el("span", "label", busy ? words.starting : agent || words.shell));
      b.onclick = () => launch(p.id, agent);
      grid.append(b);
    }
    start.append(grid);
    main.append(start);
  }
  const running = board.agents.filter((a) => a.projectId === p.id);
  if (running.length) main.append(section(words.running, running));
  else main.append(el("div", "hint", words.nothingRunning));
}

// launch asks Carrel to start a terminal, with agent in it or a shell, in
// a project; the terminal opens once Carrel says it started.
function launch(projectID, agent) {
  if (launching || !send({ t: "launch", project: projectID, agent })) return;
  launching = { project: projectID, agent };
  render();
  // An answer that never comes frees the buttons.
  setTimeout(() => {
    if (launching && launching.project === projectID && launching.agent === agent) {
      launching = null;
      render();
    }
  }, 15000);
}

function setView(v) {
  view = v;
  project = null;
  store.set("carrel.view", v);
  render();
  scrollTo(0, 0);
}

function renderTabbar() {
  tabbarEl.hidden = !board || !!detail || !!project;
  for (const b of tabbarEl.querySelectorAll("button")) {
    const on = b.dataset.view === view;
    b.classList.toggle("on", on);
    b.setAttribute("aria-current", on ? "page" : "false");
    b.querySelector(".label").textContent = b.dataset.view === "projects" ? words.projectsTab : words.agentsTab;
  }
  const need = board ? board.agents.filter((a) => a.group === 0).length : 0;
  const badge = tabbarEl.querySelector(".badge");
  badge.hidden = !need;
  badge.textContent = String(need);
}
for (const b of tabbarEl.querySelectorAll("button")) b.onclick = () => setView(b.dataset.view);

function screen(text, { spinner = false, retry = false } = {}) {
  board = null;
  closeAgent();
  tabbarEl.hidden = true;
  const box = el("div", "screen");
  if (spinner) box.append(el("div", "spinner"));
  box.append(el("p", "", text));
  if (retry) {
    const b = el("button", "", words.retry);
    b.onclick = () => {
      attempt = 0;
      open();
    };
    box.append(b);
  }
  main.replaceChildren(box);
}

function setLink(state) {
	if (state !== "on") notifications.disconnect();
  linkEl.dataset.state = state;
  // A board kept while the connection is down dims: it may be out of date.
  document.body.dataset.link = state;
  if (detail) render();
}

let link = null;
let attempt = 0;
let timer = 0;
let pinger = 0;
let opening = false;
let connectionGeneration = 0;
let leaving = false;

function onMessage(m) {
  if (notifications.receive(m)) return;
  if (sessions?.receive(m)) return;
  if (sessions?.ready && !sessions.supports("terminal-stream/1") && m.id) {
    const e = sessions.entries.find(e => e.kind === "session" && e.terminalId === m.id);
    if (e) m = { ...m, id: e.id };
  }
  switch (m.t) {
    case "board":
      legacyBoard = m;
      board = m;
      sessionsChanged();
      askPrompts();
      return;
    case "prompt":
      if (m.prompt) prompts.set(m.id, m.prompt);
      else prompts.delete(m.id);
      if (detail && detail.id === m.id) detail.setPrompt(m.prompt || null);
      else if (!detail) render();
      return;
    case "answered":
      // The menu goes; the board says what the agent does next.
      prompts.delete(m.id);
      asked.delete(m.id);
      if (detail && detail.id === m.id) detail.setPrompt(null);
      else render();
      return;
    case "launched":
      launching = null;
      if (!m.id) return;
      // Back from the terminal comes to the project it started in.
      openAgent(m.id, { tab: "term", fresh: true });
      return;
    case "role":
      role = m.role || "";
      if (sessions) { sessions.role = role; sessionsChanged(); }
      if (detail) detail.setRole(canAnswer());
      render();
      return;
    case "error":
      if (launching) {
        launching = null;
        render();
      }
      if (m.code === "changed") toast(words.changed);
      else if (m.code === "watch_only") toast(words.watchOnly);
      else if (m.error) toast(m.error);
      return;
  }
  if (detail && (m.id === detail.id || !sessions?.supports("terminal-stream/1") && m.id === sessionEntry(detail.id)?.terminalId)) detail.onMessage(m);
}

function onClose(closeCode) {
  link = null;
  sessions?.disconnect();
  if (detail) detail.suspendTerm();
  clearInterval(pinger);
  setLink("off");
  if (closeCode === REMOVED) {
    screen(words.removed);
    return;
  }
  if (closeCode === STOPPED) {
    notice = words.stopped;
    if (board) render();
    else screen(words.stopped, { retry: true });
    return;
  }
  retry();
}

function retry() {
  clearTimeout(timer);
  const base = [1, 2, 4, 8, 15][Math.min(attempt++, 4)] * 1000;
  const delay = Math.round(base * (0.8 + Math.random() * 0.4));
  if (attempt > 2 && !notice) notice = words.offline;
  if (board) render();
  else if (attempt > 2) screen(notice, { retry: true });
  timer = setTimeout(open, delay);
}

async function open() {
  clearTimeout(timer);
  if (opening || link || leaving) return;
  if (deviceError) {
    setLink("off");
    screen(words[deviceError.code || deviceError.message] || words.deviceDirectoryInvalid);
    return;
  }
  const server = serverKey;
  if (!server) {
    setLink("off");
    screen(words.scan);
    return;
  }
  opening = true;
  setLink("connecting");
  if (!board) screen(code ? words.pairing : words.connecting, { spinner: true });
  const url = (location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/ws";
  const hello = { v: 1, label: label(), capabilities: ["identity/1", "directory/1", "history/1", "operations/1", "chat-stream/1", "messages/1", "terminal-stream/1", "terminal-size/1", "push-status-v1"] };
  if (code) hello.code = code;
  const generation = ++connectionGeneration;
  try {
    const connected = await connect({ url, server: unb64url(server), device, hello,
      onMessage: (m) => { if (generation === connectionGeneration && !leaving) onMessage(m); },
      onClose: (closeCode) => { if (generation === connectionGeneration && !leaving) onClose(closeCode); },
    });
    if (generation !== connectionGeneration || leaving) { connected.close(); return; }
    link = connected;
  } catch (err) {
    if (generation !== connectionGeneration || leaving) return;
    opening = false;
    if (err.code) {
      // Carrel answered and said no: trying again changes nothing.
      code = null;
      setLink("off");
      screen(words[err.code] || words.not_paired);
      return;
    }
    if (err.closeCode === 1008) {
      setLink("off");
      screen(words.handshake);
      return;
    }
    retry();
    return;
  }
  opening = false;
  code = null;
  attempt = 0;
  notice = null;
  const w = link.welcome;
  words = WORDS[w.lang] || WORDS.en;
  store.set("carrel.lang", w.lang || "en");
  document.documentElement.lang = w.lang === "zh" ? "zh-CN" : "en";
  currentHostName = w.name || "Carrel";
  try { devices.confirm(server, currentHostName); }
  catch (error) {
    deviceError = error;
    leaveDevice();
    screen(words[error.code] || words.deviceDirectoryInvalid);
    return;
  }
  renderDevices();
  document.title = w.name ? w.name + " · Carrel" : "Carrel";
  role = w.role || "";
  legacyStreams.clear();
  sessions?.connect(w);
  notifications.connect(w);
  setLink("on");
  link.send({ t: "visible", on: !document.hidden });
  // Menus are asked for again on this connection.
  asked.clear();
  if (detail) {
    detail.protocol = sessions?.capabilities || [];
    detail.setRole(canAnswer());
    detail.reopen();
  }
  render();
  restoreSavedView();
  clearInterval(pinger);
  pinger = setInterval(() => link && link.send({ t: "ping" }), 20000);
}

// One notification panel, with browser and server state kept separate.
const pushDialog = document.getElementById("push-dialog");
const notifications = new PhonePush({
  env: { secure: isSecureContext && location.protocol === "https:", navigator,
    Notification: window.Notification, PushManager: window.PushManager,
    matchMedia: q => matchMedia(q), origin: location.origin },
  send, changed: renderPush, storage: { getItem: k => store.get(k), setItem: (k,v) => store.set(k,v), removeItem: k => { try { localStorage.removeItem(k); } catch {} } }, storageKey: "carrel.push." + serverKey,
});
function renderPush(state) {
  bellEl.hidden = false;
  bellEl.setAttribute("aria-pressed", state.enabled ? "true" : "false");
  bellEl.setAttribute("aria-label", words.alerts);
  document.getElementById("push-title").textContent = words.alerts;
  document.getElementById("push-state").textContent = words[state.status] || words.pushFailed;
  const result = document.getElementById("push-result");
  result.hidden = !state.result;
  if (state.result) result.textContent = words["pushResult_" + state.result.state] || words.pushUnknown;
  if (state.result?.code) result.textContent += " " + (words["pushError_" + state.result.code] || words.pushFailed);
  const configure = (id, text, hidden, disabled) => {
    const b = document.getElementById(id); b.textContent = text; b.hidden = hidden; b.disabled = disabled;
  };
  configure("push-enable", words.pushEnable, state.enabled, !state.canEnable);
  configure("push-disable", words.pushDisable, !state.canDisable && !state.enabled, state.busy);
  configure("push-test", words.pushTest, !state.enabled, !state.canTest);
  configure("push-refresh", words.retry, ["alertsOn", "alertsOff"].includes(state.status), state.busy);
  configure("push-close", words.closeDevice, false, false);
}
bellEl.addEventListener("click", () => { renderPush(notifications.state()); pushDialog.showModal(); notifications.refresh(); });
document.getElementById("push-enable").onclick = () => notifications.enable();
document.getElementById("push-disable").onclick = () => notifications.disable();
document.getElementById("push-test").onclick = () => notifications.test();
document.getElementById("push-refresh").onclick = () => notifications.refresh();
document.getElementById("push-close").onclick = () => pushDialog.close();
notifications.prepare();

// Coming back to the page reconnects at once; the phone may have slept.
document.addEventListener("visibilitychange", () => {
  if (document.hidden) { scanner.stop(); saveView(); }
  if (link) link.send({ t: "visible", on: !document.hidden });
  if (detail) {
    if (document.hidden) detail.suspend();
    else if (link) {
      detail.reopen();
    }
  }
  if (!document.hidden) notifications.refresh();
  if (!document.hidden && !link) {
    attempt = 0;
    open();
  }
});
addEventListener("online", () => {
  if (!link) {
    attempt = 0;
    open();
  }
});
addEventListener("resize", () => detail && detail.fit());
addEventListener("pagehide", () => {
  leaveDevice();
});
addEventListener("pageshow", (ev) => {
  if (ev.persisted) {
    leaving = false;
    attempt = 0;
    open();
  }
});
function refreshTimes() {
  for (const t of main.querySelectorAll("time[data-since]")) {
    const since = Number(t.dataset.since);
    if (Number.isFinite(since)) t.textContent = ago(since);
  }
}
setInterval(() => !detail && board && refreshTimes(), 30000);
setInterval(() => { if (!document.hidden && !leaving) sessions?.tick(); }, 500);


for (const dlg of document.querySelectorAll("dialog.device-dialog")) {
  dlg.addEventListener("click", (ev) => {
    if (ev.target === dlg) dlg.close();
  });
}

renderDevices();
open();

function restoreSavedView() {
  if (!restoreView || !board || !link) return;
  if (sessions?.supports("directory/1") && !sessions.ready) return;
  restoreView = false;
  if (pending) { openPending(); return; }
  if (detail) return;
  const id = history.state?.agent || savedView?.agent;
  if (id && board.agents.some(a => a.id === id)) openAgent(id, { replace: !!history.state?.agent });
}
