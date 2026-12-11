import { useCallback, useEffect, useRef, useState } from "react";
import { Drawer } from "vaul";
import { Camera, Image as ImageIcon, Link2, X } from "lucide-react";
import jsQR from "jsqr";
import { useCarrelStore } from "../store/useCarrelStore";

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

const MAX_SCAN_EDGE = 720;
const MAX_IMAGE_EDGE = 1280;
const SCAN_INTERVAL_MS = 160;

function formatCameraError(error: unknown): string {
  if (error instanceof DOMException || (error && typeof error === "object" && "name" in error)) {
    const name = String((error as { name?: unknown }).name || "");
    if (name === "NotAllowedError" || name === "PermissionDeniedError") {
      return "未获得摄像头权限，请在浏览器设置中允许访问相机，或改用图片识别";
    }
    if (name === "NotFoundError" || name === "DevicesNotFoundError") {
      return "未检测到可用摄像头，请改用图片识别或粘贴配对链接";
    }
    if (name === "NotReadableError" || name === "TrackStartError") {
      return "摄像头正被其他应用占用或启动失败，请关闭占用后重试";
    }
    if (name === "AbortError") {
      return "摄像头启动被中断，请重试";
    }
  }
  return "无法打开摄像头，请改用图片识别或粘贴配对链接";
}

