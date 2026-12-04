// One agent or terminal: its conversation, its terminal, and keys and a
// message box to answer it with. The terminal takes the phone's keyboard
// itself: a tap on it brings the keyboard up.
import { markdown } from "./md.js";
import { TerminalViewport, bindTerminalEdits } from "./terminal-viewport.js";
import { agentState, agentActivity } from "./status.js";
import { messageDraft, submitDraft, receiveSubmission } from "./submission.js";
import { el, store, textEncoder, randomHex } from "./dom.js";

// reconcileChildren updates parent's children in place so unchanged nodes stay
// mounted (preserving text selection and iOS momentum scroll).
function reconcileChildren(parent, desired) {
  const keep = new Set(desired);
  for (let cur = parent.firstChild; cur; ) {
    const next = cur.nextSibling;
    if (!keep.has(cur)) cur.remove();
    cur = next;
  }
  let cur = parent.firstChild;
  for (const node of desired) {
    if (cur === node) {
      cur = cur.nextSibling;
    } else {
      parent.insertBefore(node, cur);
    }
  }
}

// Keys an agent's prompt usually needs, over the conversation. Arrows
// repeat while held.
const PROMPT_KEYS = [
  { label: "1", data: "1" },
  { label: "2", data: "2" },
  { label: "3", data: "3" },
  { label: "↵", data: "\r", name: "Enter" },
  { label: "Esc", data: "\x1b" },
  { label: "↑", data: "\x1b[A", repeat: true, name: "Up" },
  { label: "↓", data: "\x1b[B", repeat: true, name: "Down" },
  { label: "Tab", data: "\t" },
  { label: "⇧Tab", data: "\x1b[Z", name: "Shift+Tab" },
  { label: "^C", data: "\x03", name: "Ctrl+C" },
];

// Keys a phone's keyboard lacks, over the terminal. Ctrl holds for the
// next key typed.
const TERM_KEYS = [
  { label: "Esc", data: "\x1b" },
  { label: "Ctrl", ctrl: true },
  { label: "Tab", data: "\t" },
  { label: "←", data: "\x1b[D", repeat: true, name: "Left" },
  { label: "↑", data: "\x1b[A", repeat: true, name: "Up" },
  { label: "↓", data: "\x1b[B", repeat: true, name: "Down" },
  { label: "→", data: "\x1b[C", repeat: true, name: "Right" },
  { label: "^C", data: "\x03", name: "Ctrl+C" },
  { label: "^D", data: "\x04", name: "Ctrl+D" },
  { label: "|", data: "|" },
  { label: "/", data: "/" },
  { label: "-", data: "-" },
  { label: "~", data: "~" },
  { label: "⇧Tab", data: "\x1b[Z", name: "Shift+Tab" },
];

// What a tool does, whatever an agent calls it; as the desktop's.
const TOOL_KINDS = {};
for (const [kind, names] of Object.entries({
  read: "read read_file readfile view view_image notebookread",
  search: "grep glob search find codebase_search rg toolsearch",
  list: "ls list list_dir listdir list_files",
  command: "bash shell exec_command local_shell shell_command powershell write_stdin bashoutput killshell run_terminal_cmd",
  edit: "edit multiedit write apply_patch notebookedit str_replace str_replace_editor str_replace_based_edit_tool create write_file edit_file replace",
  web: "webfetch websearch web_search web_fetch fetch",
  agent: "task agent subagent spawn_agent",
  plan: "todowrite update_plan todo todo_write",
})) {
  for (const n of names.split(" ")) TOOL_KINDS[n] = kind;
}
export function toolKind(name) {
  const n = String(name || "").toLowerCase();
  if (n.startsWith("mcp__")) return "mcp";
  return TOOL_KINDS[n] || "other";
}

let xtermLoaded = null;
let xtermAttempt = 0;
function loadXterm() {
  if (!xtermLoaded) {
    const css = document.createElement("link");
    css.rel = "stylesheet";
    css.href = new URL("./xterm.css", import.meta.url).href;
    let timeout;
    const styled = new Promise((resolve, reject) => {
      css.onload = resolve;
      css.onerror = () => reject(new Error("termStyleFailed"));
    });
    document.head.append(css);
    const attempt = xtermAttempt++;
    // A failed dynamic import is cached by the browser as well.
    const script = import(attempt ? `./xterm.js?retry=${attempt}` : "./xterm.js")
      .catch(error => { throw new Error("termScriptFailed", { cause: error }); });
    const loaded = Promise.all([script, styled]);
    const deadline = new Promise((_, reject) => { timeout = setTimeout(() => reject(new Error("termLoadTimeout")), 15000); });
    xtermLoaded = Promise.race([loaded, deadline])
      .then(([module]) => module).catch(error => {
        css.remove();
        xtermLoaded = null;
        throw error;
      }).finally(() => clearTimeout(timeout));
  }
  return xtermLoaded;
}

function fromBase64(s) {
  const bin = atob(s);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}
const streamToken = () => randomHex(16);

