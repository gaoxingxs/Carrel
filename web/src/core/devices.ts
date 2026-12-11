import { b64url, unb64url, sha256Hex } from "./noise";

export const DIRECTORY_KEY = "carrel.devices";
export const ACTIVE_DEVICE_KEY = "carrel.activeDevice";
export const DEVICE_KEY_STORAGE = "carrel.device";
export const MAX_DEVICES = 32;

export interface DeviceEntry {
  id: string;
  endpoint: string;
  key: string;
  name: string;
  lastUsed: number;
}

export interface ParsedPairing {
  target: DeviceEntry;
  code: string;
}

export function deviceEndpoint(value: string): string {
  const raw = value.trim();
  if (raw.length > 2048 || !/^https?:\/\/[^/?#@%*\s\\]+\/?$/i.test(raw) || raw.replace(/\/$/, "").endsWith(":")) {
    throw new Error("请输入合法的 http:// 或 https:// 设备地址");
  }
  const url = new URL(raw);
  if (!url.hostname || url.username || url.password || url.port === "0" || url.pathname !== "/" || url.search || url.hash) {
    throw new Error("设备地址不能包含路径、查询参数或凭据");
  }
  return url.origin;
}

export function deviceIdentity(key: string): string {
  if (!/^[A-Za-z0-9_-]{43}$/.test(key)) {
    throw new Error("设备公钥格式无效");
  }
  const bytes = unb64url(key);
  if (bytes.length !== 32 || b64url(bytes) !== key) {
    throw new Error("设备公钥长度无效");
  }
  return sha256Hex(bytes);
}

export function parsePairingLink(raw: string): ParsedPairing {
  const trimmed = raw.trim();
  const split = trimmed.indexOf("#");
  if (split < 0) throw new Error("请粘贴包含 #k=...&c=... 的完整配对链接");
  const baseEndpoint = deviceEndpoint(trimmed.slice(0, split));
  const params = new URLSearchParams(trimmed.slice(split + 1));
  const key = params.get("k");
  const code = params.get("c");
  const rawEndpoint = params.get("e");
  if (!key || !code || !/^\d{6}$/.test(code)) {
    throw new Error("配对链接缺少有效密钥或 6 位配对码");
  }
  const id = deviceIdentity(key);
  const endpoint = rawEndpoint ? deviceEndpoint(rawEndpoint) : baseEndpoint;
  return {
    target: {
      id,
      endpoint,
      key,
      name: new URL(endpoint).host,
      lastUsed: Date.now(),
    },
    code,
  };
}

export function isLoopbackHTTP(endpoint: string): boolean {
  try {
    const u = new URL(endpoint);
    return (
      u.protocol === "http:" &&
      (u.hostname === "localhost" || u.hostname === "127.0.0.1" || u.hostname === "::1" || u.hostname === "[::1]")
    );
  } catch {
    return false;
  }
}

export function loadDevices(): DeviceEntry[] {
  try {
    const raw = localStorage.getItem(DIRECTORY_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!parsed || parsed.v !== 1 || !Array.isArray(parsed.entries)) return [];
    const seenIds = new Set<string>();
    const seenEndpoints = new Set<string>();
    const valid: DeviceEntry[] = [];
    for (const e of parsed.entries) {
      if (!e || typeof e !== "object") continue;
      const d = e as Record<string, unknown>;
      if (typeof d.endpoint !== "string" || typeof d.key !== "string" || typeof d.id !== "string") continue;
      try {
        const endpoint = deviceEndpoint(d.endpoint);
        const id = deviceIdentity(d.key);
        if (id !== d.id || seenIds.has(id) || seenEndpoints.has(endpoint)) continue;
        seenIds.add(id);
        seenEndpoints.add(endpoint);
        valid.push({
          id,
          endpoint,
          key: d.key,
          name: typeof d.name === "string" && d.name ? d.name : new URL(endpoint).host,
          lastUsed: typeof d.lastUsed === "number" ? d.lastUsed : 0,
        });
        if (valid.length >= MAX_DEVICES) break;
      } catch {
        // skip malformed entry
      }
    }
    return valid;
  } catch {
    return [];
  }
}

export function saveDevices(entries: DeviceEntry[]) {
  try {
    localStorage.setItem(DIRECTORY_KEY, JSON.stringify({ v: 1, entries: entries.slice(0, MAX_DEVICES) }));
  } catch {
    // ignore storage quota failure
  }
}

export function loadActiveDeviceId(): string | null {
  try {
    return localStorage.getItem(ACTIVE_DEVICE_KEY);
  } catch {
    return null;
  }
}

export function saveActiveDeviceId(id: string | null) {
  try {
    if (id) localStorage.setItem(ACTIVE_DEVICE_KEY, id);
    else localStorage.removeItem(ACTIVE_DEVICE_KEY);
  } catch {
    // ignore
  }
}

export interface ParsedFragment {
  endpoint: string | null;
  key: string | null;
  code: string | null;
  hostId: string | null;
  sessionId: string | null;
  answerKey: string | null;
  answerFP: string | null;
}

export function parseFragmentString(hash: string): ParsedFragment {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  let endpoint: string | null = null;
  let key: string | null = null;
  let code: string | null = null;
  try {
    if (params.get("e")) endpoint = deviceEndpoint(params.get("e")!);
    if (params.get("k")) {
      deviceIdentity(params.get("k")!);
      key = params.get("k");
    }
    if (params.get("c") && /^\d{6}$/.test(params.get("c")!)) {
      code = params.get("c");
    }
  } catch {
    // ignore malformed fragment
  }
  return {
    endpoint,
    key,
    code,
    hostId: params.get("h"),
    sessionId: params.get("a"),
    answerKey: params.get("key"),
    answerFP: params.get("fp"),
  };
}

export function parseInitialFragment(): ParsedFragment {
  const hash = location.hash;
  if (hash) {
    history.replaceState(history.state, "", location.pathname + location.search);
  }
  return parseFragmentString(hash);
}
