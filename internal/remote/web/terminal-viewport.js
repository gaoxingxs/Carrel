// xterm handles physical keys and IME compositions. Mobile keyboards can
// also edit its helper textarea directly, without sending a Backspace key.
export function bindTerminalEdits(term, box) {
  const field = term.textarea;
  let composing = false, beforeEdit = field.value;
  field.addEventListener("compositionstart", () => { composing = true; });
  field.addEventListener("compositionend", () => { composing = false; });
  box.addEventListener("keydown", ev => {
    if (ev.target !== field || composing || ev.isComposing) return;
    // A 229 keydown would make xterm guess the edit from a delayed textarea
    // diff, racing the actual input event and sometimes replaying old text.
    if (ev.keyCode === 229 && "onbeforeinput" in field) {
      beforeEdit = field.value;
      ev.stopPropagation();
    } else if (ev.key === "Backspace") beforeEdit = field.value = "";
  }, true);
  const deleting = ev => ev.inputType === "deleteContentBackward" && !ev.isComposing && !composing;
  const entering = ev => !composing && !ev.isComposing &&
    (ev.inputType === "insertLineBreak" || ev.inputType === "insertParagraph");
  field.addEventListener("beforeinput", ev => {
    beforeEdit = field.value;
    if (entering(ev) && ev.cancelable) {
      ev.preventDefault();
      beforeEdit = field.value = "";
      term.input("\r", true);
      return;
    }
    if (!deleting(ev)) return;
    if (!field.value && ev.cancelable) {
      // The CLI can hold text pasted from Chat even if this field is empty.
      ev.preventDefault();
      term.input("\x7f", true);
    }
  });
  field.addEventListener("input", ev => {
    const after = field.value;
    if (deleting(ev)) {
      const removed = beforeEdit.slice(after.length);
      term.input("\x7f".repeat(Math.max(1, [...removed].length)), true);
    } else if (!composing && !ev.isComposing &&
        (ev.inputType === "insertReplacementText" || ev.inputType === "deleteWordBackward")) {
      // Autocorrect and word deletion can replace a suffix in one edit.
      const old = [...beforeEdit], next = [...after];
      let i = 0;
      while (i < old.length && old[i] === next[i]) i++;
      const edit = "\x7f".repeat(old.length - i) + next.slice(i).join("");
      if (edit) term.input(edit, true);
    }
    if (entering(ev)) {
      field.value = "";
      term.input("\r", true);
    }
    beforeEdit = field.value;
  });
}

// Keep the terminal grid above a soft keyboard at its unobstructed height.
// Inspired by Ovis's keyboardHoldsGrid; a width change still refits the grid.
export class KeyboardViewport {
  measure({ width, height, viewportHeight, layoutHeight, focused, coarse, scale = 1 }) {
    if (Math.abs(width - (this.width || 0)) > 2) {
      this.width = width;
      this.baseline = Math.max(viewportHeight, layoutHeight);
      this.fullHeight = null;
      this.held = false;
    }
    if (!coarse || scale !== 1) {
      this.held = false;
      this.baseline = viewportHeight;
      this.fullHeight = height;
      return height;
    }
    this.baseline = Math.max(this.baseline || 0, viewportHeight, layoutHeight);
    const lost = this.baseline - viewportHeight;
    // Hold from the first animation frame, rather than sending one smaller
    // size before a keyboard-height threshold is reached. Keep holding while
    // a blurred keyboard animates out. An unfocused window resize can refit.
    this.held = lost > 2 && (focused || this.held);
    if (this.held) {
      if (this.fullHeight == null) this.fullHeight = height + lost;
      return this.fullHeight;
    }
    this.baseline = Math.max(viewportHeight, layoutHeight);
    this.fullHeight = height;
    return height;
  }
}

// A DOM adapter, not a terminal renderer: xterm still owns its grid and IME.
// Constrain its helper textarea and preedit to the visible part of that grid,
// as Ovis does with its xterm patch. CSS overrides keep later xterm layout
// writes from putting the helper back outside the viewport.
export class TerminalViewport {
  constructor(term, host, box) {
    this.term = term;
    this.host = host;
    this.box = box;
    this.keyboard = new KeyboardViewport();
    this.follow = true;
    this.disposables = [term.onRender(() => this.schedule()), term.onCursorMove(() => this.schedule())];
    this.scroll = () => this.schedule();
    this.composition = () => { this.follow = true; this.schedule(); };
    this.pan = () => { this.follow = false; };
    this.tap = () => this.typed();
    this.touchScroll = new TerminalTouchScroll(term, host, () => { this.follow = false; });
    host.addEventListener("scroll", this.scroll, { passive: true });
    host.addEventListener("touchmove", this.pan, { passive: true });
    host.addEventListener("wheel", this.pan, { passive: true });
    host.addEventListener("click", this.tap);
    host.addEventListener("compositionupdate", this.composition);
    term.textarea?.setAttribute("autocomplete", "off");
    this.sync();
  }

