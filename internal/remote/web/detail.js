// One agent: its conversation, its terminal, and keys and a message box to
// answer it with.
import { markdown } from "./md.js";

function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
}

// Keys an agent's prompt usually needs. Arrows repeat while held.
const KEYS = [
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

export class Detail {
  constructor({ id, words, send, onBack, answer }) {
    this.id = id;
    this.words = words;
    this.send = send;
    this.answer = answer;
    this.canAnswer = true;
    this.prompt = null;
    this.entries = null; // null until the first chat message
    this.none = false;
    this.open = new Set(); // tool groups unfolded, by their first entry
    this.tab = "chat";
    this.term = null;
    this.termSize = null;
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
    this.termEl.hidden = true;

    const composer = el("footer", "composer");
    const keys = el("div", "keys");
    for (const k of KEYS) {
      const b = el("button", "key", k.label);
      if (k.name) b.setAttribute("aria-label", k.name);
      let timer = 0;
      const stop = () => clearTimeout(timer);
      b.addEventListener("pointerdown", (ev) => {
        ev.preventDefault(); // keeps the keyboard up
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
      keys.append(b);
    }
    const form = el("form", "say");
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
    composer.append(keys, form);
    this.composer = composer;

    root.append(head, tabs, this.promptEl, this.chatEl, this.termEl, composer);
    this.element = root;
    this.mark();
  }

  // setRole shows the keys and the message box to a device that answers.
  setRole(canAnswer) {
    this.canAnswer = canAnswer;
    this.composer.hidden = !canAnswer;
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

  // update shows the agent's place on the board; null once it left it.
  update(agent, linkState) {
    const w = this.words;
    this.dot.dataset.state = linkState;
    if (agent) {
      this.nameEl.textContent = agent.name;
      const status = agent.group === 0 && agent.status ? agent.status : agent.title || [agent.project, agent.agent].filter(Boolean).join(" · ");
      this.statusEl.textContent = status;
      this.statusEl.dataset.group = agent.group;
      this.element.dataset.state = agent.state || "idle";
      this.composer.classList.remove("off");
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
    this.termEl.hidden = tab !== "term";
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
        this.startTerm(m.cols, m.rows);
        return;
      case "out":
        if (this.term) this.term.write(fromBase64(m.data));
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
    const { Terminal } = await loadXterm();
    if (this.tab !== "term") return;
    if (this.term) this.term.dispose();
    this.termEl.replaceChildren();
    const box = el("div", "xterm-box");
    this.termEl.append(box);
    const dark = matchMedia("(prefers-color-scheme: dark)").matches;
    this.term = new Terminal({
      cols,
      rows,
      disableStdin: true,
      cursorBlink: false,
      scrollback: 3000,
      fontFamily: '"SF Mono", Menlo, Consolas, "Cascadia Mono", "Roboto Mono", monospace',
      fontSize: 11,
      theme: dark
        ? { background: "#141721", foreground: "#c8cad0", cursor: "#1ba6e0" }
        : { background: "#f9fafb", foreground: "#1f232c", cursor: "#0a85c2", selectionBackground: "#0a85c240" },
    });
    this.term.open(box);
    // A tap reads it closer, scrolling across; another fits it again.
    box.addEventListener("click", () => {
      this.zoomed = !this.zoomed;
      this.fit();
    });
    this.fit();
  }

  // fit sizes the font so the terminal's columns fill the width: Carrel's
  // terminal keeps its own size, and the phone shows all of it. Zoomed, the
  // text is a size to read and the pane scrolls across.
  fit() {
    if (!this.term || !this.termSize) return;
    const width = this.termEl.clientWidth - 16;
    const fitted = Math.max(6, Math.min(13, Math.floor((width / (this.termSize.cols * 0.6)) * 10) / 10));
    this.term.options.fontSize = this.zoomed ? Math.max(fitted, 12) : fitted;
  }

  renderChat() {
    const w = this.words;
    const stick = this.chatEl.scrollHeight - this.chatEl.scrollTop - this.chatEl.clientHeight < 80;
    this.chatEl.replaceChildren();
    if (!this.entries.length) {
      this.chatEl.append(el("div", "hint", this.none ? w.noChat : w.loading));
      return;
    }
    const list = this.entries;
    for (let i = 0; i < list.length; i++) {
      const e = list[i];
      if (e.kind === "tool") {
        // A run of tools folds into one line: how many, and the last.
        let j = i;
        while (j + 1 < list.length && list[j + 1].kind === "tool") j++;
        const first = i;
        const group = el("div", "tools");
        const summary = el("button", "summary");
        const last = list[j];
        summary.append(el("span", "count", w.steps(j - i + 1)), el("span", "tool", last.tool), el("span", "detail", last.text || ""));
        summary.onclick = () => {
          if (this.open.has(first)) this.open.delete(first);
          else this.open.add(first);
          this.renderChat();
        };
        group.append(summary);
        if (this.open.has(first)) {
          const steps = el("div", "steps");
          for (let k = i; k <= j; k++) {
            const row = el("div", "step");
            row.append(el("span", "tool", list[k].tool), el("span", "detail", list[k].text || ""));
            steps.append(row);
          }
          group.append(steps);
        }
        this.chatEl.append(group);
        i = j;
        continue;
      }
      const msg = el("div", "msg " + e.kind);
      if (e.kind === "user") msg.append(el("div", "bubble", e.text));
      else msg.append(markdown(e.text));
      this.chatEl.append(msg);
    }
    this.scrollDown(stick);
  }

  scrollDown(always) {
    if (always) this.chatEl.scrollTop = this.chatEl.scrollHeight;
  }
}
