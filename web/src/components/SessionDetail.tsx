import { FitAddon } from "@xterm/addon-fit";
import { Terminal as XTerm } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { AnimatePresence, motion } from "framer-motion";
import {
  ArrowLeft,
  ArrowUp,
  ChevronDown,
  ChevronRight,
  FolderGit2,
  Loader2,
  MessageSquare,
  Play,
  Square,
  Terminal as TerminalIcon,
  Wrench,
} from "lucide-react";
import { marked, Renderer } from "marked";
import { memo, useEffect, useMemo, useRef, useState } from "react";
import { useShallow } from "zustand/react/shallow";
import { attachTerminalTouchScroll } from "../core/terminalTouchScroll";
import { useTheme } from "../core/theme";
import type { ChatItem, ChatToolCall } from "../core/types";
import { subscribeTerminal, useCarrelStore } from "../store/useCarrelStore";

const EMPTY_CHAT: ChatItem[] = [];

const ALLOWED_MD_TAGS = new Set([
  "P",
  "BR",
  "STRONG",
  "B",
  "EM",
  "I",
  "DEL",
  "S",
  "CODE",
  "PRE",
  "BLOCKQUOTE",
  "UL",
  "OL",
  "LI",
  "H1",
  "H2",
  "H3",
  "H4",
  "H5",
  "H6",
  "HR",
  "A",
  "TABLE",
  "THEAD",
  "TBODY",
  "TR",
  "TH",
  "TD",
  "SPAN",
]);

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function sanitizeMarkdownHtml(rawHtml: string): string {
  const doc = new DOMParser().parseFromString(rawHtml, "text/html");
  const cleanNode = (node: Node): void => {
    for (const child of Array.from(node.childNodes)) {
      if (child.nodeType === Node.TEXT_NODE) continue;
      if (child.nodeType !== Node.ELEMENT_NODE) {
        child.remove();
        continue;
      }
      const el = child as HTMLElement;
      const tag = el.tagName.toUpperCase();
      if (!ALLOWED_MD_TAGS.has(tag)) {
        if (tag === "SCRIPT" || tag === "STYLE" || tag === "IFRAME" || tag === "OBJECT" || tag === "EMBED") {
          el.remove();
        } else {
          const text = doc.createTextNode(el.textContent || "");
          el.replaceWith(text);
        }
        continue;
      }
      for (const attr of Array.from(el.attributes)) {
        const name = attr.name.toLowerCase();
        if (tag === "A" && name === "href") {
          const val = attr.value.trim();
          if (!/^https?:\/\//i.test(val) && !/^mailto:/i.test(val)) {
            el.removeAttribute(attr.name);
          } else {
            el.setAttribute("target", "_blank");
            el.setAttribute("rel", "noopener noreferrer");
          }
        } else if ((tag === "CODE" || tag === "PRE") && name === "class") {
          // Keep language-* class only
          const safeClass = attr.value
            .split(/\s+/)
            .filter((c) => /^language-[a-z0-9_+-]+$/i.test(c))
            .join(" ");
          if (safeClass) el.setAttribute("class", safeClass);
          else el.removeAttribute("class");
        } else {
          el.removeAttribute(attr.name);
        }
      }
      cleanNode(el);
    }
  };
  cleanNode(doc.body);
  return doc.body.innerHTML;
}

const safeRenderer = new Renderer();
safeRenderer.html = ({ text }) => escapeHtml(text);

marked.setOptions({
  breaks: true,
  gfm: true,
  renderer: safeRenderer,
});