  measure() {
    const style = getComputedStyle(this.host);
    const height = Math.max(1, this.host.clientHeight - parseFloat(style.paddingTop) - parseFloat(style.paddingBottom));
    const width = this.host.clientWidth;
    const contentWidth = width - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
    const v = window.visualViewport;
    const held = this.keyboard.held;
    const full = this.keyboard.measure({
      width,
      height,
      viewportHeight: v?.height || window.innerHeight,
      layoutHeight: document.documentElement.clientHeight,
      focused: this.host.contains(document.activeElement),
      coarse: matchMedia("(pointer: coarse)").matches,
      scale: v?.scale || 1,
    });
    if (this.keyboard.held && !held) this.follow = true;
    if (this.box.style.height !== full + "px") this.box.style.height = full + "px";
    if (!this.keyboard.held && this.host.scrollTop) this.host.scrollTop = 0;
    this.schedule();
    return { width: contentWidth, height: full };
  }

  typed() {
    this.follow = true;
    this.schedule();
  }

  schedule() {
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => { this.frame = 0; this.sync(); });
  }

  sync() {
    const { term, host } = this;
    let screen = this._screen;
    if (!screen || !screen.isConnected) {
      screen = term.element?.querySelector(".xterm-screen") || null;
      this._screen = screen;
    }
    if (!screen || !host.clientWidth || !host.classList.contains("interactive")) return;
    const row = screen.offsetHeight / term.rows;
    const cell = screen.offsetWidth / term.cols;
    const buffer = term.buffer.active;
    const y = (buffer.cursorY + buffer.baseY - buffer.viewportY) * row;
    // Read geometry together, before scrolling or moving the input helpers.
    // Reading it again after those writes forces another terminal-wide layout.
    const h = host.getBoundingClientRect(), s = screen.getBoundingClientRect();
    let preedit = this._preedit;
    if (!preedit || !preedit.isConnected) {
      preedit = term.element.querySelector(".composition-view") || null;
      this._preedit = preedit;
    }
    const preeditWidth = preedit?.scrollWidth || cell;
    let scrollTop = host.scrollTop;
    if (this.keyboard.held && this.follow && !term.hasSelection()) {
      if (this._padBottom == null) {
        this._padBottom = parseFloat(getComputedStyle(host).paddingBottom) || 0;
      }
      const bottom = this.box.offsetTop + y + row;
      scrollTop = Math.max(0, Math.min(host.scrollHeight - host.clientHeight,
        bottom - host.clientHeight + this._padBottom));
    }
    // overflow:hidden is still scrollable when the browser reveals an IME
    // caret. Clear old offsets, then keep both input anchors inside the host.
    const screenLeft = s.left + host.scrollLeft + this.box.scrollLeft + term.element.scrollLeft;
    const screenTop = s.top - (scrollTop - host.scrollTop);
    const left = Math.max(0, h.left + host.clientLeft - screenLeft);
    const top = Math.max(0, h.top + host.clientTop - screenTop);
    const right = Math.max(left + 1, Math.min(s.width, h.left + host.clientWidth - screenLeft));
    const bottom = Math.max(top + 1, Math.min(s.height, h.top + host.clientHeight - screenTop));
    const x = Math.max(left, Math.min(buffer.cursorX * cell, right - 1));
    const inputY = Math.max(top, Math.min(y, bottom - Math.min(row, bottom - top)));
    const preeditX = Math.max(left, Math.min(x, right - Math.min(preeditWidth, right - left)));
    if (host.scrollTop !== scrollTop) host.scrollTop = scrollTop;
    for (const node of [host, this.box, term.element]) if (node.scrollLeft) node.scrollLeft = 0;
    // Custom properties on the terminal root inherit into every rendered cell.
    // Keep changing caret coordinates on just the two input elements instead.
    this.position(term.textarea, { "input-x": x, "input-y": inputY, "input-height": Math.max(1, Math.min(row, bottom - top)) });
    this.position(preedit, { "preedit-x": preeditX, "input-y": inputY, "preedit-width": right - preeditX });
  }

  position(node, values) {
    if (!node) return;
    for (const [name, value] of Object.entries(values)) {
      const key = "--carrel-" + name, px = value + "px";
      if (node.style.getPropertyValue(key) !== px) node.style.setProperty(key, px);
    }
  }

  dispose() {
    cancelAnimationFrame(this.frame);
    this.touchScroll.dispose();
    for (const d of this.disposables) d.dispose();
    this.host.removeEventListener("scroll", this.scroll);
    this.host.removeEventListener("touchmove", this.pan);
    this.host.removeEventListener("wheel", this.pan);
    this.host.removeEventListener("click", this.tap);
    this.host.removeEventListener("compositionupdate", this.composition);
  }
}

