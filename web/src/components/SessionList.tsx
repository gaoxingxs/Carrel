import { AnimatePresence, motion } from "framer-motion";
import {
  AlertCircle,
  ChevronDown,
  ChevronRight,
  FolderGit2,
  GitBranch,
  Loader2,
  Plus,
  Search,
  Sparkles,
  Terminal,
  X,
} from "lucide-react";
import { useMemo, useState } from "react";
import { useShallow } from "zustand/react/shallow";
import type { BoardAgent, DirectoryEntry } from "../core/types";
import { useCarrelStore } from "../store/useCarrelStore";

function formatRelative(ts?: number): string {
  if (!ts) return "";
  const ms = ts < 1e12 ? ts * 1000 : ts;
  const diff = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  if (diff < 60) return `${diff}s`;
  if (diff < 3600) return `${Math.floor(diff / 60)}m`;
  if (diff < 86400) return `${Math.floor(diff / 3600)}h`;
  return `${Math.floor(diff / 86400)}d`;
}

function isAttention(state?: string, hasPrompt?: boolean): boolean {
  if (hasPrompt) return true;
  const s = (state || "").toLowerCase();
  return s === "waiting" || s === "prompt" || s === "attention" || s === "input" || s === "needs_input";
}

function isRunning(state?: string): boolean {
  const s = (state || "").toLowerCase();
  return s === "running" || s === "busy" || s === "working" || s === "active" || s === "streaming";
}

function isError(state?: string): boolean {
  const s = (state || "").toLowerCase();
  return s === "error" || s === "failed" || s === "crashed";
}

function isStopped(state?: string): boolean {
  const s = (state || "").toLowerCase();
  return s === "stopped" || s === "exited" || s === "ended" || s === "closed";
}

function isTerminalSession(agent?: string): boolean {
  const a = (agent || "").toLowerCase();
  return a === "shell" || a === "terminal";
}

interface UnifiedSession {
  id: string;
  name: string;
  agent: string;
  project: string;
  projectId: string;
  checkout: string;
  state: string;
  doing: string;
  updated?: number;
  hasPrompt: boolean;
}

interface Props {
  mode: "sessions" | "projects";
  onOpenNewSession: (projectId?: string) => void;
  onInspectProject?: (projectId: string, checkoutId?: string) => void;
}

