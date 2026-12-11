import { initiate, sealMessage, Reader, newKey, publicKey, b64url, unb64url, type KeyPair } from "./noise";
import { DEVICE_KEY_STORAGE } from "./devices";
import type { WelcomeMessage } from "./types";

const PROLOGUE = new TextEncoder().encode("carrel-phone/1");
const encoder = new TextEncoder();
const decoder = new TextDecoder();

export const CAPABILITIES = [
  "identity/1",
  "directory/1",
  "history/1",
  "operations/1",
  "chat-stream/1",
  "messages/1",
  "terminal-stream/1",
  "terminal-size/1",
  "push-status-v1",
  "files/1",
  "git/1",
];

export interface CarrelLink {
  welcome: WelcomeMessage;
  send: (msg: Record<string, unknown>) => boolean;
  close: () => void;
}

export function getOrCreateClientKey(): KeyPair {
  try {
    const saved = localStorage.getItem(DEVICE_KEY_STORAGE);
    if (saved) {
      const secret = unb64url(saved);
      if (secret.length === 32) {
        return { secret, public: publicKey(secret) };
      }
    }
  } catch {
    // regenerate below
  }
  const kp = newKey();
  try {
    localStorage.setItem(DEVICE_KEY_STORAGE, b64url(kp.secret));
  } catch {
    // ignore
  }
  return kp;
}

export function clientLabel(): string {
  const ua = navigator.userAgent;
  const os = /iPhone/.test(ua)
    ? "iPhone"
    : /iPad/.test(ua)
      ? "iPad"
      : /Android/.test(ua)
        ? "Android"
        : /Mac OS X/.test(ua)
          ? "Mac"
          : /Windows/.test(ua)
            ? "Windows"
            : /Linux/.test(ua)
              ? "Linux"
              : "";
  const browser = /EdgA?\//.test(ua)
    ? "Edge"
    : /CriOS|Chrome\//.test(ua)
      ? "Chrome"
      : /FxiOS|Firefox\//.test(ua)
        ? "Firefox"
        : /Safari\//.test(ua)
          ? "Safari"
          : "";
  return [os, browser].filter(Boolean).join(" · ") || "Web";
}

export function wsURLForEndpoint(endpoint: string): string {
  const u = new URL(endpoint);
  return (u.protocol === "https:" ? "wss://" : "ws://") + u.host + "/ws";
}

export function connectNoiseWS(opts: {
  endpoint: string;
  serverKey: string;
  code?: string | null;
  signal?: AbortSignal;
  onMessage: (msg: Record<string, unknown>) => void;
  onClose: (code: number, reason: string) => void;
}): Promise<CarrelLink> {
  return new Promise((resolve, reject) => {
    if (opts.signal?.aborted) {
      reject(Object.assign(new Error("连接已取消"), { aborted: true }));
      return;
    }
    const url = wsURLForEndpoint(opts.endpoint);
    const ws = new WebSocket(url);
    ws.binaryType = "arraybuffer";
    const own = getOrCreateClientKey();
    const hello: Record<string, unknown> = {
      v: 1,
      label: clientLabel(),
      capabilities: CAPABILITIES,
    };
    if (opts.code) hello.code = opts.code;

    const hs = initiate(own, unb64url(opts.serverKey), PROLOGUE, encoder.encode(JSON.stringify(hello)));
    let link: CarrelLink | null = null;
    let reader: Reader | null = null;
    let settled = false;

    const onAbort = () => {
      if (!settled) {
        settled = true;
        reject(Object.assign(new Error("连接已取消"), { aborted: true }));
      }
      ws.close();
    };
    opts.signal?.addEventListener("abort", onAbort, { once: true });

    const fail = (err: Error & { code?: string; closeCode?: number }) => {
      if (settled) return;
      settled = true;
      opts.signal?.removeEventListener("abort", onAbort);
      reject(err);
    };

    ws.onopen = () => {
      if (opts.signal?.aborted) {
        ws.close();
        return;
      }
      ws.send(hs.message);
    };

    ws.onmessage = (ev) => {
      const data = new Uint8Array(ev.data as ArrayBuffer);
      if (!link) {
        try {
          const answer = hs.finish(data);
          const welcome = JSON.parse(decoder.decode(answer.payload)) as WelcomeMessage;
          if (welcome.error) {
            fail(Object.assign(new Error(welcome.error), { code: welcome.error }));
            ws.close();
            return;
          }
          reader = new Reader(answer.receive);
          link = {
            welcome,
            send(msg) {
              if (ws.readyState !== WebSocket.OPEN) return false;
              const raw = encoder.encode(JSON.stringify(msg));
              if (raw.length > 1 << 20 || ws.bufferedAmount + raw.length > 1 << 20) {
                ws.close();
                return false;
              }
              for (const chunk of sealMessage(answer.send, raw)) {
                ws.send(chunk);
              }
              return true;
            },
            close() {
              ws.close();
            },
          };
          settled = true;
          opts.signal?.removeEventListener("abort", onAbort);
          resolve(link);
        } catch {
          fail(Object.assign(new Error("握手失败，请检查设备密钥或重新配对"), { code: "handshake" }));
          ws.close();
        }
        return;
      }

      try {
        const whole = reader?.add(data);
        if (whole) {
          opts.onMessage(JSON.parse(decoder.decode(whole)) as Record<string, unknown>);
        }
      } catch {
        ws.close();
      }
    };

    ws.onclose = (ev) => {
      opts.signal?.removeEventListener("abort", onAbort);
      if (!settled) {
        fail(Object.assign(new Error("连接已断开"), { closeCode: ev.code }));
      } else if (!opts.signal?.aborted) {
        opts.onClose(ev.code, ev.reason);
      }
    };
    ws.onerror = () => {};
  });
}
