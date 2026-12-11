import type { Terminal as XTerm } from "@xterm/xterm";

/**
 * xterm.js v6's virtual viewport handles mouse wheels but does not implement
 * single-finger touch scrolling on mobile. This adapter translates vertical
 * touch drags into local normal-buffer scrollback (or wheel events for
 * alternate-screen TUIs) and suppresses the trailing click so dragging never
 * accidentally opens the soft keyboard.
 */
export function attachTerminalTouchScroll(term: XTerm, host: HTMLElement): () => void {
  let gesture: {
    id: number;
    x: number;
    y: number;
    lastY: number;
    rest: number;
    moving: boolean;
    screen: HTMLElement | null;
    row: number;
  } | null = null;
  let dragged = false;

  const getScreen = () => term.element?.querySelector<HTMLElement>(".xterm-screen") || null;

  const onTouchStart = (ev: TouchEvent) => {
    gesture = null;
    dragged = false;
    if (ev.touches.length !== 1 || term.hasSelection()) return;
    const t = ev.touches[0];
    const screen = getScreen();
    const row = screen && term.rows > 0 ? screen.getBoundingClientRect().height / term.rows : 0;
    gesture = {
      id: t.identifier,
      x: t.clientX,
      y: t.clientY,
      lastY: t.clientY,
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

    const delta = g.lastY - t.clientY;
    g.lastY = t.clientY;

    const screen = g.screen && g.screen.isConnected ? g.screen : (g.screen = getScreen());
    let row = g.row;
    if (!(row > 0) && screen && term.rows > 0) {
      row = screen.getBoundingClientRect().height / term.rows;
      g.row = row;
    }
    if (!(row > 0)) return;

    const buffer = term.buffer.active;
    if (buffer.type === "normal") {
      g.rest += delta;
      const lines = Math.trunc(g.rest / row);
      if (lines !== 0) {
        const target = Math.max(0, Math.min(buffer.baseY, buffer.viewportY + lines));
        const moved = target - buffer.viewportY;
        if (moved !== 0) {
          term.scrollLines(moved);
        }
        g.rest -= moved * row;
      }
      if ((buffer.viewportY === 0 && g.rest < 0) || (buffer.viewportY === buffer.baseY && g.rest > 0)) {
        g.rest = 0;
      }
    } else if (screen && !term.options.disableStdin) {
      g.rest += delta;
      const lines = Math.trunc(g.rest / row);
      g.rest -= lines * row;
      for (let i = 0; i < Math.abs(lines); i++) {
        screen.dispatchEvent(
          new WheelEvent("wheel", {
            bubbles: true,
            cancelable: true,
            clientX: t.clientX,
            clientY: t.clientY,
            deltaY: Math.sign(lines),
            deltaMode: 1,
          })
        );
      }
    }
  };

  const onTouchEnd = () => {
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
  host.addEventListener("touchcancel", onTouchEnd, { passive: true });
  host.addEventListener("click", onClickCapture, true);

  return () => {
    host.removeEventListener("touchstart", onTouchStart);
    host.removeEventListener("touchmove", onTouchMove);
    host.removeEventListener("touchend", onTouchEnd);
    host.removeEventListener("touchcancel", onTouchEnd);
    host.removeEventListener("click", onClickCapture, true);
    gesture = null;
  };
}
