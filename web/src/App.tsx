import { AnimatePresence, MotionConfig, motion } from "framer-motion";
import {
  AlertTriangle,
  Bell,
  ChevronDown,
  ChevronLeft,
  ExternalLink,
  FolderGit2,
  Laptop,
  Monitor,
  Moon,
  Plus,
  RefreshCw,
  Sun,
  Terminal,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Drawer } from "vaul";
import { useShallow } from "zustand/react/shallow";
import { AddDeviceSheet } from "./components/AddDeviceSheet";
import { DeviceSwitcherSheet } from "./components/DeviceSwitcherSheet";
import { NewSessionSheet } from "./components/NewSessionSheet";
import { PushSheet } from "./components/PushSheet";
import { RemoteInspector } from "./components/RemoteInspector";
import { SessionDetail } from "./components/SessionDetail";
import { SessionList } from "./components/SessionList";
import { useTheme } from "./core/theme";
import { useCarrelStore } from "./store/useCarrelStore";

export function App() {
  const {
    hasDevices,
    hostName,
    connState,
    errorText,
    mixedContentURL,
    selectedSessionId,
    mobileTab,
    inspectorOpen,
    pushEnabled,
    toastText,
    bootstrap,
    retryConnect,
    refreshPush,
    selectSession,
    setMobileTab,
    setInspectorOpen,
    setInspectorTarget,
  } = useCarrelStore(
    useShallow((s) => ({
      hasDevices: s.devices.length > 0,
      hostName: s.hostName,
      connState: s.connState,
      errorText: s.errorText,
      mixedContentURL: s.mixedContentURL,
      selectedSessionId: s.selectedSessionId,
      mobileTab: s.mobileTab,
      inspectorOpen: s.inspectorOpen,
      pushEnabled: s.pushState.enabled,
      toastText: s.toastText,
      bootstrap: s.bootstrap,
      retryConnect: s.retryConnect,
      refreshPush: s.refreshPush,
      selectSession: s.selectSession,
      setMobileTab: s.setMobileTab,
      setInspectorOpen: s.setInspectorOpen,
      setInspectorTarget: s.setInspectorTarget,
    }))
  );

  const { mode: themeMode, cycle: cycleTheme } = useTheme();
  const [switcherOpen, setSwitcherOpen] = useState(false);
  const [addDeviceOpen, setAddDeviceOpen] = useState(false);
  const [newSessionOpen, setNewSessionOpen] = useState(false);
  const [pushOpen, setPushOpen] = useState(false);
  const [newSessionProjectId, setNewSessionProjectId] = useState<string | undefined>(undefined);
  const [desktopSideTab, setDesktopSideTab] = useState<"sessions" | "projects">("sessions");
  const [isDesktop, setIsDesktop] = useState(() =>
    typeof window !== "undefined" ? window.matchMedia("(min-width: 768px)").matches : true
  );
  const mobileDetailRef = useRef<HTMLDivElement | null>(null);
  const edgeBackRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const mq = window.matchMedia("(min-width: 768px)");
    const onChange = () => setIsDesktop(mq.matches);
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);

  // Mobile left-edge swipe back from session detail to session list.
  useEffect(() => {
    if (isDesktop || !selectedSessionId || inspectorOpen || switcherOpen || addDeviceOpen || newSessionOpen || pushOpen) {
      return;
    }
    const target = mobileDetailRef.current;
    const indicator = edgeBackRef.current;
    if (!target || !indicator) return;

    const EDGE_WIDTH = 36;
    const SLOP = 10;
    const reducedMotion = () => window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches ?? false;
    let swipe: {
      id: number;
      startX: number;
      startY: number;
      lastX: number;
      lastTime: number;
      vx: number;
      locked: boolean;
    } | null = null;
    let anim: Animation | null = null;

    const hideIndicator = () => {
      indicator.style.display = "none";
      indicator.style.opacity = "";
      indicator.style.transform = "";
      indicator.dataset.ready = "false";
    };

    const resetTarget = () => {
      target.style.transform = "";
      target.style.boxShadow = "";
      target.style.willChange = "";
    };

    const cancelSwipe = () => {
      if (!swipe) return;
      swipe = null;
      hideIndicator();
      resetTarget();
    };

    const onTouchStart = (ev: TouchEvent) => {
      if (anim) {
        anim.cancel();
        anim = null;
      }
      swipe = null;
      if (ev.touches.length !== 1) return;
      if (window.getSelection?.()?.toString()) return;
      const t = ev.touches[0];
      if (t.clientX > EDGE_WIDTH) return;
      const now = typeof ev.timeStamp === "number" && ev.timeStamp > 0 ? ev.timeStamp : performance.now();
      swipe = {
        id: t.identifier,
        startX: t.clientX,
        startY: t.clientY,
        lastX: t.clientX,
        lastTime: now,
        vx: 0,
        locked: false,
      };
    };

    const onTouchMove = (ev: TouchEvent) => {
      if (!swipe) return;
      if (ev.touches.length !== 1) {
        cancelSwipe();
        return;
      }
      const t = ev.touches[0];
      if (t.identifier !== swipe.id) return;
      const dx = t.clientX - swipe.startX;
      const dy = t.clientY - swipe.startY;
      if (!swipe.locked) {
        if (Math.abs(dy) >= SLOP && Math.abs(dy) >= Math.abs(dx)) {
          swipe = null;
          return;
        }
        if (dx < SLOP || dx <= Math.abs(dy) * 1.25) return;
        if (!ev.cancelable) {
          swipe = null;
          return;
        }
        swipe.locked = true;
        const top = Math.max(80, Math.min(window.innerHeight - 80, swipe.startY));
        indicator.style.top = `${top}px`;
        indicator.style.display = "flex";
        target.style.boxShadow = "-8px 0 28px rgba(0, 0, 0, 0.28)";
        target.style.willChange = "transform";
      }
      if (ev.cancelable) ev.preventDefault();
      const clampedDx = Math.max(0, dx);
      const now = typeof ev.timeStamp === "number" && ev.timeStamp > 0 ? ev.timeStamp : performance.now();
      const dt = now - swipe.lastTime;
      if (dt >= 4) {
        swipe.vx = (t.clientX - swipe.lastX) / dt;
        swipe.lastX = t.clientX;
        swipe.lastTime = now;
      }
      const triggerDx = Math.min(88, window.innerWidth * 0.28);
      const progress = Math.min(1, clampedDx / triggerDx);
      indicator.dataset.ready = progress >= 1 ? "true" : "false";
      indicator.style.opacity = String(Math.min(1, progress * 1.25));
      indicator.style.transform = `translate3d(${Math.min(clampedDx * 0.45, 42)}px, -50%, 0) scale(${0.82 + 0.18 * progress})`;
      target.style.transform = `translate3d(${clampedDx}px, 0, 0)`;
    };

    const onTouchEnd = (ev: TouchEvent) => {
      const g = swipe;
      swipe = null;
      if (!g || !g.locked) return;
      hideIndicator();
      const changed = Array.from(ev.changedTouches || []).find((x) => x.identifier === g.id);
      const dx = Math.max(0, (changed ? changed.clientX : g.lastX) - g.startX);
      const triggerDx = Math.min(88, window.innerWidth * 0.28);
      const committed = dx >= triggerDx || (g.vx >= 0.45 && dx >= 32);
      if (committed) {
        if (!reducedMotion() && typeof target.animate === "function") {
          const slideOut = target.animate(
            [
              { transform: `translate3d(${dx}px, 0, 0)` },
              { transform: `translate3d(${window.innerWidth}px, 0, 0)` },
            ],
            { duration: 170, easing: "cubic-bezier(.32, .72, 0, 1)", fill: "forwards" }
          );
          anim = slideOut;
          slideOut.onfinish = () => {
            anim = null;
            slideOut.cancel();
            resetTarget();
            selectSession(null);
          };
          slideOut.oncancel = () => {
            if (anim === slideOut) anim = null;
            resetTarget();
          };
        } else {
          resetTarget();
          selectSession(null);
        }
        return;
      }
      if (dx > 0 && !reducedMotion() && typeof target.animate === "function") {
        anim = target.animate(
          [
            { transform: `translate3d(${dx}px, 0, 0)` },
            { transform: "translate3d(0, 0, 0)" },
          ],
          { duration: 200, easing: "cubic-bezier(.32, .72, 0, 1)" }
        );
        anim.onfinish = anim.oncancel = () => {
          anim = null;
          resetTarget();
        };
      } else {
        resetTarget();
      }
    };

    target.addEventListener("touchstart", onTouchStart, { passive: true });
    target.addEventListener("touchmove", onTouchMove, { passive: false });
    target.addEventListener("touchend", onTouchEnd, { passive: true });
    target.addEventListener("touchcancel", cancelSwipe, { passive: true });
    return () => {
      if (anim) anim.cancel();
      hideIndicator();
      resetTarget();
      target.removeEventListener("touchstart", onTouchStart);
      target.removeEventListener("touchmove", onTouchMove);
      target.removeEventListener("touchend", onTouchEnd);
      target.removeEventListener("touchcancel", cancelSwipe);
    };
  }, [isDesktop, selectedSessionId, inspectorOpen, switcherOpen, addDeviceOpen, newSessionOpen, pushOpen, selectSession]);

  useEffect(() => {
    const vv = window.visualViewport;
    if (!vv) return;
    let raf = 0;
    let lastH = -1;
    let lastTop = -1;
    let lastKb = false;
    const sync = () => {
      raf = 0;
      const root = document.documentElement;
      const h = Math.max(200, Math.round(vv.height));
      const top = Math.max(0, Math.round(vv.offsetTop));
      if (Math.abs(h - lastH) >= 2) {
        lastH = h;
        root.style.setProperty("--app-height", `${h}px`);
      }
      if (Math.abs(top - lastTop) >= 2) {
        lastTop = top;
        root.style.setProperty("--app-top", `${top}px`);
      }
      const keyboardOpen = window.innerHeight - vv.height > 100;
      if (keyboardOpen !== lastKb) {
        lastKb = keyboardOpen;
        if (keyboardOpen) {
          root.dataset.keyboard = "open";
        } else {
          delete root.dataset.keyboard;
        }
      }
    };
    const schedule = () => {
      if (!raf) raf = window.requestAnimationFrame(sync);
    };
    sync();
    vv.addEventListener("resize", schedule);
    vv.addEventListener("scroll", schedule);
    return () => {
      if (raf) window.cancelAnimationFrame(raf);
      vv.removeEventListener("resize", schedule);
      vv.removeEventListener("scroll", schedule);
    };
  }, []);

  useEffect(() => {
    bootstrap();
  }, [bootstrap]);

  const handleOpenNewSession = (projectId?: string) => {
    setNewSessionProjectId(projectId);
    setNewSessionOpen(true);
  };

  const handleInspectProject = (projectId: string, checkoutId?: string) => {
    setInspectorTarget(projectId, checkoutId);
    setInspectorOpen(true);
  };

  const statusColor =
    connState === "connected"
      ? "bg-[var(--green)]"
      : connState === "connecting"
        ? "bg-[var(--amber)] animate-pulse"
        : connState === "error" || connState === "offline"
          ? "bg-[var(--red)]"
          : "bg-[var(--faint)]";

  const hasDevice = hasDevices || connState === "connecting" || connState === "connected";

  return (
    <MotionConfig reducedMotion="user">
      <div className="relative flex h-full w-full flex-col overflow-hidden bg-[var(--canvas)] text-[var(--fg)]">
        {/* Global Top Bar (Mobile: hidden when inside session detail to maximize viewport; Desktop: always shown) */}
        <header
          className={`z-20 shrink-0 items-center justify-between gap-3 border-b border-[var(--border)] bg-[var(--surface)]/85 pb-2.5 pl-[max(0.875rem,env(safe-area-inset-left))] pr-[max(0.875rem,env(safe-area-inset-right))] pt-[calc(env(safe-area-inset-top,0px)+0.625rem)] backdrop-blur-xl ${
            selectedSessionId ? "hidden md:flex" : "flex"
          }`}
        >
          <div className="flex items-center gap-2.5">
            <div className="flex h-7 w-7 items-center justify-center rounded-lg bg-[var(--accent)] text-[var(--on-accent)]">
              <Terminal className="h-4 w-4" />
            </div>
            <span className="hidden text-[14px] font-semibold tracking-tight sm:inline">Carrel</span>

            {/* Liquid Glass Device Capsule */}
            <motion.button
              type="button"
              whileTap={{ scale: 0.97 }}
              onClick={() => setSwitcherOpen(true)}
              className="liquid-glass-subtle flex items-center gap-2 rounded-full px-3 py-1 text-[12.5px] font-medium text-[var(--fg)] transition-colors hover:border-[var(--border-strong)]"
            >
              <span className={`h-2 w-2 rounded-full ${statusColor}`} />
              <span className="max-w-[160px] truncate">{hostName || "未连接设备"}</span>
              <ChevronDown className="h-3.5 w-3.5 text-[var(--muted)]" />
            </motion.button>
          </div>

          <div className="flex items-center gap-2">
            {(connState === "offline" || connState === "error") && (
              <button
                type="button"
                onClick={retryConnect}
                className="flex items-center gap-1.5 rounded-xl border border-[var(--border)] bg-[var(--elevated)] px-2.5 py-1.5 text-[12px] text-[var(--fg)] hover:border-[var(--border-strong)]"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                <span>重连</span>
              </button>
            )}
            {hasDevice && (
              <button
                type="button"
                onClick={() => {
                  setPushOpen(true);
                  refreshPush();
                }}
                title="推送提醒"
                aria-label="推送提醒"
                aria-pressed={pushEnabled}
                className={`flex h-8 w-8 items-center justify-center rounded-xl border transition-colors ${
                  pushEnabled
                    ? "border-[var(--border-strong)] bg-[var(--accent)] text-[var(--on-accent)]"
                    : "border-[var(--border)] bg-[var(--elevated)] text-[var(--muted)] hover:border-[var(--border-strong)] hover:text-[var(--fg)]"
                }`}
              >
                <Bell className="h-3.5 w-3.5" />
              </button>
            )}
            <button
              type="button"
              onClick={cycleTheme}
              title={
                themeMode === "system"
                  ? "主题：跟随系统"
                  : themeMode === "light"
                    ? "主题：浅色"
                    : "主题：深色"
              }
              aria-label="切换主题"
              className="flex h-8 w-8 items-center justify-center rounded-xl border border-[var(--border)] bg-[var(--elevated)] text-[var(--muted)] hover:border-[var(--border-strong)] hover:text-[var(--fg)]"
            >
              {themeMode === "system" ? (
                <Monitor className="h-3.5 w-3.5" />
              ) : themeMode === "light" ? (
                <Sun className="h-3.5 w-3.5" />
              ) : (
                <Moon className="h-3.5 w-3.5" />
              )}
            </button>
            <button
              type="button"
              onClick={() => setAddDeviceOpen(true)}
              className="flex items-center gap-1.5 rounded-xl border border-[var(--border)] bg-[var(--elevated)] px-2.5 py-1.5 text-[12px] text-[var(--muted)] hover:border-[var(--border-strong)] hover:text-[var(--fg)]"
            >
              <Plus className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">添加设备</span>
            </button>
          </div>
        </header>

        {/* Connection error / Mixed-content banner */}
        <AnimatePresence>
          {errorText && (
            <motion.div
              initial={{ height: 0, opacity: 0 }}
              animate={{ height: "auto", opacity: 1 }}
              exit={{ height: 0, opacity: 0 }}
              className="z-20 shrink-0 overflow-hidden border-b border-[var(--border)] bg-[var(--elevated)]"
            >
              <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-2 text-[12.5px]">
                <div className="flex items-center gap-2 text-[var(--amber)]">
                  <AlertTriangle className="h-4 w-4 shrink-0" />
                  <span className="text-[var(--fg)]">{errorText}</span>
                </div>
                {mixedContentURL && (
                  <a
                    href={mixedContentURL}
                    className="inline-flex items-center gap-1 rounded-lg bg-[var(--accent)] px-2.5 py-1 text-[11.5px] font-medium text-[var(--on-accent)]"
                  >
                    <span>在局域网 HTTP 打开</span>
                    <ExternalLink className="h-3 w-3" />
                  </a>
                )}
              </div>
            </motion.div>
          )}
        </AnimatePresence>

        {/* Main Workspace */}
        {!hasDevice ? (
          /* Onboarding Empty State */
          <div className="flex flex-1 flex-col items-center justify-center p-6 text-center">
            <motion.div
              initial={{ opacity: 0, y: 12, scale: 0.97 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              transition={{ type: "spring", stiffness: 340, damping: 28 }}
              className="liquid-glass max-w-sm rounded-3xl p-7"
            >
              <div className="mx-auto mb-4 flex h-12 w-12 items-center justify-center rounded-2xl bg-[var(--accent)] text-[var(--on-accent)]">
                <Laptop className="h-6 w-6" />
              </div>
              <h1 className="text-[17px] font-semibold tracking-tight text-[var(--fg)]">
                连接你的 Carrel 桌面端
              </h1>
              <p className="mt-2 text-[13px] leading-relaxed text-[var(--muted)]">
                端到端 Noise IK 加密直连。扫描桌面端「设备访问」二维码或粘贴配对链接即可在手机或任意浏览器中协作。
              </p>
              <motion.button
                type="button"
                whileTap={{ scale: 0.97 }}
                onClick={() => setAddDeviceOpen(true)}
                className="mt-5 w-full rounded-xl bg-[var(--accent)] py-2.5 text-[13.5px] font-medium text-[var(--on-accent)]"
              >
                配对新设备
              </motion.button>
            </motion.div>
          </div>
        ) : isDesktop ? (
          /* DESKTOP 3-PANE WORKBENCH (>= 768px) */
          <div className="flex min-h-0 flex-1">
            {/* Left Rail */}
            <aside className="flex w-[300px] shrink-0 flex-col border-r border-[var(--border)] bg-[var(--canvas)] lg:w-[320px]">
              <div className="flex items-center gap-1 border-b border-[var(--border)] px-3 py-2">
                {(["sessions", "projects"] as const).map((tab) => {
                  const active = desktopSideTab === tab;
                  return (
                    <button
                      key={tab}
                      type="button"
                      onClick={() => setDesktopSideTab(tab)}
                      className={`relative flex-1 rounded-lg py-1.5 text-[12px] font-medium transition-colors ${
                        active ? "text-[var(--on-accent)]" : "text-[var(--muted)] hover:text-[var(--fg)]"
                      }`}
                    >
                      {active && (
                        <motion.span
                          layoutId="desktop-side-tab"
                          transition={{ type: "spring", stiffness: 460, damping: 34 }}
                          className="liquid-pill-specular absolute inset-0 rounded-lg bg-[var(--accent)]"
                        />
                      )}
                      <span className="relative z-10">
                        {tab === "sessions" ? "会话" : "项目"}
                      </span>
                    </button>
                  );
                })}
              </div>
              <div className="min-h-0 flex-1">
                <SessionList
                  mode={desktopSideTab}
                  onOpenNewSession={handleOpenNewSession}
                  onInspectProject={handleInspectProject}
                />
              </div>
            </aside>

            {/* Center Detail */}
            <main className="min-w-0 flex-1">
              <SessionDetail onToggleInspector={() => setInspectorOpen(!inspectorOpen)} />
            </main>

            {/* Right Remote Inspector */}
            <AnimatePresence initial={false}>
              {inspectorOpen && (
                <motion.aside
                  initial={{ width: 0, opacity: 0 }}
                  animate={{ width: 380, opacity: 1 }}
                  exit={{ width: 0, opacity: 0 }}
                  transition={{ type: "spring", stiffness: 360, damping: 34 }}
                  className="h-full shrink-0 overflow-hidden border-l border-[var(--border)] bg-[var(--surface)]"
                >
                  <div className="h-full w-[380px]">
                    <RemoteInspector />
                  </div>
                </motion.aside>
              )}
            </AnimatePresence>
          </div>
        ) : (
          /* MOBILE SINGLE-PANE (< 768px) */
          <div className="relative flex min-h-0 flex-1 flex-col">
            {selectedSessionId ? (
              <div key="mobile-detail-pane" className="relative flex min-h-0 flex-1 flex-col">
                <div
                  ref={edgeBackRef}
                  aria-hidden="true"
                  data-ready="false"
                  style={{ display: "none" }}
                  className="pointer-events-none fixed -left-[34px] top-1/2 z-40 h-9 w-9 items-center justify-center rounded-full border border-[var(--border-strong)] bg-[var(--surface)]/90 text-[var(--fg)] shadow-lg backdrop-blur-md transition-colors data-[ready=true]:border-transparent data-[ready=true]:bg-[var(--accent)] data-[ready=true]:text-[var(--on-accent)]"
                >
                  <ChevronLeft className="h-5 w-5" />
                </div>
                <div ref={mobileDetailRef} className="flex min-h-0 flex-1 flex-col bg-[var(--canvas)]">
                  <SessionDetail
                    onBackMobile={() => selectSession(null)}
                    onToggleInspector={() => setInspectorOpen(true)}
                  />
                </div>
              </div>
            ) : (
              <div key="mobile-list-pane" className="relative flex min-h-0 flex-1 flex-col">
                <div className="min-h-0 flex-1">
                  <SessionList
                    mode={mobileTab}
                    onOpenNewSession={handleOpenNewSession}
                    onInspectProject={handleInspectProject}
                  />
                </div>

                {/* Floating Liquid Glass Bottom Tabbar */}
                <div className="pointer-events-none fixed inset-x-0 bottom-[max(0.875rem,calc(env(safe-area-inset-bottom,0px)*0.7))] z-30 flex justify-center px-6">
                  <div className="liquid-glass pointer-events-auto flex items-center gap-1 rounded-full p-1">
                    {(
                      [
                        { id: "sessions", label: "会话", icon: Terminal },
                        { id: "projects", label: "项目", icon: FolderGit2 },
                      ] as const
                    ).map((t) => {
                      const Icon = t.icon;
                      const active = mobileTab === t.id;
                      return (
                        <button
                          key={t.id}
                          type="button"
                          onClick={() => setMobileTab(t.id)}
                          className={`relative flex items-center gap-1.5 rounded-full px-5 py-2 text-[13px] font-medium transition-colors ${
                            active ? "text-[var(--on-accent)]" : "text-[var(--muted)]"
                          }`}
                        >
                          {active && (
                            <motion.span
                              layoutId="mobile-bottom-pill"
                              transition={{ type: "spring", stiffness: 460, damping: 34 }}
                              className="liquid-pill-specular absolute inset-0 rounded-full bg-[var(--accent)]"
                            />
                          )}
                          <span className="relative z-10 flex items-center gap-1.5">
                            <Icon className="h-4 w-4" />
                            <span>{t.label}</span>
                          </span>
                        </button>
                      );
                    })}
                  </div>
                </div>
              </div>
            )}

            {/* Mobile Vaul Remote Inspector Drawer */}
            <Drawer.Root open={inspectorOpen} onOpenChange={setInspectorOpen}>
              <Drawer.Portal>
                <Drawer.Overlay className="fixed inset-0 z-40 bg-black/60 backdrop-blur-sm" />
                <Drawer.Content className="liquid-sheet fixed inset-x-0 bottom-0 z-50 flex h-[86dvh] flex-col rounded-t-3xl outline-none">
                  <div className="mx-auto my-2.5 h-1.5 w-11 shrink-0 rounded-full bg-[var(--border-strong)]" />
                  <div className="min-h-0 flex-1">
                    <RemoteInspector />
                  </div>
                </Drawer.Content>
              </Drawer.Portal>
            </Drawer.Root>
          </div>
        )}

        {/* Shared Bottom Sheets */}
        <DeviceSwitcherSheet
          open={switcherOpen}
          onOpenChange={setSwitcherOpen}
          onAddDevice={() => setAddDeviceOpen(true)}
        />
        <AddDeviceSheet open={addDeviceOpen} onOpenChange={setAddDeviceOpen} />
        <NewSessionSheet
          open={newSessionOpen}
          onOpenChange={setNewSessionOpen}
          defaultProjectId={newSessionProjectId}
        />
        <PushSheet open={pushOpen} onOpenChange={setPushOpen} />

        {/* Animated Liquid Glass Toast */}
        <AnimatePresence>
          {toastText && (
            <motion.div
              initial={{ opacity: 0, y: 16, scale: 0.95 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: 12, scale: 0.95 }}
              transition={{ type: "spring", stiffness: 440, damping: 32 }}
              className="pointer-events-none fixed bottom-[calc(env(safe-area-inset-bottom,0px)*0.7+4.5rem)] left-1/2 z-50 -translate-x-1/2 md:bottom-6"
            >
              <div className="liquid-glass rounded-full px-4 py-2 text-[12.5px] font-medium text-[var(--fg)]">
                {toastText}
              </div>
            </motion.div>
          )}
        </AnimatePresence>
      </div>
    </MotionConfig>
  );
}

export default App;
