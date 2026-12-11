import { Drawer } from "vaul";
import { Check, Copy, Laptop, Plus, Trash2, X } from "lucide-react";
import { useCarrelStore } from "../store/useCarrelStore";

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onAddDevice: () => void;
}

export function DeviceSwitcherSheet({ open, onOpenChange, onAddDevice }: Props) {
  const {
    devices,
    activeDeviceId,
    activeEndpoint,
    activeKey,
    connState,
    connectDevice,
    removeDevice,
    showToast,
  } = useCarrelStore();

  const copyCurrentLink = async () => {
    if (!activeKey || !activeEndpoint) return;
    const url =
      activeEndpoint === location.origin
        ? `${location.origin}/#k=${activeKey}`
        : `${location.origin}/#e=${encodeURIComponent(activeEndpoint)}&k=${activeKey}`;
    try {
      await navigator.clipboard.writeText(url);
      showToast("已复制设备访问链接");
    } catch {
      showToast("复制失败，请手动复制地址栏");
    }
  };

  return (
    <Drawer.Root open={open} onOpenChange={onOpenChange}>
      <Drawer.Portal>
        <Drawer.Overlay className="fixed inset-0 z-40 bg-black/55 backdrop-blur-xs" />
        <Drawer.Content className="liquid-sheet fixed inset-x-0 bottom-0 z-50 mx-auto flex max-h-[82dvh] max-w-lg flex-col rounded-t-[24px] outline-none">
          <div className="mx-auto mt-3 mb-2 h-1 w-9 rounded-full bg-[var(--border-strong)]" />

          <div className="flex items-center justify-between px-5 pb-3">
            <div className="flex items-center gap-2.5">
              <Drawer.Title className="text-[16px] font-semibold tracking-tight text-[var(--fg)]">
                切换设备
              </Drawer.Title>
              <span className="rounded-full border border-[var(--border)] bg-[var(--elevated)] px-2 py-0.5 text-[11px] font-medium text-[var(--muted)] font-mono-tabular">
                {devices.length} 台已配对
              </span>
            </div>
            <button
              type="button"
              onClick={() => onOpenChange(false)}
              className="flex h-7 w-7 items-center justify-center rounded-full bg-[var(--elevated)] text-[var(--muted)] transition hover:bg-[var(--elevated-2)] hover:text-[var(--fg)] active:scale-95"
              aria-label="关闭"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="overflow-y-auto px-4 pb-2">
            <div className="mb-1.5 px-1 text-[11px] font-medium uppercase tracking-wider text-[var(--faint)]">
              已配对桌面端
            </div>
            {devices.length === 0 ? (
              <div className="rounded-2xl border border-[var(--border)] bg-[var(--surface)]/60 px-4 py-8 text-center text-sm text-[var(--muted)]">
                还没有已配对的桌面设备
              </div>
            ) : (
              <div className="divide-y divide-[var(--border)] overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--surface)]/60">
                {devices.map((d) => {
                  const isActive = d.id === activeDeviceId;
                  const host = (() => {
                    try {
                      return new URL(d.endpoint).host;
                    } catch {
                      return d.endpoint;
                    }
                  })();
                  return (
                    <div
                      key={d.id}
                      className={`group flex items-center gap-3 px-3.5 py-3 transition ${
                        isActive ? "bg-[var(--elevated)]" : "hover:bg-[var(--elevated)]/60"
                      }`}
                    >
                      <button
                        type="button"
                        onClick={() => {
                          if (!isActive) connectDevice(d);
                          onOpenChange(false);
                        }}
                        className="flex min-w-0 flex-1 items-center gap-3 text-left"
                      >
                        <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-[var(--border)] bg-[var(--elevated)] text-[var(--fg)]">
                          <Laptop className="h-4 w-4" />
                        </div>
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-2">
                            <span className="truncate text-[14px] font-medium text-[var(--fg)]">
                              {d.name || host}
                            </span>
                            {isActive && (
                              <span
                                className={`h-2 w-2 shrink-0 rounded-full ${
                                  connState === "connected"
                                    ? "bg-[var(--green)]"
                                    : connState === "connecting"
                                      ? "animate-pulse bg-[var(--amber)]"
                                      : "bg-[var(--faint)]"
                                }`}
                              />
                            )}
                          </div>
                          <div className="truncate text-[12px] text-[var(--muted)] font-mono-tabular">
                            {host}
                          </div>
                        </div>
                        {isActive && <Check className="h-4 w-4 shrink-0 text-[var(--fg)]" />}
                      </button>
                      <button
                        type="button"
                        onClick={() => removeDevice(d.id)}
                        className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-[var(--faint)] transition hover:bg-[var(--red)]/15 hover:text-[var(--red)] active:scale-95"
                        aria-label="移除设备"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  );
                })}
              </div>
            )}
          </div>

          <div className="flex flex-col gap-2 px-4 pt-3 pb-[max(1rem,env(safe-area-inset-bottom))]">
            <button
              type="button"
              onClick={() => {
                onOpenChange(false);
                onAddDevice();
              }}
              className="liquid-pill-specular flex h-11 w-full items-center justify-center gap-2 rounded-xl bg-[var(--accent)] text-[14px] font-medium text-[var(--on-accent)] transition hover:opacity-90 active:scale-[0.985]"
            >
              <Plus className="h-4 w-4" />
              添加新设备
            </button>
            {activeKey && (
              <button
                type="button"
                onClick={copyCurrentLink}
                className="flex h-10 w-full items-center justify-center gap-2 rounded-xl border border-[var(--border)] bg-[var(--elevated)] text-[13px] font-medium text-[var(--fg)] transition hover:border-[var(--border-strong)] hover:bg-[var(--elevated-2)] active:scale-[0.985]"
              >
                <Copy className="h-3.5 w-3.5" />
                复制当前设备访问链接
              </button>
            )}
          </div>
        </Drawer.Content>
      </Drawer.Portal>
    </Drawer.Root>
  );
}
