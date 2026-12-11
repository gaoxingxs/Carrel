import { motion } from "framer-motion";
import { ArrowLeft, FileCode2, Folder, GitBranch, GitCommitHorizontal, RefreshCw } from "lucide-react";
import { useCarrelStore } from "../store/useCarrelStore";

const TABS = [
  { id: "files", label: "Files" },
  { id: "changes", label: "Changes" },
  { id: "graph", label: "Graph" },
] as const;

function DiffViewer({ diff }: { diff: string }) {
  if (!diff.trim()) {
    return <div className="p-4 text-center text-[12.5px] text-[var(--faint)]">无差异内容</div>;
  }
  const lines = diff.split("\n");
  return (
    <div className="overflow-x-auto rounded-xl border border-[var(--border)] bg-[var(--code-bg)] p-2 font-mono-tabular text-[11.5px] leading-[1.6]">
      {lines.map((line, i) => {
        let cls = "text-[var(--fg)]/85";
        if (line.startsWith("+") && !line.startsWith("+++")) {
          cls = "bg-[var(--diff-add-bg)] text-[var(--diff-add-fg)]";
        } else if (line.startsWith("-") && !line.startsWith("---")) {
          cls = "bg-[var(--diff-del-bg)] text-[var(--diff-del-fg)]";
        } else if (line.startsWith("@@")) {
          cls = "text-[var(--faint)]";
        }
        return (
          <div key={i} className={`whitespace-pre px-2 ${cls}`}>
            {line || " "}
          </div>
        );
      })}
    </div>
  );
}