export class Detail {
  constructor({ id, words, send, onBack, answer, tab, fresh, state, scroll, onStateError = () => {} }) {
    this.id = id;
    this.words = words;
    this.send = msg => send(["input", "paste", "submit", "term", "resize", "unterm"].includes(msg.t) ? { ...msg, runId: this.agent?.runId } : msg);
    this.state = state;
    this.onStateError = onStateError;
    this.restoreScroll = scroll;
    this.draft = state ? state.draft(id) : messageDraft(id);
    this.answer = answer;
    this.canAnswer = true;
    this.prompt = null;
    this.entries = null; // null until the first chat message
    this.none = false;
    this.open = new Set(); // tool runs unfolded, by their first entry
    this.nodes = new WeakMap(); // each message's element, built once
    this.toolNodes = new WeakMap(); // cached toolRun elements keyed by first entry
    this.tab = tab || "chat";
    // fresh: just started from the phone, not on the board yet.
    this.fresh = !!fresh;
    this.shell = false;
    this.term = null;
    this.colorScheme = matchMedia("(prefers-color-scheme: dark)");
    this.colorSchemeChanged = () => { if (!this.terminalTheme) this.applyTerminalTheme(); };
    this.colorScheme.addEventListener("change", this.colorSchemeChanged);
    this.termSize = null;
    this.screenMode = false;
    this.ctrl = false;
    // pending is output that came while the terminal was being made, as
    // its first screen does while xterm.js loads.
    this.pending = null;
    // Interactive terminals keep readable text and fit the grid instead.
    const kept = Number(store.get("carrel.termFont"));
    this.fontSize = kept >= 6 && kept <= 20 ? kept : null;
    this.fitFrame = 0;
    this.resizeTimer = 0;
    this.resizable = false;
    this.lastSize = null;
    this.chatFrame = 0;
    this.build(onBack);
    this.sizeObserver = new ResizeObserver(() => this.fit());
    this.sizeObserver.observe(this.termEl);
    this.viewportChanged = () => {
      const v = window.visualViewport;
      if (v && v.scale === 1) {
        const top = v.offsetTop + "px", height = v.height + "px";
        if (this.element.style.top !== top) this.element.style.top = top;
        if (this.element.style.height !== height) this.element.style.height = height;
      }
      this.fit();
    };
    window.visualViewport?.addEventListener("resize", this.viewportChanged);
    window.visualViewport?.addEventListener("scroll", this.viewportChanged);
    this.viewportChanged();
    this.visibilityChanged = () => this.renderActivity();
    document.addEventListener("visibilitychange", this.visibilityChanged);
  }

