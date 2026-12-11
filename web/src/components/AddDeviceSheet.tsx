import { useEffect, useRef, useState } from "react";
import { Drawer } from "vaul";
import { Camera, Image as ImageIcon, Link2, X } from "lucide-react";
import jsQR from "jsqr";
import { useCarrelStore } from "../store/useCarrelStore";

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function AddDeviceSheet({ open, onOpenChange }: Props) {
  const { pairFromLink } = useCarrelStore();
  const [linkInput, setLinkInput] = useState("");
  const [err, setErr] = useState("");
  const [scanning, setScanning] = useState(false);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const fileRef = useRef<HTMLInputElement | null>(null);
  const openRef = useRef(open);
  openRef.current = open;

  const stopCamera = () => {
    streamRef.current?.getTracks().forEach((t) => t.stop());
    streamRef.current = null;
    setScanning(false);
  };

  useEffect(() => {
    if (!open) {
      streamRef.current?.getTracks().forEach((t) => t.stop());
      streamRef.current = null;
      setScanning(false);
    }
    return () => {
      streamRef.current?.getTracks().forEach((t) => t.stop());
      streamRef.current = null;
    };
  }, [open]);

  const handleClose = (next: boolean) => {
    if (!next) {
      stopCamera();
      setErr("");
    }
    onOpenChange(next);
  };

  const startCamera = async () => {
    setErr("");
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        video: { facingMode: "environment" },
        audio: false,
      });
      if (!openRef.current) {
        stream.getTracks().forEach((t) => t.stop());
        return;
      }
      streamRef.current = stream;
      setScanning(true);
      requestAnimationFrame(() => {
        const video = videoRef.current;
        if (!video) return;
        video.srcObject = stream;
        void video.play();
        const canvas = document.createElement("canvas");
        const ctx = canvas.getContext("2d");
        const tick = () => {
          if (!streamRef.current || !videoRef.current) return;
          if (video.readyState === video.HAVE_ENOUGH_DATA && ctx) {
            canvas.width = video.videoWidth;
            canvas.height = video.videoHeight;
            ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
            const img = ctx.getImageData(0, 0, canvas.width, canvas.height);
            const qr = jsQR(img.data, img.width, img.height);
            if (qr?.data) {
              setLinkInput(qr.data);
              stopCamera();
              return;
            }
          }
          requestAnimationFrame(tick);
        };
        requestAnimationFrame(tick);
      });
    } catch {
      setErr("无法打开摄像头，请改用图片识别或粘贴配对链接");
    }
  };

  const handleImageFile = async (file: File) => {
    setErr("");
    let bmp: ImageBitmap | null = null;
    try {
      bmp = await createImageBitmap(file);
      const canvas = document.createElement("canvas");
      canvas.width = bmp.width;
      canvas.height = bmp.height;
      const ctx = canvas.getContext("2d");
      if (!ctx) throw new Error("canvas");
      ctx.drawImage(bmp, 0, 0);
      const img = ctx.getImageData(0, 0, canvas.width, canvas.height);
      const qr = jsQR(img.data, img.width, img.height);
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
          <div className="mx-auto mt-3 mb-2 h-1 w-9 rounded-full bg-white/25" />

          <div className="flex items-center justify-between px-5 pb-3">
            <Drawer.Title className="text-[16px] font-semibold tracking-tight text-white">
              添加桌面设备
            </Drawer.Title>
            <button
              type="button"
              onClick={() => handleClose(false)}
              className="flex h-7 w-7 items-center justify-center rounded-full bg-white/8 text-zinc-400 transition hover:bg-white/15 hover:text-white"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="space-y-3.5 px-5 pb-[max(1.25rem,env(safe-area-inset-bottom))]">
            <div className="grid grid-cols-2 gap-2.5">
              <button
                type="button"
                onClick={scanning ? stopCamera : startCamera}
                className="flex h-10 items-center justify-center gap-2 rounded-xl border border-white/10 bg-white/[0.05] text-[13px] font-medium text-zinc-200 transition hover:bg-white/[0.1] active:scale-[0.98]"
              >
                <Camera className="h-4 w-4" />
                {scanning ? "停止扫码" : "扫码配对"}
              </button>
              <button
                type="button"
                onClick={() => fileRef.current?.click()}
                className="flex h-10 items-center justify-center gap-2 rounded-xl border border-white/10 bg-white/[0.05] text-[13px] font-medium text-zinc-200 transition hover:bg-white/[0.1] active:scale-[0.98]"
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
              <div className="overflow-hidden rounded-2xl border border-white/12 bg-black">
                <video ref={videoRef} playsInline muted className="max-h-56 w-full object-cover" />
              </div>
            )}

            <div className="space-y-1.5">
              <label className="flex items-center gap-1.5 text-[12px] font-medium text-zinc-400">
                <Link2 className="h-3.5 w-3.5" />
                配对链接
              </label>
              <input
                type="url"
                value={linkInput}
                onChange={(e) => setLinkInput(e.target.value)}
                onKeyDown={(e) => e.key === "Enter" && submit()}
                placeholder="https://.../#e=...&k=...&c=123456"
                className="h-11 w-full rounded-xl border border-white/12 bg-black/50 px-3.5 text-[13px] text-white placeholder:text-zinc-600 focus:border-white/35 focus:outline-none font-mono-tabular"
              />
            </div>

            {err && (
              <div className="rounded-xl border border-red-500/25 bg-red-500/10 px-3 py-2 text-[12.5px] text-red-300">
                {err}
              </div>
            )}

            <button
              type="button"
              disabled={!linkInput.trim()}
              onClick={submit}
              className="liquid-pill-specular flex h-11 w-full items-center justify-center rounded-xl bg-white text-[14px] font-medium text-zinc-950 transition hover:bg-zinc-200 active:scale-[0.985] disabled:opacity-40"
            >
              配对并连接
            </button>
          </div>
        </Drawer.Content>
      </Drawer.Portal>
    </Drawer.Root>
  );
}