export function AddDeviceSheet({ open, onOpenChange }: Props) {
  const { pairFromLink } = useCarrelStore();
  const [linkInput, setLinkInput] = useState("");
  const [err, setErr] = useState("");
  const [startingCamera, setStartingCamera] = useState(false);
  const [scanning, setScanning] = useState(false);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const fileRef = useRef<HTMLInputElement | null>(null);
  const scanTimerRef = useRef<number | null>(null);
  const scanGenRef = useRef(0);
  const openRef = useRef(open);
  openRef.current = open;

  const stopCamera = useCallback(() => {
    scanGenRef.current += 1;
    if (scanTimerRef.current !== null) {
      window.clearTimeout(scanTimerRef.current);
      scanTimerRef.current = null;
    }
    streamRef.current?.getTracks().forEach((t) => t.stop());
    streamRef.current = null;
    if (videoRef.current) {
      videoRef.current.srcObject = null;
    }
    setStartingCamera(false);
    setScanning(false);
  }, []);

  useEffect(() => {
    if (!open) {
      stopCamera();
    }
    return () => {
      stopCamera();
    };
  }, [open, stopCamera]);

  useEffect(() => {
    if (!scanning) return;
    const video = videoRef.current;
    const stream = streamRef.current;
    if (!video || !stream) return;

    const gen = scanGenRef.current;
    let cancelled = false;
    const canvas = document.createElement("canvas");
    const ctx = canvas.getContext("2d", { willReadFrequently: true });

    video.srcObject = stream;
    void video
      .play()
      .then(() => {
        if (cancelled || gen !== scanGenRef.current) return;
        const tick = () => {
          if (cancelled || gen !== scanGenRef.current || !streamRef.current || !videoRef.current) {
            return;
          }
          const v = videoRef.current;
          if (v.readyState >= v.HAVE_CURRENT_DATA && v.videoWidth > 0 && v.videoHeight > 0 && ctx) {
            const scale = Math.min(1, MAX_SCAN_EDGE / Math.max(v.videoWidth, v.videoHeight));
            const w = Math.max(1, Math.round(v.videoWidth * scale));
            const h = Math.max(1, Math.round(v.videoHeight * scale));
            if (canvas.width !== w || canvas.height !== h) {
              canvas.width = w;
              canvas.height = h;
            }
            ctx.drawImage(v, 0, 0, w, h);
            const img = ctx.getImageData(0, 0, w, h);
            const qr = jsQR(img.data, img.width, img.height, { inversionAttempts: "attemptBoth" });
            if (qr?.data) {
              setLinkInput(qr.data);
              stopCamera();
              return;
            }
          }
          scanTimerRef.current = window.setTimeout(tick, SCAN_INTERVAL_MS);
        };
        scanTimerRef.current = window.setTimeout(tick, SCAN_INTERVAL_MS);
      })
      .catch((error) => {
        if (cancelled || gen !== scanGenRef.current) return;
        setErr(formatCameraError(error));
        stopCamera();
      });

    return () => {
      cancelled = true;
      if (scanTimerRef.current !== null) {
        window.clearTimeout(scanTimerRef.current);
        scanTimerRef.current = null;
      }
      video.srcObject = null;
      canvas.width = 0;
      canvas.height = 0;
    };
  }, [scanning, stopCamera]);

  const handleClose = (next: boolean) => {
    if (!next) {
      stopCamera();
      setErr("");
    }
    onOpenChange(next);
  };

  const startCamera = async () => {
    if (startingCamera) return;
    setErr("");
    stopCamera();

    if (!window.isSecureContext || !navigator.mediaDevices?.getUserMedia) {
      setErr("当前非 HTTPS 安全环境或浏览器不支持摄像头，请改用图片识别或粘贴配对链接");
      return;
    }

    const gen = ++scanGenRef.current;
    setStartingCamera(true);
    try {
      let stream: MediaStream;
      try {
        stream = await navigator.mediaDevices.getUserMedia({
          video: {
            facingMode: { ideal: "environment" },
            width: { ideal: 1280 },
            height: { ideal: 720 },
          },
          audio: false,
        });
      } catch (firstErr) {
        const name = firstErr instanceof DOMException ? firstErr.name : "";
        if (name === "OverconstrainedError" || name === "NotFoundError") {
          stream = await navigator.mediaDevices.getUserMedia({ video: true, audio: false });
        } else {
          throw firstErr;
        }
      }

      if (!openRef.current || gen !== scanGenRef.current) {
        stream.getTracks().forEach((t) => t.stop());
        return;
      }
      streamRef.current = stream;
      setStartingCamera(false);
      setScanning(true);
    } catch (error) {
      if (gen !== scanGenRef.current) return;
      setStartingCamera(false);
      setErr(formatCameraError(error));
    }
  };

  const handleImageFile = async (file: File) => {
    setErr("");
    let bmp: ImageBitmap | null = null;
    try {
      bmp = await createImageBitmap(file);
      const scale = Math.min(1, MAX_IMAGE_EDGE / Math.max(bmp.width, bmp.height));
      const canvas = document.createElement("canvas");
      canvas.width = Math.max(1, Math.round(bmp.width * scale));
      canvas.height = Math.max(1, Math.round(bmp.height * scale));
      const ctx = canvas.getContext("2d", { willReadFrequently: true });
      if (!ctx) throw new Error("canvas");
      ctx.drawImage(bmp, 0, 0, canvas.width, canvas.height);
      const img = ctx.getImageData(0, 0, canvas.width, canvas.height);
      const qr = jsQR(img.data, img.width, img.height, { inversionAttempts: "attemptBoth" });
      if (!qr?.data) {
        setErr("未在图片中识别到配对二维码");
        return;
      }
      setLinkInput(qr.data);
    } catch {
      setErr("读取二维码图片失败");
    } finally {
      bmp?.close();
    }
  };

  const submit = () => {
    setErr("");
    try {
      pairFromLink(linkInput);
      setLinkInput("");
      handleClose(false);
    } catch (e) {
      setErr((e as Error).message || "配对链接格式不正确");
    }
  };

  return (
    <Drawer.Root open={open} onOpenChange={handleClose}>
      <Drawer.Portal>
        <Drawer.Overlay className="fixed inset-0 z-40 bg-black/55 backdrop-blur-xs" />
        <Drawer.Content className="liquid-sheet fixed inset-x-0 bottom-0 z-50 mx-auto flex max-w-lg flex-col rounded-t-[24px] outline-none">
          <div className="mx-auto mt-3 mb-2 h-1 w-9 rounded-full bg-[var(--border-strong)]" />

          <div className="flex items-center justify-between px-5 pb-3">
            <Drawer.Title className="text-[16px] font-semibold tracking-tight text-[var(--fg)]">
              添加桌面设备
            </Drawer.Title>
            <button
              type="button"
              onClick={() => handleClose(false)}
              className="flex h-7 w-7 items-center justify-center rounded-full bg-[var(--elevated)] text-[var(--muted)] transition hover:bg-[var(--elevated-2)] hover:text-[var(--fg)]"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="space-y-3.5 px-5 pb-[max(1.25rem,env(safe-area-inset-bottom))]">
            <div className="grid grid-cols-2 gap-2.5">
              <button
                type="button"
                disabled={startingCamera}
                onClick={scanning ? stopCamera : () => void startCamera()}
                className="flex h-10 items-center justify-center gap-2 rounded-xl border border-[var(--border)] bg-[var(--elevated)] text-[13px] font-medium text-[var(--fg)] transition hover:border-[var(--border-strong)] hover:bg-[var(--elevated-2)] active:scale-[0.98] disabled:opacity-50"
              >
                <Camera className="h-4 w-4" />
                {startingCamera ? "启动中..." : scanning ? "停止扫码" : "扫码配对"}
              </button>
              <button
                type="button"
                onClick={() => fileRef.current?.click()}
                className="flex h-10 items-center justify-center gap-2 rounded-xl border border-[var(--border)] bg-[var(--elevated)] text-[13px] font-medium text-[var(--fg)] transition hover:border-[var(--border-strong)] hover:bg-[var(--elevated-2)] active:scale-[0.98]"
              >
                <ImageIcon className="h-4 w-4" />
                识别二维码图片
              </button>
              <input
                ref={fileRef}
                type="file"
                accept="image/*"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  e.target.value = "";
                  if (f) void handleImageFile(f);
                }}
              />
            </div>

            {scanning && (
              <div className="overflow-hidden rounded-2xl border border-[var(--border-strong)] bg-black">
                <video
                  ref={videoRef}
                  autoPlay
                  playsInline
                  muted
                  className="max-h-56 w-full object-cover"
                />
              </div>
            )}

            <div className="space-y-1.5">
              <label className="flex items-center gap-1.5 text-[12px] font-medium text-[var(--muted)]">
                <Link2 className="h-3.5 w-3.5" />
                配对链接
              </label>
              <input
                type="url"
                value={linkInput}
                onChange={(e) => setLinkInput(e.target.value)}
                onKeyDown={(e) => e.key === "Enter" && submit()}
                placeholder="https://.../#e=...&k=...&c=123456"
                className="h-11 w-full rounded-xl border border-[var(--border-strong)] bg-[var(--input-bg)] px-3.5 text-[16px] text-[var(--fg)] placeholder:text-[var(--faint)] focus:border-[var(--accent)] focus:outline-none font-mono-tabular md:text-[13px]"
              />
            </div>

            {err && (
              <div className="rounded-xl border border-[var(--red)]/30 bg-[var(--red)]/10 px-3 py-2 text-[12.5px] text-[var(--red)]">
                {err}
              </div>
            )}

            <button
              type="button"
              disabled={!linkInput.trim()}
              onClick={submit}
              className="liquid-pill-specular flex h-11 w-full items-center justify-center rounded-xl bg-[var(--accent)] text-[14px] font-medium text-[var(--on-accent)] transition hover:opacity-90 active:scale-[0.985] disabled:opacity-40"
            >
              配对并连接
            </button>
          </div>
        </Drawer.Content>
      </Drawer.Portal>
    </Drawer.Root>
  );
}