  build(onBack) {
    const w = this.words;
    const root = el("div", "agent-view");
    const head = el("header", "dhead");
    const back = el("button", "back");
    back.setAttribute("aria-label", w.back);
    back.textContent = "‹";
    back.onclick = onBack;
    this.backEl = back;
    const title = el("div", "dtitle");
    this.nameEl = el("div", "dname");
    this.statusEl = el("div", "dstatus");
    title.append(this.nameEl, this.statusEl);
    this.dot = el("span", "link");
    this.dot.setAttribute("role", "status");
    this.lifecycleButton = el("button", "lifecycle-action");
    this.lifecycleButton.hidden = true;
    this.lifecycleButton.onclick = () => this.onLifecycle?.();
    head.append(back, title, this.lifecycleButton, this.dot);

    const tabs = el("nav", "tabs");
    tabs.setAttribute("role", "tablist");
    this.tabsEl = tabs;
    this.tabButtons = {};
    for (const [key, label] of [["chat", w.chat], ["term", w.terminal]]) {
      const b = el("button", "", label);
      b.setAttribute("role", "tab");
      b.setAttribute("aria-selected", key === this.tab ? "true" : "false");
      b.onclick = () => this.show(key);
      this.tabButtons[key] = b;
      tabs.append(b);
    }

    // The agent's menu, while it shows one: a button for each choice.
    this.promptEl = el("div", "prompt");
    this.promptEl.hidden = true;

    this.chatEl = el("section", "pane chat");
    this.chatEl.append(el("div", "hint", w.loading));
    this.termEl = el("section", "pane term");
    this.termTools = el("div", "term-tools");
    for (const [label, name, step] of [["A−", w.smaller, -1], ["A+", w.larger, 1], ["↔", w.fitWidth, 0]]) {
      const b = el("button", "", label);
      b.setAttribute("aria-label", name);
      b.onclick = (ev) => {
        ev.stopPropagation();
        this.zoom(step);
      };
      this.termTools.append(b);
    }
    this.termWrap = el("div", "term-wrap");
    this.termWrap.append(this.termEl, this.termTools);

    const composer = el("footer", "composer");
    this.keysEl = el("div", "keys");
    const form = el("form", "say");
    this.form = form;
    this.input = el("textarea");
    this.input.rows = 1;
    this.input.value = this.draft.text;
    this.input.placeholder = w.message;
    this.input.setAttribute("aria-label", w.message);
    this.input.enterKeyHint = "send";
    if (this.draft.text) {
      requestAnimationFrame(() => {
        if (this.closed) return;
        this.input.style.height = "auto";
        this.input.style.height = Math.min(this.input.scrollHeight, 120) + "px";
      });
    }
    const sendButton = el("button", "send", w.send);
    this.sendButton = sendButton;
    sendButton.type = "submit";
    sendButton.disabled = true;
    let allowLineBreak = false, composing = false;
    this.input.addEventListener("compositionstart", () => { composing = true; });
    this.input.addEventListener("compositionend", () => { composing = false; });
    this.input.addEventListener("blur", () => { composing = allowLineBreak = false; });
    this.input.addEventListener("keydown", (ev) => {
      allowLineBreak = ev.shiftKey || ev.isComposing || composing || (ev.key === "Enter" && ev.keyCode === 229);
      if (ev.key === "Enter" && !allowLineBreak) {
        ev.preventDefault();
        if (!ev.repeat) form.requestSubmit();
      }
    });
    this.input.addEventListener("keyup", () => { allowLineBreak = false; });
    const sendBreak = ev => !allowLineBreak && !composing && !ev.isComposing &&
      (ev.inputType === "insertParagraph" || ev.inputType === "insertLineBreak");
    this.input.addEventListener("beforeinput", ev => {
      if (ev.cancelable && sendBreak(ev)) {
        ev.preventDefault();
        form.requestSubmit();
      }
    });
    this.input.addEventListener("input", ev => {
      // Some soft keyboards only report the edit after inserting the newline.
      if (sendBreak(ev)) {
        this.input.value = this.draft.text;
        form.requestSubmit();
        return;
      }
      this.draft.text = this.input.value;
      clearTimeout(this.saveTimer);
      this.saveTimer = setTimeout(() => this.saveDraft(), 200);
      this.renderSubmission();
      this.input.style.height = "auto";
      this.input.style.height = Math.min(this.input.scrollHeight, 120) + "px";
    });
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      const missingRun = this.protocol?.includes("chat-stream/1") && !this.agent?.runId;
      if (!this.canAnswer || this.closed || document.hidden || this.draft.pending || !this.input.value.trim() || missingRun || this.agent?.lifecycle && this.agent.lifecycle !== "running") return;
      this.draft.text = this.input.value;
      if (this.linkState !== "on") this.draft.error = w.offline;
      else if (!submitDraft(this.draft, this.send, this.id, () => this.state?.saveDraft(this.id, this.draft)) && !this.draft.error) this.draft.error = w.offline;
      this.renderSubmission();
      this.pollSubmission();
    });
    form.append(this.input, sendButton);
    this.sendNote = el("div", "send-note");
    this.sendNote.setAttribute("role", "status");
    composer.append(this.keysEl, form, this.sendNote);
    this.composer = composer;

    this.activityEl = el("div", "activity");
    this.activityEl.hidden = true;
    this.activityEl.setAttribute("role", "status");
    this.activityMark = el("span", "activity-mark");
    this.activityMark.setAttribute("aria-hidden", "true");
    this.activityText = el("span");
    this.activityEl.append(this.activityMark, this.activityText);
    root.append(head, tabs, this.promptEl, this.chatEl, this.termWrap, this.activityEl, composer);
    this.element = root;
    this.chatEl.hidden = this.tab !== "chat";
    this.termWrap.hidden = this.tab !== "term";
    this.mark();
    this.layout();
  }

  // keys builds the row of keys for the pane in front.
  keys() {
    const set = this.tab === "term" ? TERM_KEYS : PROMPT_KEYS;
    this.keysEl.replaceChildren();
    this.ctrlButton = null;
    if (this.tab === "term" && this.term) {
      const kb = el("button", "key kb", "⌨");
      kb.setAttribute("aria-label", this.words.keyboard);
      kb.addEventListener("pointerdown", (ev) => {
        ev.preventDefault();
        if (this.term) this.term.focus();
      });
      kb.addEventListener("keydown", (ev) => {
        if (ev.key === "Enter" || ev.key === " ") {
          ev.preventDefault();
          if (this.term) this.term.focus();
        }
      });
      this.keysEl.append(kb);
    }
    for (const k of set) {
      const b = el("button", "key", k.label);
      if (k.name) b.setAttribute("aria-label", k.name);
      if (k.ctrl) {
        this.ctrlButton = b;
        b.setAttribute("aria-pressed", this.ctrl ? "true" : "false");
        b.classList.toggle("on", this.ctrl);
      }
      let timer = 0;
      const stop = () => clearTimeout(timer);
      b.addEventListener("pointerdown", (ev) => {
        ev.preventDefault(); // keeps the keyboard up
        if (k.ctrl) {
          this.setCtrl(!this.ctrl);
          return;
        }
        this.type(k.data);
        if (k.repeat) {
          const again = () => {
            this.type(k.data);
            timer = setTimeout(again, 60);
          };
          timer = setTimeout(again, 400);
        }
      });
      b.addEventListener("keydown", (ev) => {
        if (ev.key !== "Enter" && ev.key !== " ") return;
        ev.preventDefault();
        if (k.ctrl) this.setCtrl(!this.ctrl);
        else this.type(k.data);
      });
      for (const e of ["pointerup", "pointercancel", "pointerleave"]) b.addEventListener(e, stop);
      b.addEventListener("contextmenu", (ev) => ev.preventDefault());
      this.keysEl.append(b);
    }
  }

  setCtrl(on) {
    this.ctrl = on;
    if (this.ctrlButton) {
      this.ctrlButton.classList.toggle("on", on);
      this.ctrlButton.setAttribute("aria-pressed", on ? "true" : "false");
    }
  }

  // layout shows what the pane in front needs: the message box over the
  // conversation, or over a terminal shown as text; a live terminal takes
  // the keyboard itself.
  layout() {
    this.keys();
    this.form.hidden = this.tab === "term" && !this.screenMode;
    this.termTools.hidden = !this.term;
  }

  // setRole shows the keys and the message box to a device that answers.
  setRole(canAnswer) {
    const changed = this.canAnswer !== canAnswer;
    this.canAnswer = canAnswer;
    this.composer.hidden = !canAnswer;
    if (this.term) this.term.options.disableStdin = !canAnswer;
    this.renderPrompt();
    this.renderSubmission();
    if (changed) {
      this.lastSize = null;
      this.fit();
    }
  }

  setPrompt(prompt) {
    this.prompt = prompt;
    this.renderPrompt();
  }

  renderPrompt() {
    const p = this.prompt;
    this.promptEl.hidden = !p || !this.canAnswer;
    if (this.promptEl.hidden) return;
    this.promptEl.replaceChildren();
    if (p.question) this.promptEl.append(el("div", "q", p.question));
    const list = el("div", "choices");
    for (const o of p.options) {
      const b = el("button", "choice", o.label);
      b.onclick = () => {
        for (const x of list.children) x.disabled = true;
        this.answer(this.id, o.key, p.fp);
      };
      list.append(b);
    }
    this.promptEl.append(list);
  }

  type(data) {
    if (!this.canAnswer || this.closed || document.hidden || this.linkState !== "on" || this.agent?.lifecycle && this.agent.lifecycle !== "running") return;
    const message = { t: "input", id: this.id, token: this.termToken, data };
    if (this.tab === "term" && this.term && this.resizable) {
      clearTimeout(this.resizeTimer);
      const size = this.measureTerm();
      if (!size) return;
      Object.assign(message, size);
      this.termViewport.typed();
    }
    if (this.send(message) !== false && message.cols) this.lastSize = { cols: message.cols, rows: message.rows };
  }

  // update shows the agent's place on the board; null once it left it, or
  // before a terminal just started reaches it.
  update(agent, linkState) {
    const w = this.words;
    const changedRun = Boolean((this.agent || agent) && (this.agent?.runId !== agent?.runId || this.agent?.lifecycle !== agent?.lifecycle));
    this.agent = agent;
    this.linkState = linkState;
    this.renderSubmission();
    this.dot.dataset.state = linkState;
    if (agent) {
      this.fresh = false;
      this.nameEl.textContent = agent.name;
      const status = this.tab === "term" && (agent.group === 0 || agent.state === "error") && agent.status ? agent.status : agent.title || [agent.project, agent.agent].filter(Boolean).join(" · ");
      this.statusEl.textContent = status;
      this.statusEl.dataset.group = agent.group;
      this.element.dataset.state = agentState(agent);
      this.composer.classList.remove("off");
      if (agent.lifecycle && agent.lifecycle !== "running") this.composer.classList.add("off");
      if (agent.lifecycle === "stopped") this.statusEl.textContent = w.sessionStopped;
      this.lifecycleButton.hidden = !this.protocol?.includes("operations/1") || !["running", "stopped"].includes(agent.lifecycle);
      this.lifecycleButton.textContent = agent.lifecycle === "running" ? w.stopSession : agent.resume === "resume" ? w.resumeSession : w.restartSession;
      this.lifecycleButton.disabled = !this.operationEnabled || linkState !== "on" || !this.canAnswer;
      const terminalOnly = !!agent.shell || agent.capabilities?.conversation === false;
      if (terminalOnly !== !!this.shell) {
        // A shell has no conversation: its terminal is all there is.
        this.shell = terminalOnly;
        this.tabsEl.hidden = terminalOnly;
        if (terminalOnly) this.show("term");
      }
    } else if (this.fresh) {
      this.element.dataset.state = "idle";
      this.statusEl.textContent = w.starting;
      this.statusEl.dataset.group = "";
    } else {
      this.element.dataset.state = "idle";
      this.statusEl.textContent = w.ended;
      this.statusEl.dataset.group = "";
      this.composer.classList.add("off");
    }
    if (linkState !== "on") {
      this.statusEl.textContent = w.offline;
      this.statusEl.dataset.group = "";
      this.composer.classList.add("off");
    }
    this.renderActivity();
    this.acknowledge();
    if (changedRun && linkState === "on") { this.suspend(); this.reopen(); }
  }

  // One clock for the open, visible conversation. Only its text changes:
  // no transcript rebuild, network polling, or scroll-to-bottom each second.
  renderActivity() {
    clearTimeout(this.activityTimer);
    this.activityTimer = 0;
    const { state, text } = this.diagnostic ? { state: "error", text: this.diagnostic } : agentActivity(this.agent, this.entries?.at(-1), this.words);
    this.activityEl.hidden = this.closed || this.tab !== "chat" || !text;
    const offline = this.linkState !== "on";
    this.activityEl.dataset.state = offline ? "offline" : state;
    // Do not announce an updated stopwatch every second to screen readers.
    this.activityEl.setAttribute("aria-live", state === "working" ? "off" : "polite");
    this.activityMark.textContent = state === "error" ? "!" : state === "done" ? "✓" : "";
    this.activityText.textContent = offline && text ? this.words.offline : text;
    if (!this.activityEl.hidden && !document.hidden && !offline && state === "working") {
      this.activityTimer = setTimeout(() => this.renderActivity(), 1000);
    }
  }

  // Acknowledge only the status shown here, never a board card or a hidden
  // tab. The server checks the token again when it reaches the main thread.
  acknowledge() {
    const a = this.agent;
    if (!this.opened || this.closed || document.hidden || this.linkState !== "on" || !a || a.seen || !a.statusId || this.seenSent === a.statusId) return;
    if (this.send({ t: "seen", id: this.id, statusId: a.statusId }) !== false) this.seenSent = a.statusId;
  }

  // reopen asks Carrel again for what shows: on opening, and after the
  // connection came back.
  reopen() {
    if (document.hidden || this.closed) return;
    this.diagnostic = "";
    this.seenSent = null;
    this.chatToken = streamToken();
    this.opened = this.send({ t: "open", id: this.id, ...(this.protocol?.includes("chat-stream/1") ? { token: this.chatToken } : {}) }) !== false;
    this.acknowledge();
    this.resumeTerm();
    this.pollSubmission();
  }

  renderSubmission() {
    if (!this.sendButton) return;
    const d = this.draft, pending = d.pending;
    this.input.readOnly = !!pending;
    const missingRun = this.protocol?.includes("chat-stream/1") && !this.agent?.runId;
    this.sendButton.disabled = !!pending || !d.text.trim() || this.linkState !== "on" || !this.canAnswer || missingRun || !!this.agent?.lifecycle && this.agent.lifecycle !== "running";
    this.sendNote.replaceChildren();
    const text = pending ? this.linkState !== "on" ? this.words.sendDisconnected : pending.state === "unknown" ? this.words.sendUnknown : this.words.sending : this.words[d.error] || d.error;
    this.sendNote.hidden = !text;
    this.sendNote.append(document.createTextNode(text || ""));
    if (pending?.state === "unknown") {
      const reviewed = el("button", "", this.words.sendReviewed);
      reviewed.onclick = () => { d.pending = null; d.error = ""; this.saveDraft(); this.renderSubmission(); };
      this.sendNote.append(reviewed);
    }
  }

  pollSubmission() {
    clearTimeout(this.submissionTimer);
    if (!this.draft?.pending || this.closed || document.hidden) return;
    if (this.linkState === "on") this.send({ t: "submission", id: this.id, token: this.draft.pending.token });
    if (this.draft.pending.state !== "unknown") this.submissionTimer = setTimeout(() => this.pollSubmission(), 2000);
  }

  rebind(id, agent, linkState) {
    if (!id || id === this.id) return;
    this.suspend();
    this.id = id;
    this.draft.id = id;
    this.saveDraft();
    this.update(agent, linkState);
    if (linkState === "on") this.reopen();
  }

  resumeTerm() {
    if (this.tab !== "term" || document.hidden || this.closed) return;
    if (this.agent?.lifecycle === "stopped" && !this.protocol?.includes("history/1")) {
      this.termNote(this.words.termEnded);
      return;
    }
    if (this.agent?.lifecycle !== "stopped" && this.protocol?.includes("terminal-stream/1") && !this.agent?.runId) {
      return;
    }
    // Fetch and parse the renderer while the encrypted subscription is opening.
    // startTerm reports load failures; this speculative path must not reject.
    loadXterm().catch(() => {});
    this.lastSize = null;
    this.resizable = false;
    this.termToken = streamToken();
    this.send({ t: this.agent?.lifecycle === "stopped" && this.protocol?.includes("history/1") ? "history" : "term", id: this.id, token: this.termToken });
  }

  suspendTerm() {
    clearTimeout(this.resizeTimer);
    this.lastSize = null;
    this.resizable = false;
    this.termGen = (this.termGen || 0) + 1;
    this.pending = null;
    this.termQueue = [];
    this.termQueueBytes = 0;
    this.termWriting = false;
  }

  saveDraft() {
    clearTimeout(this.saveTimer);
    try { this.state?.saveDraft(this.id, this.draft); return true; }
    catch (error) { this.onStateError(error); return false; }
  }

  suspend() {
    this.saveDraft();
    clearTimeout(this.submissionTimer);
    this.setCtrl(false);
    this.suspendTerm();
    this.send({ t: "close" });
    this.chatToken = this.termToken = null;
  }

  close() {
    this.saveDraft();
    this.closed = true;
    this.colorScheme.removeEventListener("change", this.colorSchemeChanged);
    clearTimeout(this.activityTimer);
    clearTimeout(this.submissionTimer);
    document.removeEventListener("visibilitychange", this.visibilityChanged);
    this.suspendTerm();
    this.send({ t: "close" });
    cancelAnimationFrame(this.fitFrame);
    cancelAnimationFrame(this.chatFrame);
    this.sizeObserver.disconnect();
    window.visualViewport?.removeEventListener("resize", this.viewportChanged);
    window.visualViewport?.removeEventListener("scroll", this.viewportChanged);
    this.termViewport?.dispose();
    this.termInput?.dispose();
    if (this.term) this.term.dispose();
    this.term = null;
  }

  mark() {
    for (const [key, b] of Object.entries(this.tabButtons)) {
      const active = key === this.tab;
      b.classList.toggle("on", active);
      b.setAttribute("aria-selected", active ? "true" : "false");
    }
  }

  show(tab) {
    if (tab === this.tab) return;
    this.tab = tab;
    this.mark();
    this.chatEl.hidden = tab !== "chat";
    this.termWrap.hidden = tab !== "term";
    this.layout();
    this.update(this.agent, this.linkState);
    if (tab === "term") {
      this.resumeTerm();
    } else {
      this.suspendTerm();
      this.send({ t: "unterm", id: this.id, token: this.termToken });
      this.scrollDown(true);
    }
  }

  onMessage(m) {
    if (m.t !== "submission" && (this.closed || document.hidden)) return;
    if (["term", "out", "size", "screen"].includes(m.t) && this.tab !== "term") return;
    if (["chat", "diagnostic"].includes(m.t) && this.protocol?.includes("chat-stream/1") && m.token !== this.chatToken) return;
    if (["term", "out", "size", "screen"].includes(m.t) && this.protocol?.includes("terminal-stream/1") && (m.token !== this.termToken || m.runId !== this.agent?.runId)) return;
    if (m.t === "history") {
      if (m.token !== this.termToken || this.agent?.lifecycle !== "stopped" || this.tab !== "term" || this.closed || document.hidden) return;
      if (m.error) { this.termNote(m.error); return; }
      this.resizable = false;
      this.pending = [fromBase64(m.data || "")]; this.pendingBytes = m.data?.length || 0;
      this.startTerm(m.cols, m.rows);
      return;
    }
    switch (m.t) {
      case "submission":
        if (receiveSubmission(this.draft, m)) {
          this.saveDraft();
          this.input.value = this.draft.text;
          if (!this.draft.text) this.input.style.height = "auto";
          this.renderSubmission();
          if (!this.draft.pending || this.draft.pending.state === "unknown") clearTimeout(this.submissionTimer);
        }
        return;
      case "diagnostic":
        this.diagnostic = m.text || "";
        this.renderActivity();
        return;
      case "chat":
        if (m.none) {
          this.none = true;
          this.entries = [];
          this.entrySizes = []; this.entryBytes = 0;
          this.renderChat();
          // Nothing to read: the terminal says more.
          if (this.tab === "chat") this.show("term");
          return;
        }
        this.none = false;
        if (m.reset || !this.entries || !this.entrySizes) { this.entries = []; this.entrySizes = []; this.entryBytes = 0; this.open.clear(); this.nodes = new WeakMap(); this.toolNodes = new WeakMap(); }
        if (!Array.isArray(m.entries)) return;
        this.entries.push(...m.entries);
        for (const e of m.entries) {
          const size = textEncoder.encode(JSON.stringify(e)).length;
          this.entrySizes.push(size); this.entryBytes += size;
        }
        while (this.entries.length > 300 || this.entryBytes > (2 << 20)) {
          this.open.delete(this.entries.shift()); this.entryBytes -= this.entrySizes.shift();
        }
        this.renderActivity();
        this.renderChat();
        return;
      case "term":
        if (m.error || m.ended) {
          this.suspendTerm();
          this.termNote(m.ended ? this.words.termEnded : m.error);
          return;
        }
        if (this.closed || this.tab !== "term" || document.hidden) return;
        this.resizable = !!m.resizable;
        this.lastSize = null;
        this.pending = [];
        this.pendingBytes = 0;
        this.startTerm(m.cols, m.rows);
        return;
      case "out":
        if (this.pending) {
          this.pendingBytes += m.data.length;
          if (this.pendingBytes > (4 << 20)) this.failTerm(this.words.termOverflow);
          else this.pending.push(fromBase64(m.data));
        }
        else if (this.term) this.queueTerm(fromBase64(m.data));
        return;
      case "size":
        if (this.pending) {
          if (this.pending.length >= 256) { this.failTerm(this.words.termOverflow); return; }
          this.pending.push({ cols: m.cols, rows: m.rows });
          return;
        }
        if (this.term) this.queueTerm({ cols: m.cols, rows: m.rows });
        return;
      case "screen": {
        this.termEl.style.removeProperty("--terminal-bg");
        this.termEl.style.removeProperty("--terminal-fg");
        let pre = this.termEl.querySelector("pre.tty");
        const stick = !pre || this.termEl.scrollHeight - this.termEl.scrollTop - this.termEl.clientHeight < 80;
        if (!pre) {
          this.termEl.replaceChildren();
          pre = el("pre", "tty");
          this.termEl.append(pre);
          // A terminal read as text takes no keys: the message box types.
          this.screenMode = true;
          this.layout();
        }
        pre.textContent = m.text;
        if (stick) this.termEl.scrollTop = this.termEl.scrollHeight;
        return;
      }
    }
  }

  termNote(text) {
    let note = this.termEl.querySelector(".hint");
    if (!note) {
      note = el("div", "hint");
      this.termEl.append(note);
    }
    note.textContent = text;
  }

  setTerminalTheme(theme) {
    const key = JSON.stringify(theme || null);
    if (key === this.terminalThemeKey) return;
    this.terminalThemeKey = key;
    this.terminalTheme = theme?.background ? theme : null;
    this.applyTerminalTheme();
  }

  terminalColors() {
    const t = this.terminalTheme;
    if (!t) return this.colorScheme.matches
      ? { background: "#141721", foreground: "#c8cad0", cursor: "#1ba6e0", selectionBackground: "#1ba6e040" }
      : { background: "#f9fafb", foreground: "#1f232c", cursor: "#0a85c2", selectionBackground: "#0a85c240" };
    const colors = { background: t.background, foreground: t.foreground, cursor: t.cursor, cursorAccent: t.background, selectionBackground: t.selection };
    const names = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white", "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"];
    names.forEach((name, i) => { if (t.palette?.[i]) colors[name] = t.palette[i]; });
    return colors;
  }

  applyTerminalTheme() {
    if (!this.term) return;
    const colors = this.terminalColors();
    this.term.options.theme = colors;
    this.term.options.minimumContrastRatio = this.terminalTheme?.minimumContrast || 1;
    this.termEl.style.setProperty("--terminal-bg", colors.background);
    this.termEl.style.setProperty("--terminal-fg", colors.foreground);
  }

  async startTerm(cols, rows) {
    this.termSize = { cols, rows };
    const gen = (this.termGen = (this.termGen || 0) + 1);
    let module;
    try { module = await loadXterm(); } catch (error) {
      if (gen !== this.termGen || this.closed || this.tab !== "term" || document.hidden) return;
      this.failTerm(this.words[error.message] || this.words.termLoadFailed, error.cause);
      return;
    }
    const { Terminal, FitAddon, onUserData } = module;
    // A later answer makes the terminal instead.
    if (gen !== this.termGen) return;
    if (this.closed || this.tab !== "term" || document.hidden) {
      this.pending = null;
      return;
    }
    this.termViewport?.dispose();
    this.termInput?.dispose();
    if (this.term) this.term.dispose();
    this.composing = false;
    this.screenMode = false;
    this.termEl.replaceChildren();
    const box = el("div", "xterm-box");
    this.termEl.append(box);
    this.term = new Terminal({
      cols,
      rows,
      disableStdin: !this.canAnswer || this.agent?.lifecycle === "stopped",
      cursorBlink: false,
      scrollback: 3000,
      fontFamily: '"SF Mono", Menlo, Consolas, "Cascadia Mono", "Roboto Mono", monospace',
      fontSize: this.fontSize || 13,
      theme: this.terminalColors(),
      minimumContrastRatio: this.terminalTheme?.minimumContrast || 1,
    });
    this.applyTerminalTheme();
    this.termFit = new FitAddon();
    this.term.loadAddon(this.termFit);
    this.term.open(box);
    bindTerminalEdits(this.term, box);
    this.termViewport = new TerminalViewport(this.term, this.termEl, box);
    this.termMeasure = null;
    box.addEventListener("compositionstart", () => { this.composing = true; });
    box.addEventListener("compositionend", () => { this.composing = false; this.fit(); });
    this.termQueue = [];
    this.termQueueBytes = 0;
    this.termWriting = false;
    // Only the last terminal asked for takes what came before it.
    if (this.pending) {
      for (const data of this.pending) if (!this.queueTerm(data)) return;
      this.pending = null;
    }
    this.termInput = onUserData(this.term, (data) => {
      if (!this.canAnswer || this.tab !== "term" || !this.resizable || document.hidden || this.closed) return;
      if (this.ctrl && data.length === 1) {
        const c = data.toUpperCase().charCodeAt(0);
        if (c >= 64 && c <= 95) data = String.fromCharCode(c - 64);
        this.setCtrl(false);
      }
      this.type(data);
    });
    // A tap brings the keyboard up to type into it.
    box.addEventListener("click", () => this.canAnswer && this.term && this.term.focus());
    this.layout();
    this.fit();
    document.fonts.ready.then(() => { this.termMeasure = null; this.fit(); });
  }

  failTerm(message = this.words.termLoadFailed, error) {
    this.suspendTerm();
    this.send({ t: "unterm", id: this.id, token: this.termToken });
    this.termViewport?.dispose();
    this.termInput?.dispose();
    this.term?.dispose();
    this.term = this.termViewport = this.termInput = null;
    this.layout();
    this.termEl.replaceChildren();
    this.termNote(message + (error?.message ? " " + String(error.message).slice(0, 240) : ""));
    const retry = el("button", "term-retry", this.words.retry);
    retry.onclick = () => {
      if (this.linkState !== "on") { this.termNote(this.words.offline); return; }
      retry.disabled = true;
      this.resumeTerm();
    };
    this.termEl.append(retry);
  }

  // xterm writes asynchronously. Preserve the wire order even when a
  // resize arrives while output at the previous width is still queued.
  queueTerm(event) {
    const bytes = event.byteLength || 0;
    if (this.termQueue.length >= 256 || (this.termQueueBytes || 0) + bytes > (4 << 20)) {
      this.failTerm(this.words.termOverflow);
      return false;
    }
    this.termQueue.push(event);
    this.termQueueBytes = (this.termQueueBytes || 0) + bytes;
    this.drainTerm();
    return true;
  }

  drainTerm() {
    if (!this.term || this.termWriting) return;
    while (this.termQueue.length) {
      const event = this.termQueue.shift();
      this.termQueueBytes = Math.max(0, (this.termQueueBytes || 0) - (event.byteLength || 0));
      if (event.cols) {
        this.term.resize(event.cols, event.rows);
        this.termSize = event;
        this.fit();
      } else {
        const term = this.term;
        const generation = this.termGen;
        this.termWriting = true;
        term.write(event, () => {
          if (this.term !== term || this.termGen !== generation) return;
          this.termWriting = false;
          this.drainTerm();
        });
        return;
      }
    }
  }

  // Zoom changes text size while the grid continues to fit; zero restores
  // the default. Read-only viewers use zero to fit the shared grid instead.
  zoom(step) {
    if (!this.term) return;
    if (step === 0) this.fontSize = null;
    else this.fontSize = Math.max(6, Math.min(20, Math.round((this.fontSize || this.term.options.fontSize) + step)));
    store.set("carrel.termFont", this.fontSize == null ? null : String(this.fontSize));
    this.fit();
  }

  // Measure the actual cells. Only the server's ordered size/output stream
  // resizes xterm: applying a guessed grid to old output corrupts TUIs.
  measureTerm() {
    const interactive = this.resizable && this.canAnswer;
    this.termEl.classList.toggle("interactive", interactive);
    this.term.element.classList.toggle("bounded-input", interactive);
    const box = this.term.element.parentElement;
    if (box.style.zoom) box.style.zoom = "";
    const size = this.fontSize || 13;
    if (this.term.options.fontSize !== size) this.term.options.fontSize = size;
    if (!interactive) {
      box.style.height = "100%";
      const screen = box.querySelector(".xterm-screen");
      if (screen && !this.fontSize) box.style.zoom = Math.min(1, box.clientWidth / (screen.offsetWidth + 16));
      return null;
    }
    const area = this.termViewport.measure();
    const key = [area.width, area.height, size, window.devicePixelRatio, this.term.cols, this.term.rows].join(":");
    // Keyboard animations clip a held grid; they do not change its dimensions.
    // Avoid the fit addon's computed-style reads on every animation frame.
    if (this.termMeasure?.key === key) return this.termMeasure.dims;
    const dims = this.termFit.proposeDimensions();
    if (!dims || !Number.isFinite(dims.cols) || !Number.isFinite(dims.rows)) return null;
    const bounded = { cols: Math.max(2, Math.min(500, dims.cols)), rows: Math.max(1, Math.min(200, dims.rows)) };
    this.termMeasure = { key, dims: bounded };
    return bounded;
  }

  fit() {
    if (!this.term || !this.termSize || this.fitFrame || this.closed) return;
    this.fitFrame = requestAnimationFrame(() => {
      this.fitFrame = 0;
      if (!this.term || !this.termSize || this.tab !== "term" || document.hidden || this.closed) return;
      if (this.composing) return;
      const dims = this.measureTerm();
      if (!dims) return;
      const { cols, rows } = dims;
      if (this.lastSize?.cols === cols && this.lastSize?.rows === rows) { clearTimeout(this.resizeTimer); return; }
      clearTimeout(this.resizeTimer);
      this.resizeTimer = setTimeout(() => {
        if (this.closed || this.tab !== "term" || document.hidden || !this.canAnswer || !this.resizable) return;
        if (this.lastSize?.cols === cols && this.lastSize?.rows === rows) return;
        if (this.send({ t: "resize", id: this.id, token: this.termToken, cols, rows }) !== false) this.lastSize = { cols, rows };
      }, 80);
    });
  }

  // renderChat shows the conversation once a frame, however many batches
  // came: messages keep the element built for them, so that a new one
  // costs its own Markdown, not the whole conversation's.
  renderChat() {
    if (this.chatFrame) return;
    this.chatFrame = requestAnimationFrame(() => {
      this.chatFrame = 0;
      this.drawChat();
    });
  }

  drawChat() {
    const w = this.words;
    const stick = this.chatEl.scrollHeight - this.chatEl.scrollTop - this.chatEl.clientHeight < 80;
    if (!this.entries.length) {
      this.chatEl.replaceChildren(el("div", "hint", this.none ? w.noChat : w.loading));
      return;
    }
    const list = this.entries;
    const nodes = [];
    for (let i = 0; i < list.length; i++) {
      const e = list[i];
      if (e.kind === "tool") {
        let j = i;
        while (j + 1 < list.length && list[j + 1].kind === "tool") j++;
        nodes.push(this.toolRun(list, i, j));
        i = j;
        continue;
      }
      let node = this.nodes.get(e);
      if (!node) {
        const kind = e.kind === "user" || e.kind === "agent" || e.kind === "error" ? e.kind : "agent";
        node = el("div", "msg " + kind);
        if (kind === "user") node.append(el("div", "bubble", e.text));
        else {
          if (kind === "error") node.append(el("div", "error-label", w.failed));
          node.append(markdown(e.text));
        }
        this.nodes.set(e, node);
      }
      nodes.push(node);
    }
    reconcileChildren(this.chatEl, nodes);
    this.scrollDown(stick);
  }

  // toolRun is a run of tool calls, first to last: what they did, in a
  // line, which opens into one line each. A run of one is that call.
  toolRun(list, first, last) {
    const firstEntry = list[first];
    const count = last - first + 1;
    const open = count > 1 && this.open.has(firstEntry);
    const cached = this.toolNodes.get(firstEntry);
    if (cached && cached.count === count && cached.open === open) return cached.node;
    const w = this.words;
    const group = el("div", "tools");
    const summary = el("button", "summary");
    if (first === last) {
      const e = firstEntry;
      summary.classList.add("one");
      summary.append(el("span", "tool", e.tool), el("span", "detail", e.text || ""));
      group.append(summary);
      this.toolNodes.set(firstEntry, { count, open, node: group });
      return group;
    }
    const counts = new Map();
    for (let k = first; k <= last; k++) {
      const kind = toolKind(list[k].tool);
      counts.set(kind, (counts.get(kind) || 0) + 1);
    }
    const sentence = w.joinClauses([...counts].map(([kind, n]) => w.clause[kind](n)));
    summary.setAttribute("aria-expanded", open ? "true" : "false");
    summary.append(el("span", "sentence", sentence), el("span", "chev", open ? "▾" : "▸"));
    summary.onclick = () => {
      if (this.open.has(firstEntry)) this.open.delete(firstEntry);
      else this.open.add(firstEntry);
      this.drawChat();
    };
    group.append(summary);
    if (open) {
      const steps = el("div", "steps");
      for (let k = first; k <= last; k++) {
        const row = el("div", "step");
        row.append(el("span", "tool", list[k].tool), el("span", "detail", list[k].text || ""));
        steps.append(row);
      }
      group.append(steps);
    }
    this.toolNodes.set(firstEntry, { count, open, node: group });
    return group;
  }

  scrollDown(always) {
    if (Number.isFinite(this.restoreScroll)) {
      this.chatEl.scrollTop = this.restoreScroll;
      this.restoreScroll = null;
    } else if (always) this.chatEl.scrollTop = this.chatEl.scrollHeight;
  }
}
