// One agent or terminal: its conversation, its terminal, and keys and a
// message box to answer it with. The terminal takes the phone's keyboard
// itself: a tap on it brings the keyboard up.
import { markdown } from "./md.js";

function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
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
function loadXterm() {
  if (!xtermLoaded) {
    const css = document.createElement("link");
    css.rel = "stylesheet";
    css.href = "xterm.css";
    document.head.append(css);
    xtermLoaded = import("./xterm.js");
  }
  return xtermLoaded;
}

function fromBase64(s) {
  const bin = atob(s);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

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
      if (v == null) localStorage.removeItem(k);
      else localStorage.setItem(k, v);
    } catch {}
  },
};

export class Detail {
  constructor({ id, words, send, onBack, answer, tab, fresh }) {
    this.id = id;
    this.words = words;
    this.send = send;
    this.answer = answer;
    this.canAnswer = true;
    this.prompt = null;
    this.entries = null; // null until the first chat message
    this.none = false;
    this.open = new Set(); // tool runs unfolded, by their first entry
    this.nodes = new WeakMap(); // each message's element, built once
    this.tab = tab || "chat";
    // fresh: just started from the phone, not on the board yet.
    this.fresh = !!fresh;
    this.shell = false;
    this.term = null;
    this.termSize = null;
    this.screenMode = false;
    this.ctrl = false;
    // pending is output that came while the terminal was being made, as
    // its first screen does while xterm.js loads.
    this.pending = null;
    // fontSize is the terminal's text size the person chose; null fits
    // the terminal's columns to the width.
    const kept = Number(store.get("carrel.termFont"));
    this.fontSize = kept >= 6 && kept <= 20 ? kept : null;
    this.fitFrame = 0;
    this.chatFrame = 0;
    this.build(onBack);
  }

  build(onBack) {
    const w = this.words;
    const root = el("div", "agent-view");
    const head = el("header", "dhead");
    const back = el("button", "back");
    back.setAttribute("aria-label", w.back);
    back.textContent = "‹";
    back.onclick = onBack;
    const title = el("div", "dtitle");
    this.nameEl = el("div", "dname");
    this.statusEl = el("div", "dstatus");
    title.append(this.nameEl, this.statusEl);
    this.dot = el("span", "link");
    head.append(back, title, this.dot);

    const tabs = el("nav", "tabs");
    this.tabsEl = tabs;
    this.tabButtons = {};
    for (const [key, label] of [["chat", w.chat], ["term", w.terminal]]) {
      const b = el("button", "", label);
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
    this.input.placeholder = w.message;
    this.input.setAttribute("aria-label", w.message);
    this.input.enterKeyHint = "send";
    const sendButton = el("button", "send", w.send);
    sendButton.type = "submit";
    sendButton.disabled = true;
    this.input.addEventListener("input", () => {
      sendButton.disabled = !this.input.value.trim();
      this.input.style.height = "auto";
      this.input.style.height = Math.min(this.input.scrollHeight, 120) + "px";
    });
    this.input.addEventListener("keydown", (ev) => {
      // A hardware keyboard's Enter sends; Shift+Enter breaks the line.
      if (ev.key === "Enter" && !ev.shiftKey && !ev.isComposing && matchMedia("(pointer: fine)").matches) {
        ev.preventDefault();
        form.requestSubmit();
      }
    });
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      const text = this.input.value.replace(/\s+$/, "");
      if (!text) return;
      // Pasted, then Enter on its own a moment later: an agent's prompt
      // takes a pasted line break as part of the message, not as sending.
      this.send({ t: "paste", id: this.id, data: text });
      setTimeout(() => this.type("\r"), 120);
      this.input.value = "";
      this.input.style.height = "auto";
      sendButton.disabled = true;
    });
    form.append(this.input, sendButton);
    composer.append(this.keysEl, form);
    this.composer = composer;