export function SessionList({ mode, onOpenNewSession, onInspectProject }: Props) {
  const [stoppedOpen, setStoppedOpen] = useState(false);
  const {
    directory,
    directoryLoaded,
    boardAgents,
    capabilities,
    connState,
    selectedSessionId,
    searchQuery,
    promptBySession,
    selectSession,
    setSearchQuery,
  } = useCarrelStore(
    useShallow((s) => ({
      directory: s.directory,
      directoryLoaded: s.directoryLoaded,
      boardAgents: s.boardAgents,
      capabilities: s.capabilities,
      connState: s.connState,
      selectedSessionId: s.selectedSessionId,
      searchQuery: s.searchQuery,
      promptBySession: s.promptBySession,
      selectSession: s.selectSession,
      setSearchQuery: s.setSearchQuery,
    }))
  );

  const projectNames = useMemo(() => {
    const map = new Map<string, string>();
    for (const d of directory) {
      if (d.kind === "project") map.set(d.id, d.name || d.id);
    }
    return map;
  }, [directory]);

  const unifiedSessions = useMemo<UnifiedSession[]>(() => {
    const hasDirectoryCap = capabilities.includes("directory/1");
    const boardById = new Map<string, BoardAgent>();
    const boardByTerminal = new Map<string, BoardAgent>();
    const boardByRun = new Map<string, BoardAgent>();
    for (const a of boardAgents as BoardAgent[]) {
      if (a.id) boardById.set(a.id, a);
      if (a.terminalId) boardByTerminal.set(a.terminalId, a);
      if (a.runId) boardByRun.set(a.runId, a);
    }

    const matchBoard = (d: DirectoryEntry): BoardAgent | undefined =>
      boardById.get(d.id) ||
      (d.terminalId ? boardById.get(d.terminalId) || boardByTerminal.get(d.terminalId) : undefined) ||
      (d.runId ? boardByRun.get(d.runId) : undefined);

    const map = new Map<string, UnifiedSession>();
    const matchedBoardIds = new Set<string>();

    for (const d of directory as DirectoryEntry[]) {
      if (d.kind !== "session" || !d.id) continue;
      const b = matchBoard(d);
      if (b?.id) matchedBoardIds.add(b.id);
      const pName = d.project ? projectNames.get(d.project) || d.project : b?.project || "";
      const hasPrompt = Boolean(
        promptBySession[d.id] || (d.terminalId && promptBySession[d.terminalId])
      );
      map.set(d.id, {
        id: d.id,
        name: d.name || b?.title || b?.name || d.id,
        agent: d.agent || b?.agent || b?.kind || "session",
        project: pName,
        projectId: d.project || b?.projectId || "",
        checkout: d.checkout || b?.checkout || "",
        state: d.state || b?.state || b?.status || "idle",
        doing: b?.doing || "",
        updated: d.updated || b?.since,
        hasPrompt,
      });
    }

    // Legacy hosts without directory/1 (or before first directory page arrives) fall back to boardAgents.
    if (!hasDirectoryCap || map.size === 0) {
      for (const a of boardAgents as BoardAgent[]) {
        const id = a.id;
        if (!id || matchedBoardIds.has(id) || map.has(id)) continue;
        map.set(id, {
          id,
          name: a.title || a.name || id,
          agent: a.agent || a.kind || "agent",
          project: a.project || (a.projectId ? projectNames.get(a.projectId) || a.projectId : ""),
          projectId: a.projectId || "",
          checkout: a.checkout || "",
          state: a.state || a.status || "",
          doing: a.doing || "",
          updated: a.since,
          hasPrompt: Boolean(promptBySession[id]),
        });
      }
    }
    const q = searchQuery.trim().toLowerCase();
    const list = Array.from(map.values()).filter((s) => {
      if (!q) return true;
      return (
        s.name.toLowerCase().includes(q) ||
        s.project.toLowerCase().includes(q) ||
        s.agent.toLowerCase().includes(q) ||
        s.doing.toLowerCase().includes(q)
      );
    });
    return list.sort((a, b) => {
      const attDiff = Number(isAttention(b.state, b.hasPrompt)) - Number(isAttention(a.state, a.hasPrompt));
      if (attDiff !== 0) return attDiff;
      const runDiff = Number(isRunning(b.state)) - Number(isRunning(a.state));
      if (runDiff !== 0) return runDiff;
      return (b.updated || 0) - (a.updated || 0);
    });
  }, [boardAgents, capabilities, directory, projectNames, promptBySession, searchQuery]);

  const attentionList = useMemo(
    () => unifiedSessions.filter((s) => isAttention(s.state, s.hasPrompt) && !isStopped(s.state)),
    [unifiedSessions]
  );
  const activeList = useMemo(
    () => unifiedSessions.filter((s) => !isAttention(s.state, s.hasPrompt) && !isStopped(s.state)),
    [unifiedSessions]
  );
  const stoppedList = useMemo(
    () => unifiedSessions.filter((s) => isStopped(s.state) && !isTerminalSession(s.agent)),
    [unifiedSessions]
  );
  const isInitialLoading =
    (connState === "connecting" || (connState === "connected" && !directoryLoaded)) &&
    directory.length === 0 &&
    boardAgents.length === 0;
  const showStopped = stoppedOpen || Boolean(searchQuery.trim());

  const projectsTree = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    const projects = directory.filter((d) => d.kind === "project");
    return projects
      .map((p) => {
        const checkouts = directory.filter((d) => d.kind === "checkout" && d.project === p.id);
        const sessions = unifiedSessions.filter((s) => s.projectId === p.id);
        return { project: p, checkouts, sessions };
      })
      .filter(({ project, sessions }) => {
        if (!q) return true;
        return (
          (project.name || project.id).toLowerCase().includes(q) ||
          sessions.some((s) => s.name.toLowerCase().includes(q))
        );
      });
  }, [directory, unifiedSessions, searchQuery]);

  return (
    <div className="flex h-full flex-col overflow-hidden">
      {/* Compact search + quick new button */}
      <div className="flex items-center gap-2 px-3 py-2.5">
        <div className="relative flex-1">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--faint)]" />
          <input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder={mode === "sessions" ? "搜索会话或项目..." : "搜索项目或分支..."}
            className="w-full rounded-xl border border-[var(--border)] bg-[var(--surface)] py-1.5 pl-8 pr-7 text-[16px] text-[var(--fg)] placeholder:text-[var(--faint)] focus:border-[var(--border-strong)] focus:outline-none md:text-[13px]"
          />
          {searchQuery && (
            <button
              type="button"
              onClick={() => setSearchQuery("")}
              className="absolute right-2 top-1/2 -translate-y-1/2 text-[var(--faint)] hover:text-[var(--fg)]"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
        <button
          type="button"
          onClick={() => onOpenNewSession()}
          title="新建会话"
          className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-[var(--accent)] text-[var(--on-accent)] shadow-sm transition hover:opacity-90 active:scale-95"
        >
          <Plus className="h-4 w-4" />
        </button>
      </div>

      {/* Scrollable list */}
      <div className="flex-1 overflow-y-auto px-3 pb-24 md:pb-4">
        {isInitialLoading ? (
          <div className="space-y-3 pt-1" role="status" aria-live="polite">
            <div className="flex items-center gap-2 px-1 text-[12px] text-[var(--muted)]">
              <Loader2 className="h-3.5 w-3.5 animate-spin text-[var(--faint)]" />
              <span>
                {connState === "connecting"
                  ? "正在连接设备..."
                  : mode === "sessions"
                    ? "正在加载会话列表..."
                    : "正在加载项目列表..."}
              </span>
            </div>
            {mode === "sessions" ? (
              <div className="space-y-1.5">
                {[
                  ["w-3/5", "w-2/5"],
                  ["w-1/2", "w-3/5"],
                  ["w-2/3", "w-1/2"],
                  ["w-5/12", "w-7/12"],
                ].map(([w1, w2], idx) => (
                  <div
                    key={idx}
                    aria-hidden="true"
                    className="rounded-xl border border-[var(--border)] bg-[var(--surface)]/70 px-3 py-2.5"
                  >
                    <div className="flex items-center gap-2">
                      <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--elevated-2)] animate-pulse" />
                      <span className={`h-3.5 ${w1} rounded-md bg-[var(--elevated-2)] animate-pulse`} />
                      <span className="ml-auto h-3 w-7 rounded bg-[var(--elevated)] animate-pulse" />
                    </div>
                    <div className="mt-2 flex items-center gap-1.5 pl-4">
                      <span className="h-4 w-12 rounded bg-[var(--elevated)] animate-pulse" />
                      <span className={`h-3 ${w2} rounded bg-[var(--elevated)] animate-pulse`} />
                    </div>
                  </div>
                ))}
              </div>
            ) : (
              <div className="space-y-2.5">
                {[
                  ["w-1/2", "w-2/5"],
                  ["w-3/5", "w-1/3"],
                  ["w-2/5", "w-1/2"],
                ].map(([w1, w2], idx) => (
                  <div
                    key={idx}
                    aria-hidden="true"
                    className="overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-3 py-3"
                  >
                    <div className="flex items-center gap-2.5">
                      <span className="h-4 w-4 shrink-0 rounded bg-[var(--elevated-2)] animate-pulse" />
                      <div className="min-w-0 flex-1 space-y-1.5">
                        <span className={`block h-3.5 ${w1} rounded-md bg-[var(--elevated-2)] animate-pulse`} />
                        <span className={`block h-3 ${w2} rounded bg-[var(--elevated)] animate-pulse`} />
                      </div>
                      <span className="h-6 w-12 rounded-lg bg-[var(--elevated)] animate-pulse" />
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        ) : mode === "sessions" ? (
          <div className="space-y-4">
            {/* Needs Attention section */}
            {attentionList.length > 0 && (
              <section>
                <div className="mb-1.5 flex items-center gap-1.5 px-1 text-[11px] font-medium uppercase tracking-wider text-[var(--amber)]">
                  <AlertCircle className="h-3 w-3" />
                  <span>Needs Attention · {attentionList.length}</span>
                </div>
                <div className="space-y-1.5">
                  {attentionList.map((s) => {
                    const active = selectedSessionId === s.id;
                    return (
                      <button
                        key={s.id}
                        type="button"
                        onClick={() => selectSession(s.id)}
                        className={`group relative w-full overflow-hidden rounded-xl border p-2.5 text-left transition-colors active:scale-[0.985] ${
                          active
                            ? "border-[var(--border-strong)] bg-[var(--elevated-2)]"
                            : "border-[var(--border)] bg-[var(--surface)] hover:bg-[var(--elevated)]"
                        }`}
                      >
                        <span className="absolute bottom-2 left-0 top-2 w-[3px] rounded-r-full bg-[var(--amber)]" />
                        <div className="pl-2">
                          <div className="flex items-center justify-between gap-2">
                            <span className="truncate text-[13.5px] font-medium text-[var(--fg)]">
                              {s.name}
                            </span>
                            <span className="font-mono-tabular shrink-0 text-[11px] text-[var(--faint)]">
                              {formatRelative(s.updated)}
                            </span>
                          </div>
                          <div className="mt-0.5 flex items-center gap-1.5 text-[11.5px] text-[var(--muted)]">
                            <span className="truncate">{s.project || "General"}</span>
                            <span className="text-[var(--faint)]">·</span>
                            <span className="font-mono-tabular text-[11px] text-[var(--amber)]">
                              等待确认
                            </span>
                          </div>
                        </div>
                      </button>
                    );
                  })}
                </div>
              </section>
            )}

            {/* Active Sessions */}
            <section>
              <div className="mb-1.5 flex items-center justify-between px-1 text-[11px] font-medium uppercase tracking-wider text-[var(--faint)]">
                <span>Sessions · {activeList.length}</span>
              </div>
              {activeList.length === 0 && attentionList.length === 0 && stoppedList.length === 0 ? (
                <div className="rounded-2xl border border-dashed border-[var(--border)] px-4 py-8 text-center">
                  <Sparkles className="mx-auto mb-2 h-5 w-5 text-[var(--faint)]" />
                  <p className="text-[13px] text-[var(--muted)]">暂无活跃会话</p>
                  <button
                    type="button"
                    onClick={() => onOpenNewSession()}
                    className="mt-3 rounded-xl bg-[var(--accent)] px-3.5 py-1.5 text-xs font-medium text-[var(--on-accent)]"
                  >
                    新建会话
                  </button>
                </div>
              ) : activeList.length === 0 && attentionList.length === 0 ? (
                <div className="rounded-xl border border-dashed border-[var(--border)] px-3 py-4 text-center text-[12.5px] text-[var(--muted)]">
                  暂无运行中的会话
                </div>
              ) : (
                <div className="space-y-1">
                  {activeList.map((s) => {
                    const active = selectedSessionId === s.id;
                    const running = isRunning(s.state);
                    const err = isError(s.state);
                    return (
                      <button
                        key={s.id}
                        type="button"
                        onClick={() => selectSession(s.id)}
                        className={`w-full rounded-xl border px-3 py-2.5 text-left transition-colors active:scale-[0.985] ${
                          active
                            ? "border-[var(--border-strong)] bg-[var(--elevated-2)]"
                            : "border-transparent bg-transparent hover:border-[var(--border)] hover:bg-[var(--surface)]"
                        }`}
                      >
                        <div className="flex items-center gap-2">
                          <span className="relative flex h-2 w-2 shrink-0">
                            {running && (
                              <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-[var(--green)] opacity-50" />
                            )}
                            <span
                              className={`relative inline-flex h-2 w-2 rounded-full ${
                                running
                                  ? "bg-[var(--green)]"
                                  : err
                                    ? "bg-[var(--red)]"
                                    : "bg-[var(--faint)]/60"
                              }`}
                            />
                          </span>
                          <span className="min-w-0 flex-1 truncate text-[13.5px] font-medium text-[var(--fg)]">
                            {s.name}
                          </span>
                          <span className="font-mono-tabular shrink-0 text-[11px] text-[var(--faint)]">
                            {formatRelative(s.updated)}
                          </span>
                        </div>
                        <div className="mt-1 flex items-center gap-1.5 pl-4 text-[11.5px] text-[var(--muted)]">
                          <span className="rounded bg-[var(--elevated)] px-1.5 py-0.5 font-mono-tabular text-[10px] text-[var(--muted)]">
                            {s.agent}
                          </span>
                          {s.project && <span className="truncate">{s.project}</span>}
                        </div>
                        {s.doing && (
                          <p className="mt-1 truncate pl-4 text-[11.5px] text-[var(--faint)]">
                            {s.doing}
                          </p>
                        )}
                      </button>
                    );
                  })}
                </div>
              )}
            </section>

            {/* Stopped Agents (collapsed by default, excluding terminals) */}
            {stoppedList.length > 0 && (
              <section>
                <button
                  type="button"
                  aria-expanded={showStopped}
                  onClick={() => setStoppedOpen((v) => !v)}
                  className="mb-1.5 flex w-full items-center gap-1.5 px-1 py-0.5 text-left text-[11px] font-medium uppercase tracking-wider text-[var(--faint)] transition-colors hover:text-[var(--muted)]"
                >
                  {showStopped ? (
                    <ChevronDown className="h-3.5 w-3.5 shrink-0" />
                  ) : (
                    <ChevronRight className="h-3.5 w-3.5 shrink-0" />
                  )}
                  <span>已停止 · {stoppedList.length}</span>
                </button>
                <AnimatePresence initial={false}>
                  {showStopped && (
                    <motion.div
                      initial={{ height: 0, opacity: 0 }}
                      animate={{ height: "auto", opacity: 1 }}
                      exit={{ height: 0, opacity: 0 }}
                      transition={{ duration: 0.2, ease: [0.22, 1, 0.36, 1] }}
                      className="overflow-hidden"
                    >
                      <div className="space-y-1">
                        {stoppedList.map((s) => {
                          const active = selectedSessionId === s.id;
                          return (
                            <button
                              key={s.id}
                              type="button"
                              onClick={() => selectSession(s.id)}
                              className={`w-full rounded-xl border px-3 py-2.5 text-left transition-colors active:scale-[0.985] ${
                                active
                                  ? "border-[var(--border-strong)] bg-[var(--elevated-2)]"
                                  : "border-transparent bg-transparent opacity-80 hover:border-[var(--border)] hover:bg-[var(--surface)] hover:opacity-100"
                              }`}
                            >
                              <div className="flex items-center gap-2">
                                <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--faint)]/45" />
                                <span className="min-w-0 flex-1 truncate text-[13.5px] font-medium text-[var(--fg)]">
                                  {s.name}
                                </span>
                                <span className="font-mono-tabular shrink-0 text-[11px] text-[var(--faint)]">
                                  {formatRelative(s.updated)}
                                </span>
                              </div>
                              <div className="mt-1 flex items-center gap-1.5 pl-4 text-[11.5px] text-[var(--muted)]">
                                <span className="rounded bg-[var(--elevated)] px-1.5 py-0.5 font-mono-tabular text-[10px] text-[var(--muted)]">
                                  {s.agent}
                                </span>
                                {s.project && <span className="truncate">{s.project}</span>}
                              </div>
                            </button>
                          );
                        })}
                      </div>
                    </motion.div>
                  )}
                </AnimatePresence>
              </section>
            )}
          </div>
        ) : (
          /* Projects Tree */
          <div className="space-y-2.5">
            {projectsTree.length === 0 ? (
              <div className="rounded-2xl border border-dashed border-[var(--border)] px-4 py-8 text-center text-[13px] text-[var(--muted)]">
                暂无项目目录
              </div>
            ) : (
              projectsTree.map(({ project, checkouts, sessions }) => (
                <div
                  key={project.id}
                  className="overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--surface)]"
                >
                  <div className="flex items-center justify-between gap-2 px-3 py-2.5">
                    <button
                      type="button"
                      onClick={() => onInspectProject?.(project.id)}
                      className="flex min-w-0 flex-1 items-center gap-2 text-left"
                    >
                      <FolderGit2 className="h-4 w-4 shrink-0 text-[var(--muted)]" />
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-[13.5px] font-medium text-[var(--fg)]">
                          {project.name || project.id}
                        </div>
                        <div className="font-mono-tabular text-[11px] text-[var(--faint)]">
                          {sessions.length} 会话 · {checkouts.length || 1} 工作树
                        </div>
                      </div>
                    </button>
                    <div className="flex items-center gap-1">
                      <button
                        type="button"
                        onClick={() => onInspectProject?.(project.id)}
                        className="rounded-lg border border-[var(--border)] px-2 py-1 text-[11px] text-[var(--muted)] hover:bg-[var(--elevated)] hover:text-[var(--fg)]"
                      >
                        检查器
                      </button>
                      <button
                        type="button"
                        onClick={() => onOpenNewSession(project.id)}
                        className="flex h-7 w-7 items-center justify-center rounded-lg border border-[var(--border)] text-[var(--muted)] hover:bg-[var(--elevated)] hover:text-[var(--fg)]"
                        title="在此项目新建会话"
                      >
                        <Plus className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>

                  {checkouts.length > 0 && (
                    <div className="border-t border-[var(--border)] bg-[var(--canvas)]/40 px-3 py-1.5">
                      <div className="flex flex-wrap gap-1.5">
                        {checkouts.map((c) => (
                          <button
                            key={c.id}
                            type="button"
                            onClick={() => onInspectProject?.(project.id, c.id)}
                            className="inline-flex items-center gap-1 rounded-md border border-[var(--border)] bg-[var(--surface)] px-2 py-0.5 font-mono-tabular text-[11px] text-[var(--muted)] hover:border-[var(--border-strong)] hover:text-[var(--fg)]"
                          >
                            <GitBranch className="h-3 w-3" />
                            <span>{c.branch || c.name}</span>
                          </button>
                        ))}
                      </div>
                    </div>
                  )}

                  {sessions.length > 0 && (
                    <div className="divide-y divide-[var(--border)] border-t border-[var(--border)]">
                      {sessions.slice(0, 5).map((s) => (
                        <button
                          key={s.id}
                          type="button"
                          onClick={() => selectSession(s.id)}
                          className="flex w-full items-center gap-2 px-3 py-2 text-left text-[12.5px] transition-colors hover:bg-[var(--elevated)]"
                        >
                          <Terminal className="h-3.5 w-3.5 shrink-0 text-[var(--faint)]" />
                          <span className="min-w-0 flex-1 truncate text-[var(--fg)]">{s.name}</span>
                          <ChevronRight className="h-3.5 w-3.5 shrink-0 text-[var(--faint)]" />
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              ))
            )}
          </div>
        )}
      </div>
    </div>
  );
}
