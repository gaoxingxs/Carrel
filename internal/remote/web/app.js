// The phone page: pairs through the link's fragment, keeps the device's key,
// shows Carrel's agents as Carrel sends them, and one agent at a time to
// read and answer; push alerts where the page is on HTTPS.
import { connect, REMOVED, STOPPED } from "./client.js";
import { newKey, publicKey, b64url, unb64url } from "./noise.js";
import { WORDS } from "./words.js";
import { Detail } from "./detail.js";
import { agentState } from "./status.js";

const store = {
  get(k) {
    try {
      return localStorage.getItem(k);
    } catch {
      return null;
    }
  },
  set(k, v) {
    try {
      localStorage.setItem(k, v);
    } catch {}
  },
};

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
function readFragment() {
  const frag = new URLSearchParams(location.hash.slice(1));
  if (frag.get("k")) {
    store.set("carrel.server", frag.get("k"));
    code = frag.get("c");
  }
  if (frag.get("a")) pending = { id: frag.get("a"), key: frag.get("key"), fp: frag.get("fp") };
  if (location.hash) history.replaceState(history.state, "", location.pathname + location.search);
}
readFragment();
addEventListener("hashchange", () => {
  const frag = new URLSearchParams(location.hash.slice(1));
  // A pairing link opened where the page is open already only changes the
  // fragment: start over with it, as a new page would.
  if (frag.get("k")) {
    location.reload();
    return;
  }
  readFragment();
  openPending();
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

function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
}

let toastTimer = 0;
function toast(text) {
  toastEl.textContent = text;
  toastEl.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (toastEl.hidden = true), 3500);
}

let board = null;
let notice = null;
// view is the board's list in front: "agents", or "projects"; project the
// project opened from it, null for the list.
let view = store.get("carrel.view") === "projects" ? "projects" : "agents";
let project = null;
// launching is what the phone asked to start, { project, agent }, until
// Carrel says it started or why not.
let launching = null;
// detail is the agent shown, null for the board.
let detail = null;
// role is this device's: "" answers agents, "watch" only watches them.
let role = "";
const canAnswer = () => role !== "watch";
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
  return link ? link.send(msg) : false;
}

function answer(id, key, fp) {
  send({ t: "answer", id, key, fp });
}

function openAgent(id, { tab, fresh } = {}) {
  closeAgent();
  const a = board && board.agents.find((x) => x.id === id);
  if (a && a.shell) tab = "term";
  detail = new Detail({ id, words, send, answer, tab, fresh, onBack: () => history.back() });
  detail.setTerminalTheme(board?.terminalTheme);
  detail.setRole(canAnswer());
  detail.setPrompt(prompts.get(id) || null);
  document.body.classList.add("in-detail");
  tabbarEl.hidden = true;
  main.replaceChildren(detail.element);
  if (link) detail.reopen();
  detail.update(a, linkEl.dataset.state);
  history.pushState({ agent: id }, "");
}

function closeAgent() {
  if (!detail) return;
  detail.close();
  detail = null;
  document.body.classList.remove("in-detail");
}

addEventListener("popstate", (ev) => {
  const st = ev.state || {};
  if (detail && !st.agent) closeAgent();
  project = st.project || null;
  render();
});

// openPending opens the agent an alert named, once the board shows it, and
// gives the answer its button chose.
function openPending() {
  if (!pending || !board || !link) return;
  const { id, key, fp } = pending;
  pending = null;
  if (!board.agents.some((a) => a.id === id)) return;
  if (!detail || detail.id !== id) openAgent(id);
  if (key && fp) {
    if (canAnswer()) answer(id, key, fp);
    else toast(words.watchOnly);
  }
}

