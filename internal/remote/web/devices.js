// Public navigation metadata only. Browser identities stay in the storage of
// their own origin; importing a directory never pairs or executes an action.
import { sha256 } from "./crypto.js";
import { b64url, unb64url } from "./noise.js";

export const DIRECTORY_KEY = "carrel.devices";
export const ACTIVE_DEVICE_KEY = "carrel.activeDevice";
export const MAX_DEVICES = 32;
export const MAX_HANDOFF = 16 << 10;
const encoder = new TextEncoder();
const decoder = new TextDecoder("utf-8", { fatal: true });
const fail = (code) => { throw Object.assign(new Error(code), { code }); };

export function deviceEndpoint(value) {
  if (typeof value !== "string") return fail("deviceAddress");
  const raw = value.trim();
  // Validate before URL normalization, which otherwise hides dot paths,
  // backslashes and whitespace inside a host name.
  if (raw.length > 2048 || !/^https?:\/\/[^/?#@%\\\s]+\/?$/i.test(raw) || raw.replace(/\/$/, "").endsWith(":")) return fail("deviceAddress");
  let url;
  try { url = new URL(raw); } catch { return fail("deviceAddress"); }
  if (!url.hostname || url.username || url.password || url.port === "0" || url.pathname !== "/" || url.search || url.hash) return fail("deviceAddress");
  return url.origin;
}

export function deviceIdentity(key) {
  if (typeof key !== "string" || !/^[A-Za-z0-9_-]{43}$/.test(key)) return fail("deviceKey");
  const bytes = unb64url(key);
  if (bytes.length !== 32 || b64url(bytes) !== key) return fail("deviceKey");
  return [...sha256(bytes)].map(b => b.toString(16).padStart(2, "0")).join("");
}

function entry(raw) {
  if (!raw || typeof raw !== "object") return fail("deviceDirectoryInvalid");
  const id = deviceIdentity(raw.key), endpoint = deviceEndpoint(raw.endpoint);
  if (raw.id !== undefined && raw.id !== id) return fail("deviceDirectoryInvalid");
  if (typeof raw.name !== "string" || raw.name.length > 128 || /[\u0000-\u001f\u007f]/.test(raw.name)) return fail("deviceDirectoryInvalid");
  const lastUsed = raw.lastUsed ?? 0;
  if (!Number.isSafeInteger(lastUsed) || lastUsed < 0) return fail("deviceDirectoryInvalid");
  // Explicit fields ensure private keys, tokens, pairing codes, drafts and
  // operation arguments can never hitchhike on a directory export.
  return { id, endpoint, key: raw.key, name: raw.name, lastUsed };
}

function directory(raw) {
  if (!raw || raw.v !== 1 || !Array.isArray(raw.entries)) return fail("deviceDirectoryInvalid");
  if (raw.entries.length > MAX_DEVICES) return fail("deviceDirectoryFull");
  const entries = raw.entries.map(entry), ids = new Set(), endpoints = new Set();
  for (const e of entries) {
    if (ids.has(e.id) || endpoints.has(e.endpoint)) return fail("deviceDirectoryInvalid");
    ids.add(e.id);
    endpoints.add(e.endpoint);
  }
  return entries;
}

export function encodeDirectory(entries) {
  const data = b64url(encoder.encode(JSON.stringify({ v: 1, entries: directory({ v: 1, entries }) })));
  if (data.length > MAX_HANDOFF) return fail("deviceDirectoryTooLarge");
  return data;
}

export function decodeDirectory(data) {
  if (typeof data !== "string" || data.length > MAX_HANDOFF) return fail("deviceDirectoryTooLarge");
  if (!/^[A-Za-z0-9_-]+$/.test(data)) return fail("deviceDirectoryInvalid");
  let raw;
  try { raw = JSON.parse(decoder.decode(unb64url(data))); } catch { return fail("deviceDirectoryInvalid"); }
  return directory(raw);
}

function mergeEntries(current, incoming, replaceAddress = false) {
  const result = current.map(entry);
  for (const next of incoming.map(entry)) {
    if (result.some(e => e.endpoint === next.endpoint && e.key !== next.key)) return fail("deviceIdentityChanged");
    const index = result.findIndex(e => e.id === next.id);
    if (index < 0) result.push(next);
    else if (replaceAddress) result[index] = next;
    // Metadata from another origin cannot change a saved address/name.
  }
  encodeDirectory(result); // checks count and encoded size before any mutation
  return result;
}

function fragments(hash) {
  if (typeof hash !== "string" || hash.length > MAX_HANDOFF + 1) return fail("deviceDirectoryTooLarge");
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  for (const name of ["k", "c", "d", "e"]) if (params.getAll(name).length > 1) return fail("deviceDirectoryInvalid");
  const key = params.get("k"), code = params.get("c"), rawEndpoint = params.get("e");
  if (key !== null) deviceIdentity(key);
  if (code !== null && (!key || !/^\d{6}$/.test(code))) return fail("devicePairingLink");
  const endpoint = rawEndpoint !== null ? deviceEndpoint(rawEndpoint) : null;
  return { params, key, code, endpoint };
}

export function pairingLink(raw) {
  if (typeof raw !== "string" || raw.length > MAX_HANDOFF + 2048) return fail("devicePairingLink");
  const split = raw.trim().indexOf("#");
  if (split < 0) return fail("devicePairingLink");
  const baseEndpoint = deviceEndpoint(raw.trim().slice(0, split));
  const { key, code, endpoint } = fragments(raw.trim().slice(split));
  if (!key || !code) return fail("devicePairingLink");
  const targetEndpoint = endpoint || baseEndpoint;
  return { target: entry({ endpoint: targetEndpoint, key, name: new URL(targetEndpoint).host }), code };
}

export class DeviceDirectory {
  constructor(storage, origin) {
    this.storage = storage;
    this.origin = deviceEndpoint(origin);
    this.entries = [];
    this.activeId = null;
    let saved, active;
    try {
      saved = storage.getItem(DIRECTORY_KEY);
      active = storage.getItem(ACTIVE_DEVICE_KEY);
    } catch { return fail("deviceStorage"); }
    if (saved) {
      if (encoder.encode(saved).length > MAX_HANDOFF) return fail("deviceDirectoryTooLarge");
      let raw;
      try { raw = JSON.parse(saved); } catch { return fail("deviceDirectoryInvalid"); }
      this.entries = directory(raw);
      encodeDirectory(this.entries);
    }
    if (active && this.entries.some(e => e.id === active)) this.activeId = active;
  }

  save(entries) {
    encodeDirectory(entries);
    const value = JSON.stringify({ v: 1, entries });
    try { this.storage.setItem(DIRECTORY_KEY, value); } catch { return fail("deviceStorage"); }
    this.entries = entries;
  }

  setActive(id) {
    this.activeId = id || null;
    try {
      if (this.activeId) this.storage.setItem(ACTIVE_DEVICE_KEY, this.activeId);
      else this.storage.removeItem?.(ACTIVE_DEVICE_KEY);
    } catch { return fail("deviceStorage"); }
  }

  current(preferredKey = null) {
    if (this.activeId) {
      const byActive = this.entries.find(e => e.id === this.activeId);
      if (byActive) return byActive;
    }
    if (preferredKey) {
      const byKey = this.entries.find(e => e.key === preferredKey);
      if (byKey) return byKey;
    }
    const byOrigin = this.entries.find(e => e.endpoint === this.origin);
    if (byOrigin) return byOrigin;
    if (!this.entries.length) return null;
    return [...this.entries].sort((a, b) => (b.lastUsed || 0) - (a.lastUsed || 0))[0];
  }

  receive(hash) {
    const { params, key, code, endpoint } = fragments(hash);
    const incoming = params.has("d") ? decodeDirectory(params.get("d")) : [];
    const merged = mergeEntries(this.entries, incoming);
    const hostId = params.get("h");
    let saved = endpoint
      ? merged.find(e => e.endpoint === endpoint)
      : (!hostId ? merged.find(e => e.endpoint === this.origin) : null);
    if (!saved && key && !endpoint) saved = merged.find(e => e.key === key);
    if (!saved && hostId) saved = merged.find(e => e.id === hostId);
    if (key && endpoint && saved && saved.endpoint === endpoint && saved.key !== key) return fail("deviceIdentityChanged");
    if (key && !endpoint && saved && saved.endpoint === this.origin && saved.key !== key) return fail("deviceIdentityChanged");
    if (incoming.length) this.save(merged);
    if (saved && (key || endpoint || hostId)) this.setActive(saved.id);
    return {
      key: key || saved?.key || null,
      code,
      endpoint: endpoint || saved?.endpoint || this.origin,
    };
  }

  confirm(key, name, endpoint = this.origin) {
    const targetEndpoint = deviceEndpoint(endpoint || this.origin);
    const target = entry({ key, endpoint: targetEndpoint, name: (name || new URL(targetEndpoint).host).slice(0, 128), lastUsed: Date.now() });
    this.save(mergeEntries(this.entries, [target], true));
    this.setActive(target.id);
    return target;
  }

  navigation(target, code = null) {
    const next = entry(target);
    if (code !== null && !/^\d{6}$/.test(code)) return fail("devicePairingLink");
    const entries = mergeEntries(this.entries, [next], true);
    const params = new URLSearchParams({ k: next.key, d: encodeDirectory(entries) });
    if (code !== null) params.set("c", code);
    if (params.toString().length > MAX_HANDOFF) return fail("deviceDirectoryTooLarge");
    // Store the return choices before leaving; no authority is persisted.
    this.save(entries);
    return next.endpoint + "/#" + params.toString();
  }

  forget(id) {
    this.save(this.entries.filter(e => e.id !== id));
  }
}
