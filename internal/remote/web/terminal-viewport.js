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
    this.scroll = () => this.sync();
    this.composition = () => { this.follow = true; this.sync(); };
    this.pan = () => { this.follow = false; };
    this.tap = () => this.typed();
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
    const v = window.visualViewport;
    const held = this.keyboard.held;
    const full = this.keyboard.measure({
      width: this.host.clientWidth,
      height,
      viewportHeight: v?.height || window.innerHeight,
      layoutHeight: document.documentElement.clientHeight,
      focused: this.host.contains(document.activeElement),
      coarse: matchMedia("(pointer: coarse)").matches,
      scale: v?.scale || 1,
    });
    if (this.keyboard.held && !held) this.follow = true;
    this.box.style.height = full + "px";
    if (!this.keyboard.held) this.host.scrollTop = 0;
    this.schedule();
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
    const screen = term.element?.querySelector(".xterm-screen");
    if (!screen || !host.clientWidth || !host.classList.contains("interactive")) return;
    const row = screen.offsetHeight / term.rows;
    const cell = screen.offsetWidth / term.cols;
    const buffer = term.buffer.active;
    const y = (buffer.cursorY + buffer.baseY - buffer.viewportY) * row;
    if (this.keyboard.held && this.follow && !term.hasSelection()) {
      const bottom = this.box.offsetTop + y + row;
      host.scrollTop = Math.max(0, bottom - host.clientHeight + parseFloat(getComputedStyle(host).paddingBottom));
    }
    // overflow:hidden is still scrollable when the browser reveals an IME
    // caret. Clear old offsets, then keep both input anchors inside the host.
    host.scrollLeft = this.box.scrollLeft = term.element.scrollLeft = 0;
    const h = host.getBoundingClientRect(), s = screen.getBoundingClientRect();
    const left = Math.max(0, h.left + host.clientLeft - s.left);
    const top = Math.max(0, h.top + host.clientTop - s.top);
    const right = Math.max(left + 1, Math.min(s.width, h.left + host.clientWidth - s.left));
    const bottom = Math.max(top + 1, Math.min(s.height, h.top + host.clientHeight - s.top));
    const x = Math.max(left, Math.min(buffer.cursorX * cell, right - 1));
    const inputY = Math.max(top, Math.min(y, bottom - Math.min(row, bottom - top)));
    const preedit = term.element.querySelector(".composition-view");
    const preeditWidth = Math.min(preedit?.scrollWidth || cell, right - left);
    const preeditX = Math.max(left, Math.min(x, right - preeditWidth));
    const values = { "input-x": x, "input-y": inputY, "input-height": Math.max(1, Math.min(row, bottom - top)), "preedit-x": preeditX, "preedit-width": right - preeditX };
    for (const [name, value] of Object.entries(values)) term.element.style.setProperty("--carrel-" + name, value + "px");
    term.element.classList.add("bounded-input");
  }

  dispose() {
    cancelAnimationFrame(this.frame);
    for (const d of this.disposables) d.dispose();
    this.host.removeEventListener("scroll", this.scroll);
    this.host.removeEventListener("touchmove", this.pan);
    this.host.removeEventListener("wheel", this.pan);
    this.host.removeEventListener("click", this.tap);
    this.host.removeEventListener("compositionupdate", this.composition);
  }
}