    root.append(head, tabs, this.promptEl, this.chatEl, this.termWrap, composer);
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
    this.canAnswer = canAnswer;
    this.composer.hidden = !canAnswer;
    if (this.term) this.term.options.disableStdin = !canAnswer;
    this.renderPrompt();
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
    this.send({ t: "input", id: this.id, data });
  }

  // update shows the agent's place on the board; null once it left it, or
  // before a terminal just started reaches it.
  update(agent, linkState) {
    const w = this.words;
    this.dot.dataset.state = linkState;
    if (agent) {
      this.fresh = false;
      this.nameEl.textContent = agent.name;
      const status = agent.group === 0 && agent.status ? agent.status : agent.title || [agent.project, agent.agent].filter(Boolean).join(" · ");
      this.statusEl.textContent = status;
      this.statusEl.dataset.group = agent.group;
      this.element.dataset.state = agent.state || "idle";
      this.composer.classList.remove("off");
      if (agent.shell && !this.shell) {
        // A shell has no conversation: its terminal is all there is.
        this.shell = true;
        this.tabsEl.hidden = true;
        this.show("term");
      }
    } else if (this.fresh) {
      this.statusEl.textContent = w.starting;
      this.statusEl.dataset.group = "";
    } else {
      this.statusEl.textContent = w.ended;
      this.statusEl.dataset.group = "";
      this.composer.classList.add("off");
    }
  }

  // reopen asks Carrel again for what shows: on opening, and after the
  // connection came back.
  reopen() {
    this.send({ t: "open", id: this.id });
    if (this.tab === "term") this.send({ t: "term", id: this.id });
  }

  close() {
    this.send({ t: "close" });
    cancelAnimationFrame(this.fitFrame);
    cancelAnimationFrame(this.chatFrame);
    if (this.term) this.term.dispose();
    this.term = null;
  }

  mark() {
    for (const [key, b] of Object.entries(this.tabButtons)) b.classList.toggle("on", key === this.tab);
  }

  show(tab) {
    if (tab === this.tab) return;
    this.tab = tab;
    this.mark();
    this.chatEl.hidden = tab !== "chat";
    this.termWrap.hidden = tab !== "term";
    this.layout();
    if (tab === "term") {
      this.send({ t: "term", id: this.id });
    } else {
      this.send({ t: "unterm" });
      this.scrollDown(true);
    }
  }

  onMessage(m) {
    switch (m.t) {
      case "chat":
        if (m.none) {
          this.none = true;
          this.entries = [];
          this.renderChat();
          // Nothing to read: the terminal says more.
          if (this.tab === "chat") this.show("term");
          return;
        }
        this.none = false;
        if (m.reset || !this.entries) this.entries = [];
        this.entries.push(...m.entries);
        this.renderChat();
        return;
      case "term":
        if (m.error || m.ended) {
          this.termNote(m.ended ? this.words.termEnded : m.error);
          return;
        }
        this.pending = [];
        this.startTerm(m.cols, m.rows);
        return;
      case "out":
        if (this.pending) this.pending.push(fromBase64(m.data));
        else if (this.term) this.term.write(fromBase64(m.data));
        return;
      case "size":
        this.termSize = { cols: m.cols, rows: m.rows };
        if (this.term) {
          this.term.resize(m.cols, m.rows);
          this.fit();
        }
        return;
      case "screen": {
        let pre = this.termEl.querySelector("pre.tty");
        if (!pre) {
          this.termEl.replaceChildren();
          pre = el("pre", "tty");
          this.termEl.append(pre);
          // A terminal read as text takes no keys: the message box types.
          this.screenMode = true;
          this.layout();
        }
        pre.textContent = m.text;
        this.termEl.scrollTop = this.termEl.scrollHeight;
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

  async startTerm(cols, rows) {
    this.termSize = { cols, rows };
    const gen = (this.termGen = (this.termGen || 0) + 1);
    const { Terminal } = await loadXterm();
    // A later answer makes the terminal instead.
    if (gen !== this.termGen) return;
    if (this.tab !== "term") {
      this.pending = null;
      return;
    }
    if (this.term) this.term.dispose();
    this.screenMode = false;
    this.termEl.replaceChildren();
    const box = el("div", "xterm-box");
    this.termEl.append(box);
    const dark = matchMedia("(prefers-color-scheme: dark)").matches;
    this.term = new Terminal({
      cols,
      rows,
      disableStdin: !this.canAnswer,
      cursorBlink: false,
      scrollback: 3000,
      fontFamily: '"SF Mono", Menlo, Consolas, "Cascadia Mono", "Roboto Mono", monospace',
      fontSize: this.fontSize || 11,
      theme: dark
        ? { background: "#141721", foreground: "#c8cad0", cursor: "#1ba6e0" }
        : { background: "#f9fafb", foreground: "#1f232c", cursor: "#0a85c2", selectionBackground: "#0a85c240" },
    });
    this.term.open(box);
    // Only the last terminal asked for takes what came before it.
    if (this.pending) {
      for (const data of this.pending) this.term.write(data);
      this.pending = null;
    }
    this.term.onData((data) => {
      if (!this.canAnswer) return;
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
  }

  // zoom makes the text larger or smaller by step, or (0) fits the
  // terminal's columns to the width again; the choice stays on the phone.
  zoom(step) {
    if (!this.term) return;
    if (step === 0) this.fontSize = null;
    else this.fontSize = Math.max(6, Math.min(20, Math.round((this.fontSize || this.term.options.fontSize) + step)));
    store.set("carrel.termFont", this.fontSize == null ? null : String(this.fontSize));
    this.fit();
  }

  // fit sizes the font, once a frame: to the size chosen, else so that the
  // terminal's columns fill the width, as Carrel's terminal keeps its own
  // size. A larger font scrolls across.
  fit() {
    if (!this.term || !this.termSize || this.fitFrame) return;
    this.fitFrame = requestAnimationFrame(() => {
      this.fitFrame = 0;
      if (!this.term || !this.termSize) return;
      const width = this.termEl.clientWidth - 16;
      const fitted = Math.max(6, Math.min(13, Math.floor((width / (this.termSize.cols * 0.6)) * 10) / 10));
      const size = this.fontSize || fitted;
      if (this.term.options.fontSize !== size) this.term.options.fontSize = size;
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
        node = el("div", "msg " + e.kind);
        if (e.kind === "user") node.append(el("div", "bubble", e.text));
        else node.append(markdown(e.text));
        this.nodes.set(e, node);
      }
      nodes.push(node);
    }
    this.chatEl.replaceChildren(...nodes);
    this.scrollDown(stick);
  }

  // toolRun is a run of tool calls, first to last: what they did, in a
  // line, which opens into one line each. A run of one is that call.
  toolRun(list, first, last) {
    const w = this.words;
    const group = el("div", "tools");
    const summary = el("button", "summary");
    if (first === last) {
      const e = list[first];
      summary.classList.add("one");
      summary.append(el("span", "tool", e.tool), el("span", "detail", e.text || ""));
      group.append(summary);
      return group;
    }
    const counts = new Map();
    for (let k = first; k <= last; k++) {
      const kind = toolKind(list[k].tool);
      counts.set(kind, (counts.get(kind) || 0) + 1);
    }
    const sentence = w.joinClauses([...counts].map(([kind, n]) => w.clause[kind](n)));
    const open = this.open.has(first);
    summary.setAttribute("aria-expanded", open ? "true" : "false");
    summary.append(el("span", "sentence", sentence), el("span", "chev", open ? "▾" : "▸"));
    summary.onclick = () => {
      if (this.open.has(first)) this.open.delete(first);
      else this.open.add(first);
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
    return group;
  }

  scrollDown(always) {
    if (always) this.chatEl.scrollTop = this.chatEl.scrollHeight;
  }
}