function render() {
  if (detail) {
    detail.setTerminalTheme(board?.terminalTheme);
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
      send({ t: "prompt", id: a.id });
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
  card.onkeydown = (ev) => ev.key === "Enter" && ev.target === card && openAgent(a.id);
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

function renderBoard() {
  main.replaceChildren();
  if (notice) main.append(el("div", "notice", notice));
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
    const list = agents.filter((a) => a.group === g);
    if (list.length) main.append(section(words.groups[g], list, g));
  }
  if (shells.length) main.append(section(words.terminals, shells));
}

// renderProjects lists the projects: each with what runs in it.
function renderProjects() {
  main.replaceChildren();
  if (notice) main.append(el("div", "notice", notice));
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

function onMessage(m) {
  switch (m.t) {
    case "board":
      board = m;
      askPrompts();
      render();
      openPending();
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
  if (detail && m.id === detail.id) detail.onMessage(m);
}

function onClose(closeCode) {
  link = null;
  if (detail) detail.suspendTerm();
  clearInterval(pinger);
  setLink("off");
  if (closeCode === REMOVED) {
    screen(words.removed);
    return;
  }
  if (closeCode === STOPPED) notice = words.stopped;
  retry();
}

function retry() {
  clearTimeout(timer);
  const delay = [1, 2, 4, 8, 15][Math.min(attempt++, 4)] * 1000;
  if (attempt > 2 && !notice) notice = words.offline;
  if (board) render();
  else if (attempt > 2) screen(notice, { retry: true });
  timer = setTimeout(open, delay);
}

async function open() {
  clearTimeout(timer);
  if (opening || link) return;
  const server = store.get("carrel.server");
  if (!server) {
    setLink("off");
    screen(words.scan);
    return;
  }
  opening = true;
  setLink("connecting");
  if (!board) screen(code ? words.pairing : words.connecting, { spinner: true });
  const url = (location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/ws";
  const hello = { v: 1, label: label() };
  if (code) hello.code = code;
  try {
    link = await connect({ url, server: unb64url(server), device, hello, onMessage, onClose });
  } catch (err) {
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
  hostEl.textContent = w.name || "Carrel";
  document.title = w.name ? w.name + " · Carrel" : "Carrel";
  role = w.role || "";
  vapid = w.vapid || "";
  setBell(!!w.push);
  setLink("on");
  link.send({ t: "visible", on: !document.hidden });
  // Menus are asked for again on this connection.
  asked.clear();
  if (detail) {
    detail.setRole(canAnswer());
    detail.reopen();
  }
  render();
  clearInterval(pinger);
  pinger = setInterval(() => link && link.send({ t: "ping" }), 20000);
}

// Push alerts need HTTPS, a service worker and a push manager: a tunnel's
// address, and on an iPhone the page added to the Home Screen.
let vapid = "";
const ios = /iPhone|iPad/.test(navigator.userAgent);
const pushable = isSecureContext && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;

function setBell(on) {
  bellEl.hidden = !(pushable || (isSecureContext && ios));
  bellEl.setAttribute("aria-pressed", on ? "true" : "false");
  bellEl.setAttribute("aria-label", words.alerts);
}

function keyBytes(text) {
  return unb64url(text);
}

bellEl.addEventListener("click", async () => {
  if (!pushable) {
    toast(words.homeScreen);
    return;
  }
  const on = bellEl.getAttribute("aria-pressed") === "true";
  try {
    const reg = await navigator.serviceWorker.register("sw.js");
    const current = await reg.pushManager.getSubscription();
    if (on) {
      if (current) await current.unsubscribe();
      send({ t: "push", sub: null });
      setBell(false);
      toast(words.alertsOff);
      return;
    }
    if ((await Notification.requestPermission()) !== "granted") {
      toast(words.alertsDenied);
      return;
    }
    if (current) await current.unsubscribe();
    const sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(vapid) });
    const json = sub.toJSON();
    send({
      t: "push",
      sub: { endpoint: json.endpoint, p256dh: json.keys.p256dh, auth: json.keys.auth, subject: location.origin },
      hello: { title: hostEl.textContent, body: words.alertsOn },
    });
    setBell(true);
  } catch (err) {
    toast(String(err.message || err));
  }
});

// Coming back to the page reconnects at once; the phone may have slept.
document.addEventListener("visibilitychange", () => {
  if (link) link.send({ t: "visible", on: !document.hidden });
  if (detail) {
    if (document.hidden) detail.suspendTerm();
    else if (link) {
      detail.resumeTerm();
      detail.acknowledge();
    }
  }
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
  if (detail) detail.suspendTerm();
  if (link) link.send({ t: "visible", on: false });
});
addEventListener("pageshow", (ev) => {
  if (ev.persisted && link && !document.hidden) {
    link.send({ t: "visible", on: true });
    if (detail) {
      detail.resumeTerm();
      detail.acknowledge();
    }
  }
});
setInterval(() => !detail && board && render(), 30000);

if (pushable) navigator.serviceWorker.register("sw.js").catch(() => {});
open();