// xterm 6's virtual viewport handles wheels, but has no touch scrolling.
// Keep normal-buffer history local; full-screen programs receive xterm's
// usual wheel protocol. A drag never becomes a tap that opens the keyboard.
const MOMENTUM_TAU = 380; // ms exponential decay constant
const MOMENTUM_MIN_START = 0.08; // px/ms
const MOMENTUM_MIN_STOP = 0.02; // px/ms
const MOMENTUM_MAX_VELOCITY = 6; // px/ms
const MOMENTUM_WINDOW_MS = 100;
const MOMENTUM_PAUSE_MS = 80;

export class TerminalTouchScroll {
  constructor(term, host, onPan) {
    this.term = term;
    this.host = host;
    this.onPan = onPan;
    this.momentumFrame = 0;
    this.momentum = null;
    this.start = (ev) => {
      const wasCoasting = Boolean(this.momentum && Math.abs(this.momentum.v) >= 0.15);
      this.stopMomentum();
      this.gesture = null;
      this.dragged = wasCoasting;
      if (ev.touches.length !== 1 || term.hasSelection()) return;
      const t = ev.touches[0];
      const screen = term.element?.querySelector(".xterm-screen") || null;
      const row = screen && term.rows > 0 ? screen.getBoundingClientRect().height / term.rows : 0;
      const time = this.eventTime(ev);
      this.gesture = {
        id: t.identifier,
        x: t.clientX,
        y: t.clientY,
        lastX: t.clientX,
        lastY: t.clientY,
        lastTime: time,
        samples: [{ y: t.clientY, t: time }],
        rest: 0,
        moving: false,
        screen,
        row,
      };
    };
    this.move = (ev) => this.moveTouch(ev);
    this.end = (ev) => this.endTouch(ev);
    this.cancel = () => { this.stopMomentum(); this.gesture = null; };
    this.click = (ev) => {
      if (!this.dragged) return;
      ev.preventDefault();
      ev.stopImmediatePropagation();
      this.dragged = false;
    };
    host.addEventListener("touchstart", this.start, { passive: true });
    host.addEventListener("touchmove", this.move, { passive: false });
    host.addEventListener("touchend", this.end, { passive: true });
    host.addEventListener("touchcancel", this.cancel, { passive: true });
    host.addEventListener("click", this.click, true);
  }

  eventTime(ev) {
    return typeof ev?.timeStamp === "number" && ev.timeStamp > 0 ? ev.timeStamp : performance.now();
  }

  stopMomentum() {
    if (this.momentumFrame && typeof cancelAnimationFrame === "function") {
      cancelAnimationFrame(this.momentumFrame);
    }
    this.momentumFrame = 0;
    this.momentum = null;
  }

  moveTouch(ev) {
    const g = this.gesture;
    if (!g) return;
    if (ev.touches.length !== 1 || this.term.hasSelection()) { this.gesture = null; return; }
    const t = ev.touches[0];
    if (t.identifier !== g.id) return;
    if (!g.moving) {
      const dx = Math.abs(t.clientX - g.x), dy = Math.abs(t.clientY - g.y);
      if (Math.max(dx, dy) < 6) return;
      if (dx > dy) { this.gesture = null; return; }
      g.moving = true;
    }
    if (!ev.cancelable) { this.gesture = null; return; }
    ev.preventDefault();
    this.dragged = true;
    const time = this.eventTime(ev);
    const delta = g.lastY - t.clientY;
    g.lastX = t.clientX;
    g.lastY = t.clientY;
    g.lastTime = time;
    g.samples.push({ y: t.clientY, t: time });
    const cutoff = time - MOMENTUM_WINDOW_MS;
    while (g.samples.length > 2 && g.samples[0].t < cutoff) g.samples.shift();
    this.applyDelta(delta, g);
    this.onPan();
  }

