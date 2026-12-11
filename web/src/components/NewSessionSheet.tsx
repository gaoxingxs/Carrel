import { useEffect, useMemo, useState } from "react";
import { Drawer } from "vaul";
import { Send, Sparkles, X } from "lucide-react";
import { useCarrelStore } from "../store/useCarrelStore";

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  defaultProjectId?: string;
}

export function NewSessionSheet({ open, onOpenChange, defaultProjectId }: Props) {
  const { directory, createSession, showToast, connState, role } = useCarrelStore();

  const projects = useMemo(
    () => directory.filter((e) => e.kind === "project"),
    [directory]
  );

  const [projectId, setProjectId] = useState(defaultProjectId || "");
  const [checkoutId, setCheckoutId] = useState("");
  const [agent, setAgent] = useState("");
  const [prompt, setPrompt] = useState("");

  useEffect(() => {
    if (!open) return;
    if (defaultProjectId) {
      setProjectId(defaultProjectId);
    } else if (projects.length > 0) {
      setProjectId((prev) => (prev && projects.some((p) => p.id === prev) ? prev : projects[0].id));
    }
  }, [open, defaultProjectId, projects]);

  const checkouts = useMemo(
    () => directory.filter((e) => e.kind === "checkout" && e.project === projectId),
    [directory, projectId]
  );

  useEffect(() => {
    if (checkouts.length > 0 && !checkouts.some((c) => c.id === checkoutId)) {
      setCheckoutId(checkouts[0].id);
    }
  }, [checkouts, checkoutId]);

  const activeCheckout = checkouts.find((c) => c.id === checkoutId);
  const launchable = activeCheckout?.launch || [];

  useEffect(() => {
    if (launchable.length === 0) {
      if (agent !== "") setAgent("");
    } else if (!launchable.includes(agent)) {
      setAgent(launchable[0]);
    }
  }, [launchable, agent]);

  const canSubmit = connState === "connected" && role !== "watch" && !!projectId && !!agent;

  const submit = () => {
    if (!canSubmit) return;
    if (createSession(projectId, checkoutId, agent, prompt)) {
      setPrompt("");
      showToast(`正在启动 ${agent}…`);
      onOpenChange(false);
    } else {
      showToast("发送启动指令失败");
    }
  };

  return (
    <Drawer.Root open={open} onOpenChange={onOpenChange}>
      <Drawer.Portal>
        <Drawer.Overlay className="fixed inset-0 z-40 bg-black/55 backdrop-blur-xs" />
        <Drawer.Content className="liquid-sheet fixed inset-x-0 bottom-0 z-50 mx-auto flex max-w-lg flex-col rounded-t-[24px] outline-none">
          <div className="mx-auto mt-3 mb-2 h-1 w-9 rounded-full bg-white/25" />

          <div className="flex items-center justify-between px-5 pb-3">
            <div className="flex items-center gap-2">
              <Sparkles className="h-4 w-4 text-zinc-200" />
              <Drawer.Title className="text-[16px] font-semibold tracking-tight text-white">
                新建远程会话
              </Drawer.Title>
            </div>
            <button
              type="button"
              onClick={() => onOpenChange(false)}
              className="flex h-7 w-7 items-center justify-center rounded-full bg-white/8 text-zinc-400 transition hover:bg-white/15 hover:text-white"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="space-y-3.5 px-5 pb-[max(1.25rem,env(safe-area-inset-bottom))]">
            <div className="grid grid-cols-2 gap-2.5">
              <div className="space-y-1">
                <label className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                  项目
                </label>
                <select
                  value={projectId}
                  onChange={(e) => setProjectId(e.target.value)}
                  className="h-10 w-full rounded-xl border border-white/10 bg-black/55 px-3 text-[13px] text-zinc-100 focus:border-white/30 focus:outline-none"
                >
                  {projects.map((p) => (
                    <option key={p.id} value={p.id} className="bg-zinc-900">
                      {p.name}
                    </option>
                  ))}
                </select>
              </div>
              <div className="space-y-1">
                <label className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                  智能体
                </label>
                <select
                  value={agent}
                  onChange={(e) => setAgent(e.target.value)}
                  className="h-10 w-full rounded-xl border border-white/10 bg-black/55 px-3 text-[13px] text-zinc-100 focus:border-white/30 focus:outline-none"
                >
                  {launchable.length === 0 ? (
                    <option value="" className="bg-zinc-900">
                      无可用 Agent
                    </option>
                  ) : (
                    launchable.map((a) => (
                      <option key={a} value={a} className="bg-zinc-900">
                        {a}
                      </option>
                    ))
                  )}
                </select>
              </div>
            </div>

            {checkouts.length > 1 && (
              <div className="space-y-1">
                <label className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                  工作树
                </label>
                <select
                  value={checkoutId}
                  onChange={(e) => setCheckoutId(e.target.value)}
                  className="h-10 w-full rounded-xl border border-white/10 bg-black/55 px-3 text-[13px] text-zinc-100 focus:border-white/30 focus:outline-none"
                >
                  {checkouts.map((c) => (
                    <option key={c.id} value={c.id} className="bg-zinc-900">
                      {c.branch || c.name}
                    </option>
                  ))}
                </select>
              </div>
            )}

            <div className="space-y-1">
              <label className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                初始指令（可选）
              </label>
              <textarea
                rows={3}
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
                placeholder="输入要交给 Agent 执行的任务…"
                className="w-full resize-none rounded-xl border border-white/12 bg-black/50 p-3 text-[13.5px] text-zinc-100 placeholder:text-zinc-600 focus:border-white/35 focus:outline-none"
              />
            </div>

            {role === "watch" && (
              <div className="rounded-xl border border-amber-500/25 bg-amber-500/10 px-3 py-2 text-[12px] text-amber-300">
                当前设备为只读观察模式，无法创建远程会话
              </div>
            )}

            <button
              type="button"
              disabled={!canSubmit}
              onClick={submit}
              className="liquid-pill-specular flex h-11 w-full items-center justify-center gap-2 rounded-xl bg-white text-[14px] font-medium text-zinc-950 transition hover:bg-zinc-200 active:scale-[0.985] disabled:opacity-40"
            >
              <Send className="h-4 w-4" />
              启动会话
            </button>
          </div>
        </Drawer.Content>
      </Drawer.Portal>
    </Drawer.Root>
  );
}