export function RemoteInspector() {
  const {
    inspector,
    setInspectorTab,
    loadFiles,
    readFile,
    clearFilePreview,
    loadGitStatus,
    loadGitDiff,
    loadGitGraph,
    loadGitCommit,
  } = useCarrelStore();

  const refresh = () => {
    if (inspector.tab === "files") void loadFiles(inspector.dirPath);
    else if (inspector.tab === "changes") void loadGitStatus();
    else void loadGitGraph();
  };

  const parentDir = () => {
    const parts = inspector.dirPath.split("/").filter(Boolean);
    parts.pop();
    return parts.join("/");
  };

  return (
    <div className="flex h-full flex-col bg-[var(--surface)] text-[var(--fg)]">
      <div className="flex h-12 shrink-0 items-center justify-between border-b border-[var(--border)] px-3.5">
        <div className="flex items-center gap-2 text-[13px] font-semibold tracking-tight text-[var(--fg)]">
          <span>Remote Inspector</span>
        </div>
        <div className="flex items-center gap-2">
          {inspector.gitStatus?.branch && (
            <span className="liquid-glass-subtle flex items-center gap-1 rounded-full px-2.5 py-0.5 text-[11px] font-medium text-[var(--fg)] font-mono-tabular">
              <GitBranch className="h-3 w-3 text-[var(--muted)]" />
              {inspector.gitStatus.branch}
            </span>
          )}
          <button
            type="button"
            onClick={refresh}
            className="flex h-7 w-7 items-center justify-center rounded-lg text-[var(--muted)] transition hover:bg-[var(--elevated)] hover:text-[var(--fg)] active:scale-95"
            aria-label="刷新"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${inspector.loading ? "animate-spin" : ""}`} />
          </button>
        </div>
      </div>

      {/* Sliding tab bar */}
      <div className="grid grid-cols-3 border-b border-[var(--border)] px-2 pt-1">
        {TABS.map((t) => {
          const active = inspector.tab === t.id;
          return (
            <button
              key={t.id}
              type="button"
              onClick={() => setInspectorTab(t.id)}
              className={`relative py-2 text-[12.5px] font-medium transition ${
                active ? "text-[var(--fg)]" : "text-[var(--faint)] hover:text-[var(--muted)]"
              }`}
            >
              {t.label}
              {active && (
                <motion.div
                  layoutId="inspector-tab-underline"
                  transition={{ type: "spring", stiffness: 500, damping: 36 }}
                  className="absolute inset-x-3 bottom-0 h-[2px] rounded-full bg-[var(--accent)]"
                />
              )}
            </button>
          );
        })}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-3">
        {inspector.error && (
          <div className="mb-3 rounded-xl border border-[var(--amber)]/30 bg-[var(--amber)]/10 px-3 py-2 text-[12px] text-[var(--amber)]">
            {inspector.error}
          </div>
        )}

        {!inspector.projectId ? (
          <div className="py-10 text-center text-[13px] text-[var(--faint)]">
            选择一个远程项目或会话以检查文件与 Git 状态
          </div>
        ) : inspector.tab === "files" ? (
          inspector.filePreview ? (
            <div className="space-y-2.5">
              <div className="flex items-center justify-between gap-2">
                <button
                  type="button"
                  onClick={clearFilePreview}
                  className="flex items-center gap-1.5 rounded-lg bg-[var(--elevated)] px-2.5 py-1 text-[12px] text-[var(--fg)] hover:bg-[var(--elevated-2)]"
                >
                  <ArrowLeft className="h-3.5 w-3.5" />
                  返回
                </button>
                <span className="truncate text-[12px] text-[var(--muted)] font-mono-tabular">
                  {inspector.filePreview.path}
                </span>
              </div>
              {inspector.filePreview.binary ? (
                <div className="rounded-xl border border-[var(--border)] bg-[var(--elevated)] p-4 text-center text-[12.5px] text-[var(--muted)]">
                  二进制文件（{inspector.filePreview.size} 字节）
                </div>
              ) : (
                <pre className="overflow-x-auto rounded-xl border border-[var(--border)] bg-[var(--code-bg)] p-3 font-mono-tabular text-[11.5px] leading-[1.6] text-[var(--fg)]">
                  {inspector.filePreview.content}
                </pre>
              )}
            </div>
          ) : (
            <div className="space-y-0.5">
              {inspector.dirPath && (
                <button
                  type="button"
                  onClick={() => void loadFiles(parentDir())}
                  className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[12.5px] text-[var(--muted)] hover:bg-[var(--elevated)] hover:text-[var(--fg)]"
                >
                  <ArrowLeft className="h-3.5 w-3.5" />
                  ..
                </button>
              )}
              {inspector.files.map((f) => (
                <button
                  key={f.path}
                  type="button"
                  onClick={() => (f.dir ? void loadFiles(f.path) : void readFile(f.path))}
                  className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-left text-[12.5px] text-[var(--fg)] transition hover:bg-[var(--elevated)]"
                >
                  {f.dir ? (
                    <Folder className="h-3.5 w-3.5 shrink-0 text-[var(--muted)]" />
                  ) : (
                    <FileCode2 className="h-3.5 w-3.5 shrink-0 text-[var(--faint)]" />
                  )}
                  <span className="truncate font-mono-tabular">{f.name}</span>
                </button>
              ))}
              {!inspector.loading && inspector.files.length === 0 && (
                <div className="py-8 text-center text-[12.5px] text-[var(--faint)]">空目录</div>
              )}
            </div>
          )
        ) : inspector.tab === "changes" ? (
          <div className="space-y-3">
            {inspector.gitStatus?.changes && inspector.gitStatus.changes.length > 0 ? (
              <>
                <div className="space-y-0.5">
                  {inspector.gitStatus.changes.map((c) => {
                    const idx = (c.index || "").trim();
                    const wt = (c.worktree || "").trim();
                    const hasStaged = idx !== "" && idx !== "?";
                    const wantStaged = hasStaged && wt === "";
                    const active = inspector.diffPath === c.path && inspector.diffStaged === wantStaged;
                    const badge = wt || idx || "M";
                    const badgeColor =
                      badge === "A" || badge === "?"
                        ? "text-[var(--green)]"
                        : badge === "D"
                          ? "text-[var(--red)]"
                          : "text-[var(--amber)]";
                    return (
                      <button
                        key={`${idx}-${wt}-${c.path}`}
                        type="button"
                        onClick={() => void loadGitDiff(c.path, wantStaged)}
                        className={`flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[12px] transition ${
                          active
                            ? "bg-[var(--elevated-2)] text-[var(--fg)]"
                            : "text-[var(--muted)] hover:bg-[var(--elevated)] hover:text-[var(--fg)]"
                        }`}
                      >
                        <span className={`w-4 shrink-0 font-mono-tabular font-semibold ${badgeColor}`}>
                          {badge}
                        </span>
                        <span className="truncate font-mono-tabular">{c.path}</span>
                      </button>
                    );
                  })}
                </div>
                {inspector.diffPath && (
                  <div className="space-y-1.5">
                    <div className="truncate px-1 text-[11.5px] text-[var(--muted)] font-mono-tabular">
                      {inspector.diffPath}
                    </div>
                    <DiffViewer diff={inspector.diffText} />
                  </div>
                )}
              </>
            ) : (
              !inspector.loading && (
                <div className="py-8 text-center text-[12.5px] text-[var(--faint)]">工作区干净</div>
              )
            )}
          </div>
        ) : inspector.commitDetail ? (
          <div className="space-y-2.5">
            <button
              type="button"
              onClick={() => void loadGitGraph()}
              className="flex items-center gap-1.5 rounded-lg bg-[var(--elevated)] px-2.5 py-1 text-[12px] text-[var(--fg)] hover:bg-[var(--elevated-2)]"
            >
              <ArrowLeft className="h-3.5 w-3.5" />
              返回提交列表
            </button>
            <div className="rounded-xl border border-[var(--border)] bg-[var(--elevated)]/60 p-3">
              <div className="whitespace-pre-wrap text-[13px] font-medium text-[var(--fg)]">
                {inspector.commitDetail.message || inspector.commitDetail.hash}
              </div>
              <div className="mt-1 flex items-center gap-2 text-[11.5px] text-[var(--muted)] font-mono-tabular">
                <span>{inspector.commitDetail.hash.slice(0, 7)}</span>
                {inspector.commitDetail.email && <span>· {inspector.commitDetail.email}</span>}
              </div>
            </div>
            <DiffViewer diff={inspector.commitDetail.diff || ""} />
          </div>
        ) : (
          <div className="space-y-1">
            {inspector.commits.map((c) => (
              <button
                key={c.hash}
                type="button"
                onClick={() => void loadGitCommit(c.hash)}
                className="flex w-full items-start gap-2.5 rounded-xl px-2.5 py-2 text-left transition hover:bg-[var(--elevated)]"
              >
                <GitCommitHorizontal className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--faint)]" />
                <div className="min-w-0 flex-1">
                  <div className="truncate text-[12.5px] font-medium text-[var(--fg)]">{c.subject}</div>
                  <div className="mt-0.5 flex items-center gap-2 text-[11px] text-[var(--faint)] font-mono-tabular">
                    <span>{c.short}</span>
                    {c.author && <span className="truncate">{c.author}</span>}
                  </div>
                </div>
              </button>
            ))}
            {!inspector.loading && inspector.commits.length === 0 && (
              <div className="py-8 text-center text-[12.5px] text-[var(--faint)]">暂无提交记录</div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
