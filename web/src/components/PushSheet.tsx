import { Bell, BellOff, Loader2, RefreshCw, Send } from "lucide-react";
import { Drawer } from "vaul";
import { useShallow } from "zustand/react/shallow";
import { PUSH_MESSAGES } from "../core/push";
import { useCarrelStore } from "../store/useCarrelStore";

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function PushSheet({ open, onOpenChange }: Props) {
  const { pushState, refreshPush, enablePush, disablePush, testPush } = useCarrelStore(
    useShallow((s) => ({
      pushState: s.pushState,
      refreshPush: s.refreshPush,
      enablePush: s.enablePush,
      disablePush: s.disablePush,
      testPush: s.testPush,
    }))
  );

  const statusText = PUSH_MESSAGES[pushState.status] || PUSH_MESSAGES.pushFailed;
  const resultText = pushState.result
    ? (PUSH_MESSAGES["pushResult_" + pushState.result.state] || PUSH_MESSAGES.pushUnknown) +
      (pushState.result.code
        ? " " + (PUSH_MESSAGES["pushError_" + pushState.result.code] || PUSH_MESSAGES.pushFailed)
        : "")
    : "";
  const showRefresh = !["alertsOn", "alertsOff"].includes(pushState.status);

  return (
    <Drawer.Root open={open} onOpenChange={onOpenChange}>
      <Drawer.Portal>
        <Drawer.Overlay className="fixed inset-0 z-40 bg-black/60 backdrop-blur-sm" />
        <Drawer.Content className="liquid-sheet fixed inset-x-0 bottom-0 z-50 mx-auto flex max-w-lg flex-col rounded-t-3xl outline-none">
          <div className="mx-auto my-2.5 h-1.5 w-11 shrink-0 rounded-full bg-[var(--border-strong)]" />
          <div className="px-5 pb-[max(1.5rem,env(safe-area-inset-bottom,0px))] pt-1">
            <div className="flex items-center gap-2.5">
              <div
                className={`flex h-9 w-9 items-center justify-center rounded-xl border border-[var(--border)] ${
                  pushState.enabled
                    ? "bg-[var(--accent)] text-[var(--on-accent)]"
                    : "bg-[var(--elevated)] text-[var(--muted)]"
                }`}
              >
                {pushState.enabled ? <Bell className="h-4 w-4" /> : <BellOff className="h-4 w-4" />}
              </div>
              <div>
                <Drawer.Title className="text-[15px] font-semibold text-[var(--fg)]">
                  推送提醒
                </Drawer.Title>
                <p className="text-[12px] text-[var(--muted)]">
                  {pushState.enabled ? "已开启" : "未开启"}
                </p>
              </div>
            </div>

            <div className="mt-4 space-y-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)]/80 p-3.5 text-[13px] leading-relaxed text-[var(--fg)]">
              <p role="status">{statusText}</p>
              {resultText && (
                <p role="status" className="border-t border-[var(--border)] pt-2 text-[12px] text-[var(--muted)]">
                  {resultText}
                </p>
              )}
            </div>

            <div className="mt-4 grid grid-cols-2 gap-2">
              {!pushState.enabled && (
                <button
                  type="button"
                  disabled={!pushState.canEnable}
                  onClick={enablePush}
                  className="col-span-2 flex items-center justify-center gap-1.5 rounded-xl bg-[var(--accent)] px-4 py-2.5 text-[13px] font-medium text-[var(--on-accent)] transition hover:opacity-90 disabled:opacity-40"
                >
                  {pushState.busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <Bell className="h-4 w-4" />}
                  <span>开启推送提醒</span>
                </button>
              )}

              {pushState.enabled && (
                <button
                  type="button"
                  disabled={!pushState.canTest}
                  onClick={testPush}
                  className="col-span-2 flex items-center justify-center gap-1.5 rounded-xl bg-[var(--accent)] px-4 py-2.5 text-[13px] font-medium text-[var(--on-accent)] transition hover:opacity-90 disabled:opacity-40"
                >
                  {pushState.busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <Send className="h-4 w-4" />}
                  <span>发送测试通知</span>
                </button>
              )}

              {(pushState.canDisable || pushState.enabled) && (
                <button
                  type="button"
                  disabled={pushState.busy}
                  onClick={disablePush}
                  className="flex items-center justify-center gap-1.5 rounded-xl border border-[var(--border)] bg-[var(--elevated)] px-3 py-2 text-[13px] font-medium text-[var(--fg)] transition hover:border-[var(--border-strong)] disabled:opacity-40"
                >
                  <BellOff className="h-3.5 w-3.5" />
                  <span>关闭提醒</span>
                </button>
              )}

              {showRefresh && (
                <button
                  type="button"
                  disabled={pushState.busy}
                  onClick={refreshPush}
                  className="flex items-center justify-center gap-1.5 rounded-xl border border-[var(--border)] bg-[var(--elevated)] px-3 py-2 text-[13px] font-medium text-[var(--fg)] transition hover:border-[var(--border-strong)] disabled:opacity-40"
                >
                  <RefreshCw className="h-3.5 w-3.5" />
                  <span>刷新状态</span>
                </button>
              )}

              <button
                type="button"
                onClick={() => onOpenChange(false)}
                className="flex items-center justify-center rounded-xl border border-[var(--border)] bg-[var(--surface)] px-3 py-2 text-[13px] text-[var(--muted)] transition hover:text-[var(--fg)]"
              >
                关闭
              </button>
            </div>
          </div>
        </Drawer.Content>
      </Drawer.Portal>
    </Drawer.Root>
  );
}