function ToolCallRow({ tool }: { tool: ChatToolCall }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--canvas)]/70">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="flex w-full items-center gap-2 px-2.5 py-1.5 text-left text-[12px] text-[var(--muted)] hover:text-[var(--fg)]"
      >
        {open ? (
          <ChevronDown className="h-3.5 w-3.5 shrink-0" />
        ) : (
          <ChevronRight className="h-3.5 w-3.5 shrink-0" />
        )}
        <Wrench className="h-3 w-3 shrink-0 text-[var(--faint)]" />
        <span className="font-mono-tabular truncate font-medium text-[var(--fg)]">{tool.name}</span>
        {tool.status && (
          <span className="ml-auto rounded bg-[var(--elevated)] px-1.5 py-0.5 font-mono-tabular text-[10px] text-[var(--faint)]">
            {tool.status}
          </span>
        )}
      </button>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: "auto", opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.2, ease: [0.22, 1, 0.36, 1] }}
            className="overflow-hidden border-t border-[var(--border)]"
          >
            <div className="space-y-2 p-2.5 font-mono-tabular text-[11.5px]">
              {tool.input && (
                <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-all text-[var(--muted)]">
                  {tool.input}
                </pre>
              )}
              {tool.output && (
                <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-all border-t border-[var(--border)] pt-2 text-[var(--fg)]/85">
                  {tool.output}
                </pre>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}

const ChatBubble = memo(function ChatBubble({ item }: { item: ChatItem }) {
  const html = useMemo(() => {
    if (!item.text) return "";
    const parsed = marked.parse(item.text, { async: false }) as string;
    return sanitizeMarkdownHtml(parsed);
  }, [item.text]);

  const isUser = item.role === "user";

  return (
    <div className={`flex flex-col ${isUser ? "items-end" : "items-start"}`}>
      <div
        className={`max-w-[92%] rounded-2xl px-3.5 py-2.5 text-[13.5px] leading-relaxed md:max-w-[82%] ${
          isUser
            ? "bg-[var(--elevated-2)] text-[var(--fg)] border border-[var(--border-strong)]"
            : "bg-transparent text-[var(--fg)] px-1"
        }`}
      >
        {item.thinking && (
          <details className="mb-2 rounded-xl border border-[var(--border)] bg-[var(--surface)]/70 px-2.5 py-1.5 text-[12px] text-[var(--muted)]">
            <summary className="cursor-pointer select-none font-medium text-[var(--faint)]">
              思考过程
            </summary>
            <p className="mt-1.5 whitespace-pre-wrap leading-relaxed">{item.thinking}</p>
          </details>
        )}
        {html && (
          <div
            className="carrel-md break-words"
            dangerouslySetInnerHTML={{ __html: html }}
          />
        )}
        {item.tools && item.tools.length > 0 && (
          <div className="mt-2 space-y-1.5">
            {item.tools.map((t, i) => (
              <ToolCallRow key={t.id || `${t.name}-${i}`} tool={t} />
            ))}
          </div>
        )}
      </div>
    </div>
  );
});

const XTERM_DARK_THEME = {
  background: "#09090b",
  foreground: "#fafafa",
  cursor: "#fafafa",
  cursorAccent: "#09090b",
  selectionBackground: "rgba(255,255,255,0.22)",
  black: "#18181b",
  brightBlack: "#52525b",
  white: "#e4e4e7",
  brightWhite: "#fafafa",
  green: "#3dd68c",
  yellow: "#ffc53d",
  red: "#ec5d5e",
  blue: "#a1a1aa",
  cyan: "#d4d4d8",
  magenta: "#a1a1aa",
};

const XTERM_LIGHT_THEME = {
  background: "#ffffff",
  foreground: "#18181b",
  cursor: "#18181b",
  cursorAccent: "#ffffff",
  selectionBackground: "rgba(9,9,11,0.16)",
  black: "#18181b",
  brightBlack: "#71717a",
  white: "#e4e4e7",
  brightWhite: "#fafafa",
  green: "#15803d",
  yellow: "#b45309",
  red: "#dc2626",
  blue: "#2563eb",
  cyan: "#0e7490",
  magenta: "#7e22ce",
};

function TerminalPane({ sessionId }: { sessionId: string }) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<XTerm | null>(null);
  const { resolved: theme } = useTheme();
  const sendTerminalInput = useCarrelStore((s) => s.sendTerminalInput);
  const resizeTerminal = useCarrelStore((s) => s.resizeTerminal);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const term = new XTerm({
      cursorBlink: true,
      fontSize: 13,
      lineHeight: 1.35,
      fontFamily: 'ui-monospace, "SF Mono", "JetBrains Mono", Consolas, monospace',
      theme: theme === "light" ? XTERM_LIGHT_THEME : XTERM_DARK_THEME,
    });
    termRef.current = term;
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    if (term.textarea) {
      term.textarea.setAttribute("autocomplete", "off");
      term.textarea.setAttribute("autocorrect", "off");
      term.textarea.setAttribute("autocapitalize", "off");
      term.textarea.spellcheck = false;
    }
    fit.fit();
    let lastCols = term.cols;
    let lastRows = term.rows;
    let lastWidth = el.clientWidth;
    let lastHeight = el.clientHeight;
    resizeTerminal(sessionId, lastCols, lastRows);

    const detachTouchScroll = attachTerminalTouchScroll(term, el);

    const dataDisp = term.onData((data) => {
      sendTerminalInput(sessionId, data);
    });

    const unsub = subscribeTerminal(sessionId, (chunk) => {
      term.write(chunk);
    });

    let raf = 0;
    let heightTimer: number | null = null;
    const applyFit = () => {
      try {
        const nextWidth = el.clientWidth;
        const nextHeight = el.clientHeight;
        fit.fit();
        if (term.cols !== lastCols || term.rows !== lastRows) {
          lastCols = term.cols;
          lastRows = term.rows;
          resizeTerminal(sessionId, lastCols, lastRows);
        }
        if (nextHeight < lastHeight) {
          term.scrollToBottom();
        }
        lastWidth = nextWidth;
        lastHeight = nextHeight;
      } catch {
        // ignore
      }
    };
    const ro = new ResizeObserver(() => {
      const widthChanged = Math.abs(el.clientWidth - lastWidth) > 2;
      if (widthChanged) {
        if (heightTimer !== null) {
          window.clearTimeout(heightTimer);
          heightTimer = null;
        }
        if (!raf) {
          raf = window.requestAnimationFrame(() => {
            raf = 0;
            applyFit();
          });
        }
        return;
      }
      // Height-only changes (e.g. mobile soft keyboard sliding open/closed):
      // debounce slightly so the terminal does not thrash/jitter mid-animation.
      if (heightTimer !== null) window.clearTimeout(heightTimer);
      heightTimer = window.setTimeout(() => {
        heightTimer = null;
        applyFit();
      }, 120);
    });
    ro.observe(el);

    return () => {
      if (raf) window.cancelAnimationFrame(raf);
      if (heightTimer !== null) window.clearTimeout(heightTimer);
      ro.disconnect();
      detachTouchScroll();
      unsub();
      dataDisp.dispose();
      term.dispose();
      termRef.current = null;
    };
  }, [sessionId, sendTerminalInput, resizeTerminal]);

  useEffect(() => {
    if (termRef.current) {
      termRef.current.options.theme = theme === "light" ? XTERM_LIGHT_THEME : XTERM_DARK_THEME;
    }
  }, [theme]);

  const shortcuts = [
    { label: "Esc", seq: "\x1b" },
    { label: "Tab", seq: "\t" },
    { label: "Ctrl+C", seq: "\x03" },
    { label: "Ctrl+D", seq: "\x04" },
    { label: "↑", seq: "\x1b[A" },
    { label: "↓", seq: "\x1b[B" },
    { label: "←", seq: "\x1b[D" },
    { label: "→", seq: "\x1b[C" },
  ];

  return (
    <div
      className="flex h-full flex-col"
      style={{ background: theme === "light" ? XTERM_LIGHT_THEME.background : XTERM_DARK_THEME.background }}
    >
      <div ref={containerRef} className="min-h-0 flex-1 p-2" />
      <div className="flex items-center gap-1.5 overflow-x-auto border-t border-[var(--border)] bg-[var(--surface)] px-2.5 pb-[max(0.5rem,calc(var(--kb-safe-bottom)*0.6))] pt-2 md:hidden">
        {shortcuts.map((s) => (
          <button
            key={s.label}
            type="button"
            onClick={() => sendTerminalInput(sessionId, s.seq)}
            className="shrink-0 rounded-lg border border-[var(--border)] bg-[var(--elevated)] px-2.5 py-1 font-mono-tabular text-[11.5px] text-[var(--fg)] active:scale-95"
          >
            {s.label}
          </button>
        ))}
      </div>
    </div>
  );
}

