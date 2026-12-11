import type { Terminal as XTerm } from "@xterm/xterm";

const MOMENTUM_TAU = 380; // ms exponential decay constant
const MOMENTUM_MIN_START = 0.08; // px/ms
const MOMENTUM_MIN_STOP = 0.02; // px/ms
const MOMENTUM_MAX_VELOCITY = 6; // px/ms
const MOMENTUM_WINDOW_MS = 100;
const MOMENTUM_PAUSE_MS = 80;

interface ScrollSurface {
  rest: number;
  screen: HTMLElement | null;
  row: number;
  lastX: number;
  lastY: number;
}

/**
 * xterm.js v6's virtual viewport handles mouse wheels but does not implement
 * single-finger touch scrolling on mobile. This adapter translates vertical
 * touch drags into local normal-buffer scrollback (or wheel events for
 * alternate-screen TUIs) with inertial momentum scrolling after liftoff, and
 * suppresses the trailing click so dragging or catching a fling never opens
 * the soft keyboard.
 */
export function attachTerminalTouchScroll(term: XTerm, host: HTMLElement): () => void {
  let gesture: (ScrollSurface & {
    id: number;
    x: number;
    y: number;
    lastTime: number;
    samples: Array<{ y: number; t: number }>;
    moving: boolean;
  }) | null = null;
  let momentum: (ScrollSurface & {
    v: number;
    lastTime: number;
  }) | null = null;
  let momentumFrame = 0;
  let dragged = false;

  const getScreen = () => term.element?.querySelector<HTMLElement>(".xterm-screen") || null;

  const eventTime = (ev: TouchEvent) =>
    typeof ev.timeStamp === "number" && ev.timeStamp > 0 ? ev.timeStamp : performance.now();

  const stopMomentum = () => {
    if (momentumFrame) {
      window.cancelAnimationFrame(momentumFrame);
      momentumFrame = 0;
    }
    momentum = null;
  };

  const applyDelta = (delta: number, state: ScrollSurface): boolean => {
    const screen = state.screen && state.screen.isConnected ? state.screen : (state.screen = getScreen());
    let row = state.row;
    if (!(row > 0) && screen && term.rows > 0) {
      row = screen.getBoundingClientRect().height / term.rows;
      state.row = row;
    }
    if (!(row > 0)) return false;

    const buffer = term.buffer.active;
    if (buffer.type === "normal") {
      state.rest += delta;
      const lines = Math.trunc(state.rest / row);
      let moved = 0;
      if (lines !== 0) {
        const target = Math.max(0, Math.min(buffer.baseY, buffer.viewportY + lines));
        moved = target - buffer.viewportY;
        if (moved !== 0) {
          term.scrollLines(moved);
        }
        state.rest -= moved * row;
      }
      if (buffer.viewportY === 0 && state.rest < 0) {
        state.rest = 0;
        if (moved === 0) return false;
      } else if (buffer.viewportY === buffer.baseY && state.rest > 0) {
        state.rest = 0;
        if (moved === 0) return false;
      }
      return true;
    }

    if (screen && !term.options.disableStdin) {
      state.rest += delta;
      const lines = Math.trunc(state.rest / row);
      state.rest -= lines * row;
      for (let i = 0; i < Math.abs(lines); i++) {
        screen.dispatchEvent(
          new WheelEvent("wheel", {
            bubbles: true,
            cancelable: true,
            clientX: state.lastX,
            clientY: state.lastY,
            deltaY: Math.sign(lines),
            deltaMode: 1,
          })
        );
      }
      return true;
    }
    return false;
  };

  const stepMomentum = (frameTime: number) => {
    momentumFrame = 0;
    const m = momentum;
    if (!m || term.hasSelection() || (term.element && !term.element.isConnected)) {
      stopMomentum();
      return;
    }
    const now = typeof frameTime === "number" && frameTime > 0 ? frameTime : performance.now();
    const dt = Math.min(32, Math.max(1, now - m.lastTime));
    m.lastTime = now;
    const decay = Math.exp(-dt / MOMENTUM_TAU);
    const delta = m.v * MOMENTUM_TAU * (1 - decay);
    m.v *= decay;

    const canContinue = applyDelta(delta, m);
    if (!canContinue || Math.abs(m.v) < MOMENTUM_MIN_STOP) {
      stopMomentum();
      return;
    }
    momentumFrame = window.requestAnimationFrame(stepMomentum);
  };

  const onTouchStart = (ev: TouchEvent) => {
    const wasCoasting = Boolean(momentum && Math.abs(momentum.v) >= 0.15);
    stopMomentum();
    gesture = null;
    dragged = wasCoasting;
    if (ev.touches.length !== 1 || term.hasSelection()) return;
    const t = ev.touches[0];
    const screen = getScreen();
    const row = screen && term.rows > 0 ? screen.getBoundingClientRect().height / term.rows : 0;
    const time = eventTime(ev);
    gesture = {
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

  const onTouchMove = (ev: TouchEvent) => {
    const g = gesture;
    if (!g) return;
    if (ev.touches.length !== 1 || term.hasSelection()) {
      gesture = null;
      return;
    }
    const t = ev.touches[0];
    if (t.identifier !== g.id) return;

    if (!g.moving) {
      const dx = Math.abs(t.clientX - g.x);
      const dy = Math.abs(t.clientY - g.y);
      if (Math.max(dx, dy) < 6) return;
      if (dx > dy) {
        gesture = null;
        return;
      }
      g.moving = true;
    }

    if (!ev.cancelable) {
      gesture = null;
      return;
    }
    ev.preventDefault();
    dragged = true;

    const time = eventTime(ev);
    const delta = g.lastY - t.clientY;
    g.lastX = t.clientX;
    g.lastY = t.clientY;
    g.lastTime = time;
    g.samples.push({ y: t.clientY, t: time });
    const cutoff = time - MOMENTUM_WINDOW_MS;
    while (g.samples.length > 2 && g.samples[0].t < cutoff) {
      g.samples.shift();
    }

    applyDelta(delta, g);
  };

  const onTouchEnd = (ev: TouchEvent) => {
    const g = gesture;
    gesture = null;
    if (!g || !g.moving || term.hasSelection()) return;
    const time = eventTime(ev);
    if (time - g.lastTime > MOMENTUM_PAUSE_MS || g.samples.length < 2) return;
    const first = g.samples[0];
    const last = g.samples[g.samples.length - 1];
    const dt = last.t - first.t;
    if (dt < 4) return;
    const v = Math.max(
      -MOMENTUM_MAX_VELOCITY,
      Math.min(MOMENTUM_MAX_VELOCITY, (first.y - last.y) / dt)
    );
    if (Math.abs(v) < MOMENTUM_MIN_START) return;

    momentum = {
      v,
      rest: g.rest,
      screen: g.screen,
      row: g.row,
      lastX: g.lastX,
      lastY: g.lastY,
      lastTime: performance.now(),
    };
    momentumFrame = window.requestAnimationFrame(stepMomentum);
  };

  const onTouchCancel = () => {
    stopMomentum();
    gesture = null;
  };

  const onClickCapture = (ev: MouseEvent) => {
    if (!dragged) return;
    ev.preventDefault();
    ev.stopImmediatePropagation();
    dragged = false;
  };

  host.addEventListener("touchstart", onTouchStart, { passive: true });
  host.addEventListener("touchmove", onTouchMove, { passive: false });
  host.addEventListener("touchend", onTouchEnd, { passive: true });
  host.addEventListener("touchcancel", onTouchCancel, { passive: true });
  host.addEventListener("click", onClickCapture, true);

  return () => {
    stopMomentum();
    host.removeEventListener("touchstart", onTouchStart);
    host.removeEventListener("touchmove", onTouchMove);
    host.removeEventListener("touchend", onTouchEnd);
    host.removeEventListener("touchcancel", onTouchCancel);
    host.removeEventListener("click", onClickCapture, true);
    gesture = null;
  };
}