  endTouch(ev) {
    const g = this.gesture;
    this.gesture = null;
    if (!g || !g.moving || this.term.hasSelection() || typeof requestAnimationFrame !== "function") return;
    const time = this.eventTime(ev);
    if (time - g.lastTime > MOMENTUM_PAUSE_MS || g.samples.length < 2) return;
    const first = g.samples[0];
    const last = g.samples[g.samples.length - 1];
    const dt = last.t - first.t;
    if (dt < 4) return;
    const v = Math.max(-MOMENTUM_MAX_VELOCITY, Math.min(MOMENTUM_MAX_VELOCITY, (first.y - last.y) / dt));
    if (Math.abs(v) < MOMENTUM_MIN_START) return;
    this.momentum = {
      v,
      rest: g.rest,
      screen: g.screen,
      row: g.row,
      lastX: g.lastX,
      lastY: g.lastY,
      lastTime: performance.now(),
    };
    this.momentumFrame = requestAnimationFrame((ts) => this.stepMomentum(ts));
  }

  stepMomentum(frameTime) {
    this.momentumFrame = 0;
    const m = this.momentum;
    if (!m || this.term.hasSelection() || (this.term.element && this.term.element.isConnected === false)) {
      this.stopMomentum();
      return;
    }
    const now = typeof frameTime === "number" && frameTime > 0 ? frameTime : performance.now();
    const dt = Math.min(32, Math.max(1, now - m.lastTime));
    m.lastTime = now;
    const decay = Math.exp(-dt / MOMENTUM_TAU);
    const delta = m.v * MOMENTUM_TAU * (1 - decay);
    m.v *= decay;
    const canContinue = this.applyDelta(delta, m);
    this.onPan();
    if (!canContinue || Math.abs(m.v) < MOMENTUM_MIN_STOP) {
      this.stopMomentum();
      return;
    }
    this.momentumFrame = requestAnimationFrame((ts) => this.stepMomentum(ts));
  }

  applyDelta(delta, state) {
    const { term, host } = this;
    const screen = state.screen && state.screen.isConnected !== false ? state.screen : (state.screen = term.element?.querySelector(".xterm-screen") || null);
    let row = state.row;
    if (!(row > 0) && screen && term.rows > 0) {
      row = screen.getBoundingClientRect().height / term.rows;
      state.row = row;
    }
    if (!(row > 0)) return false;

    let movedAny = false;
    // With the keyboard up the host exposes only part of the held grid.
    // Move through that part and the scrollback as one continuous surface.
    if (delta < 0 && host.scrollTop > 0) {
      const before = host.scrollTop;
      const used = Math.min(before, -delta);
      host.scrollTop = before - used;
      if (host.scrollTop !== before) movedAny = true;
      delta += used;
    }
    const buffer = term.buffer.active;
    if (buffer.type === "normal") {
      state.rest += delta;
      const lines = Math.trunc(state.rest / row);
      const target = Math.max(0, Math.min(buffer.baseY, buffer.viewportY + lines));
      const moved = target - buffer.viewportY;
      if (moved) {
        term.scrollLines(moved);
        movedAny = true;
      }
      state.rest -= moved * row;
      if (buffer.viewportY === buffer.baseY && state.rest > 0) {
        const before = host.scrollTop;
        host.scrollTop += state.rest;
        if (host.scrollTop !== before) movedAny = true;
        state.rest = 0;
        if (!movedAny) return false;
      } else if (buffer.viewportY === 0 && state.rest < 0) {
        state.rest = 0;
        if (host.scrollTop === 0 && !movedAny) return false;
      }
    } else {
      // Read-only viewers must not send navigation keys to a shared CLI.
      if (!term.options.disableStdin) {
        state.rest += delta;
        const lines = Math.trunc(state.rest / row);
        state.rest -= lines * row;
        for (let i = 0; i < Math.abs(lines); i++) {
          screen.dispatchEvent(new WheelEvent("wheel", { bubbles: true, cancelable: true,
            clientX: state.lastX, clientY: state.lastY, deltaY: Math.sign(lines), deltaMode: 1 }));
        }
      }
      if (delta > 0) host.scrollTop += delta;
    }
    return true;
  }

  dispose() {
    this.stopMomentum();
    this.host.removeEventListener("touchstart", this.start);
    this.host.removeEventListener("touchmove", this.move);
    this.host.removeEventListener("touchend", this.end);
    this.host.removeEventListener("touchcancel", this.cancel);
    this.host.removeEventListener("click", this.click, true);
    this.gesture = null;
  }
}