interface Props {
  onBackMobile?: () => void;
  onToggleInspector: () => void;
}

export function SessionDetail({ onBackMobile, onToggleInspector }: Props) {
  const {
    selectedSessionId,
    selectedView,
    setSelectedView,
    directory,
    boardAgents,
    inspectorOpen,
    sendChatMessage,
    answerPrompt,
    stopOrResumeSession,
  } = useCarrelStore(
    useShallow((s) => ({
      selectedSessionId: s.selectedSessionId,
      selectedView: s.selectedView,
      setSelectedView: s.setSelectedView,
      directory: s.directory,
      boardAgents: s.boardAgents,
      inspectorOpen: s.inspectorOpen,
      sendChatMessage: s.sendChatMessage,
      answerPrompt: s.answerPrompt,
      stopOrResumeSession: s.stopOrResumeSession,
    }))
  );

  const [draft, setDraft] = useState("");
  const scrollRef = useRef<HTMLDivElement | null>(null);

  const sessionMeta = useMemo(() => {
    if (!selectedSessionId) return null;
    const d = directory.find((e) => e.kind === "session" && e.id === selectedSessionId);
    const b = boardAgents.find(
      (a) =>
        a.id === selectedSessionId ||
        (d?.terminalId && (a.id === d.terminalId || a.terminalId === d.terminalId)) ||
        (d?.runId && a.runId === d.runId)
    );
    const state = (d?.state || b?.state || b?.status || "").toLowerCase();
    const boardState = (b?.state || "").toLowerCase();
    const blocked =
      b?.group === 0 ||
      boardState === "blocked" ||
      boardState === "waiting" ||
      boardState === "prompt" ||
      boardState === "attention" ||
      boardState === "needs_input" ||
      state === "blocked" ||
      state === "waiting" ||
      state === "prompt" ||
      state === "attention" ||
      state === "needs_input";
    return {
      id: selectedSessionId,
      name: d?.name || b?.title || b?.name || selectedSessionId,
      agent: d?.agent || b?.agent || "agent",
      state,
      blocked,
      statusText: b?.status || b?.doing || "",
      runId: d?.runId || b?.runId,
      terminalId: d?.terminalId || b?.terminalId,
      running: state === "running" || state === "busy" || state === "working" || state === "active",
    };
  }, [selectedSessionId, boardAgents, directory]);

  const messages = useCarrelStore((s) =>
    selectedSessionId ? s.chatBySession[selectedSessionId] || EMPTY_CHAT : EMPTY_CHAT
  );
  const activePrompt = useCarrelStore((s) => {
    if (!selectedSessionId) return null;
    return (
      s.promptBySession[selectedSessionId] ||
      (sessionMeta?.terminalId ? s.promptBySession[sessionMeta.terminalId] || null : null)
    );
  });
  const pendingOp = useCarrelStore((s) =>
    selectedSessionId ? s.pendingSessionOp[selectedSessionId] : undefined
  );

  useEffect(() => {
    if (selectedView === "chat" && scrollRef.current) {
      scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
    }
  }, [messages.length, activePrompt, selectedView, selectedSessionId]);

  if (!selectedSessionId || !sessionMeta) {
    return (
      <div className="flex h-full flex-col items-center justify-center p-8 text-center">
        <div className="liquid-glass mb-4 flex h-12 w-12 items-center justify-center rounded-2xl">
          <TerminalIcon className="h-5 w-5 text-[var(--muted)]" />
        </div>
        <h3 className="text-[15px] font-medium text-[var(--fg)]">选择一个会话开始协作</h3>
        <p className="mt-1 max-w-xs text-[12.5px] text-[var(--muted)]">
          从左侧列表打开正在运行的 Agent 会话，实时查看对话流、交互终端或远端代码变更。
        </p>
      </div>
    );
  }

  const handleSend = () => {
    const text = draft.trim();
    if (!text) return;
    if (sendChatMessage(selectedSessionId, text)) {
      setDraft("");
    }
  };

  return (
    <div className="flex h-full flex-col overflow-hidden bg-[var(--canvas)]">
      {/* Liquid Glass Top Bar */}
      <header className="z-10 flex shrink-0 items-center justify-between gap-2 border-b border-[var(--border)] bg-[var(--surface)]/80 pb-2.5 pl-[max(0.75rem,env(safe-area-inset-left))] pr-[max(0.75rem,env(safe-area-inset-right))] pt-[calc(env(safe-area-inset-top,0px)+0.625rem)] backdrop-blur-xl">
        <div className="flex min-w-0 items-center gap-2">
          {onBackMobile && (
            <button
              type="button"
              onClick={onBackMobile}
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl border border-[var(--border)] bg-[var(--elevated)] text-[var(--fg)] md:hidden"
            >
              <ArrowLeft className="h-4 w-4" />
            </button>
          )}
          <div className="min-w-0">
            <div className="flex items-center gap-1.5">
              <span
                className={`h-2 w-2 shrink-0 rounded-full ${
                  sessionMeta.running ? "bg-[var(--green)]" : "bg-[var(--faint)]"
                }`}
              />
              <h2 className="truncate text-[14px] font-semibold text-[var(--fg)]">
                {sessionMeta.name}
              </h2>
            </div>
            <div className="font-mono-tabular text-[11px] text-[var(--faint)]">
              {sessionMeta.agent} · {sessionMeta.state || "ready"}
            </div>
          </div>
        </div>

        {/* Spring-animated Liquid Glass Segmented Pill */}
        <div className="liquid-glass-subtle flex shrink-0 items-center rounded-full p-0.5">
          {(["chat", "terminal"] as const).map((view) => {
            const active = selectedView === view;
            return (
              <button
                key={view}
                type="button"
                onClick={() => setSelectedView(view)}
                className={`relative flex items-center gap-1.5 rounded-full px-3 py-1 text-[12px] font-medium transition-colors ${
                  active ? "text-[var(--on-accent)]" : "text-[var(--muted)] hover:text-[var(--fg)]"
                }`}
              >
                {active && (
                  <motion.span
                    layoutId="session-view-pill"
                    transition={{ type: "spring", stiffness: 460, damping: 34 }}
                    className="liquid-pill-specular absolute inset-0 rounded-full bg-[var(--accent)]"
                  />
                )}
                <span className="relative z-10 flex items-center gap-1">
                  {view === "chat" ? (
                    <MessageSquare className="h-3.5 w-3.5" />
                  ) : (
                    <TerminalIcon className="h-3.5 w-3.5" />
                  )}
                  <span className="hidden sm:inline">{view === "chat" ? "对话" : "终端"}</span>
                </span>
              </button>
            );
          })}
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          <button
            type="button"
            disabled={Boolean(pendingOp)}
            onClick={() =>
              stopOrResumeSession(
                sessionMeta.running ? "stop" : "resume",
                sessionMeta.id,
                sessionMeta.runId
              )
            }
            title={
              pendingOp === "stop"
                ? "正在停止…"
                : pendingOp === "resume"
                  ? "正在恢复…"
                  : sessionMeta.running
                    ? "停止"
                    : "继续"
            }
            aria-busy={Boolean(pendingOp)}
            className="flex h-8 w-8 items-center justify-center rounded-xl border border-[var(--border)] bg-[var(--elevated)] text-[var(--fg)] transition-colors hover:border-[var(--border-strong)] disabled:opacity-60"
          >
            {pendingOp ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : sessionMeta.running ? (
              <Square className="h-3.5 w-3.5 fill-current" />
            ) : (
              <Play className="h-3.5 w-3.5 fill-current" />
            )}
          </button>
          <button
            type="button"
            onClick={onToggleInspector}
            title="切换代码检查器"
            className={`flex h-8 w-8 items-center justify-center rounded-xl border transition-colors ${
              inspectorOpen
                ? "border-[var(--border-strong)] bg-[var(--accent)] text-[var(--on-accent)]"
                : "border-[var(--border)] bg-[var(--elevated)] text-[var(--muted)] hover:text-[var(--fg)]"
            }`}
          >
            <FolderGit2 className="h-4 w-4" />
          </button>
        </div>
      </header>

      {/* Main Content */}
      <div className="relative min-h-0 flex-1 overflow-hidden">
        {selectedView === "chat" ? (
          <div className="flex h-full flex-col">
            <div ref={scrollRef} className="flex-1 space-y-4 overflow-y-auto px-4 py-4">
              {messages.length === 0 ? (
                <div className="py-12 text-center text-[13px] text-[var(--faint)]">
                  暂无对话记录，在下方输入指令或切换到终端视图查看实时输出。
                </div>
              ) : (
                messages.map((m, idx) => <ChatBubble key={m.id || idx} item={m} />)
              )}

              {/* Interactive Agent Prompt */}
              <AnimatePresence>
                {activePrompt ? (
                  <motion.div
                    key="prompt-options"
                    initial={{ opacity: 0, y: 8, scale: 0.98 }}
                    animate={{ opacity: 1, y: 0, scale: 1 }}
                    exit={{ opacity: 0, y: 6, scale: 0.98 }}
                    transition={{ type: "spring", stiffness: 400, damping: 30 }}
                    className="liquid-glass rounded-2xl border-l-2 border-l-[var(--amber)] p-3.5"
                  >
                    <div className="text-[13px] font-semibold text-[var(--fg)]">
                      {activePrompt.title || "Agent 需要你的确认"}
                    </div>
                    {activePrompt.body && (
                      <p className="mt-1 whitespace-pre-wrap text-[12.5px] text-[var(--muted)]">
                        {activePrompt.body}
                      </p>
                    )}
                    <div className="mt-3 flex flex-wrap gap-2">
                      {activePrompt.options.map((opt) => (
                        <motion.button
                          key={opt.key}
                          whileTap={{ scale: 0.96 }}
                          onClick={() =>
                            answerPrompt(selectedSessionId, activePrompt.fp, opt.key)
                          }
                          className="rounded-xl border border-[var(--border-strong)] bg-[var(--elevated)] px-3 py-1.5 text-[12.5px] font-medium text-[var(--fg)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--on-accent)]"
                        >
                          {opt.label}
                        </motion.button>
                      ))}
                    </div>
                  </motion.div>
                ) : sessionMeta.blocked ? (
                  <motion.div
                    key="prompt-fallback"
                    initial={{ opacity: 0, y: 8, scale: 0.98 }}
                    animate={{ opacity: 1, y: 0, scale: 1 }}
                    exit={{ opacity: 0, y: 6, scale: 0.98 }}
                    transition={{ type: "spring", stiffness: 400, damping: 30 }}
                    className="liquid-glass flex flex-wrap items-center justify-between gap-3 rounded-2xl border-l-2 border-l-[var(--amber)] p-3.5"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="text-[13px] font-semibold text-[var(--fg)]">
                        {sessionMeta.statusText || "Agent 正在等待审批或确认"}
                      </div>
                      <p className="mt-0.5 text-[12px] text-[var(--muted)]">
                        切换到终端视图以查看完整交互并确认操作
                      </p>
                    </div>
                    <button
                      type="button"
                      onClick={() => setSelectedView("terminal")}
                      className="inline-flex shrink-0 items-center gap-1.5 rounded-xl bg-[var(--accent)] px-3 py-1.5 text-[12.5px] font-medium text-[var(--on-accent)] transition hover:opacity-90 active:scale-95"
                    >
                      <TerminalIcon className="h-3.5 w-3.5" />
                      <span>打开终端</span>
                    </button>
                  </motion.div>
                ) : null}
              </AnimatePresence>
            </div>

            {/* Liquid Glass Floating Composer */}
            <div className="shrink-0 px-3 pb-[max(0.75rem,calc(var(--kb-safe-bottom)*0.6))] pt-1">
              <div className="liquid-glass flex items-end gap-2 rounded-2xl p-2 pl-3.5">
                <textarea
                  rows={1}
                  value={draft}
                  onChange={(e) => setDraft(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey) {
                      e.preventDefault();
                      handleSend();
                    }
                  }}
                  placeholder="发送消息给 Agent... (Enter 发送，Shift+Enter 换行)"
                  className="max-h-32 min-h-[34px] flex-1 resize-none bg-transparent py-1.5 text-[16px] text-[var(--fg)] placeholder:text-[var(--faint)] focus:outline-none md:text-[13.5px]"
                />
                <motion.button
                  type="button"
                  whileTap={{ scale: 0.92 }}
                  onClick={handleSend}
                  disabled={!draft.trim()}
                  className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-[var(--accent)] text-[var(--on-accent)] transition-opacity disabled:opacity-30"
                >
                  <ArrowUp className="h-4 w-4" />
                </motion.button>
              </div>
            </div>
          </div>
        ) : (
          <TerminalPane sessionId={selectedSessionId} />
        )}
      </div>
    </div>
  );
}
