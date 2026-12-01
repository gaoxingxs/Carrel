// Negotiated directory and recoverable lifecycle operations for the current
// target only. This controller never replays a saved operation.
import { sha256 } from "./crypto.js";
import { textEncoder, randomHex } from "./dom.js";
const hex = b => [...b].map(x => x.toString(16).padStart(2, "0")).join("");
export function operationDigest(op) {
  // Match Go's struct order and JSON HTML escaping, independent of object order.
  const ordered = {};
  for (const key of ["action", "sessionId", "runId", "project", "checkout", "agent"]) {
    if (key === "action" || op[key]) ordered[key] = op[key];
  }
  const json = JSON.stringify(ordered).replace(/[<>&\u2028\u2029]/g, c => "\\u" + c.charCodeAt(0).toString(16).padStart(4, "0"));
  return hex(sha256(textEncoder.encode(json)));
}
function token() { return randomHex(16); }

// Each session appears once, including orphaned or cyclic parent metadata.
export function sessionTree(entries) {
  const byID = new Map(entries.map(e => [e.id, e])), children = new Map(), rows = [], seen = new Set();
  for (const e of entries) {
    const parent = e.parent !== e.id && byID.has(e.parent) ? e.parent : "";
    if (!children.has(parent)) children.set(parent, []);
    children.get(parent).push(e);
  }
  const walk = roots => {
    const stack = roots.map(entry => ({ entry, depth: 0 })).reverse();
    while (stack.length) {
      const row = stack.pop();
      if (seen.has(row.entry.id)) continue;
      seen.add(row.entry.id); rows.push(row);
      for (const entry of (children.get(row.entry.id) || []).toReversed()) stack.push({ entry, depth: row.depth + 1 });
    }
  };
  walk(children.get("") || []);
  walk(entries.filter(e => !seen.has(e.id)));
  return rows;
}

export class SessionClient {
  constructor({ state, send, changed, error, preview }) {
    Object.assign(this, { state, send, changed, error, preview });
    this.entries = [];
    this.pending = state?.read("operation") || null;
    if (this.pending && (!Number.isSafeInteger(this.pending.sequence) || this.pending.sequence < 1 || this.pending.digest !== operationDigest(this.pending.operation || {}) || typeof this.pending.serverEpoch !== "string" || !/^[a-f0-9]{64}$/.test(this.pending.hostId))) throw new Error("deviceStateFailed");
    if (this.pending) this.pending.state = "unknown";
    this.online = false;
    this.capabilities = [];
  }
  connect(w) {
    this.hostId = w.hostId;
    this.epoch = w.serverEpoch;
    this.role = w.role || "";
    this.capabilities = w.capabilities || [];
    this.online = true;
    this.revision = 0;
    this.ready = false;
    this.waterReady = false;
    this.highWater = 0;
    this.nextDirectory = this.nextReceipt = this.nextWater = 0;
    this.page = this.stop = null;
    this.tick();
  }
  disconnect() { this.online = false; this.page = this.stop = null; this.changed(); }
  supports(c) { return this.capabilities.includes(c); }
  canOperate() { return this.online && this.role === "" && this.supports("operations/1") && this.waterReady && !this.pending; }
  request(r) { return this.online && this.send({ ...r, hostId: this.hostId, serverEpoch: this.epoch }); }
  sendDetail(r) {
    if (!this.online) return false;
    const entry = this.entries.find(e => e.kind === "session" && e.id === r.id);
    if (r.t === "open" && this.supports("push-status-v1")) return this.request({ ...r, runId: r.runId ?? entry?.runId });
    const terminal = ["input", "paste", "term", "resize", "unterm", "answer", "prompt"].includes(r.t);
    const capability = terminal ? "terminal-stream/1" : r.t === "submit" ? "chat-stream/1" : null;
    if (capability && this.supports(capability)) {
      // Preserve the view's run, including an explicitly missing run. A
      // delayed request must never be redirected into a replacement process.
      return this.request({ ...r, runId: r.runId ?? entry?.runId });
    }
    if (terminal && entry?.terminalId) return this.send({ ...r, id: entry.terminalId });
    return this.send(r);
  }
  tick() {
    if (!this.online) return;
    const now = Date.now();
    if (this.stop && now > this.stop.deadline) { this.stop = null; this.error("deviceNoResponse"); this.changed(); }
    if (this.supports("directory/1") && (!this.page && now >= this.nextDirectory || this.page && now > this.page.deadline)) {
      if (this.page) this.revision = 0;
      this.page = { token: token(), entries: [], bytes: 0, cursors: new Set(), deadline: now + 10000 };
      this.request({ t: "directory", token: this.page.token, since: this.revision });
    }
    if (!this.supports("operations/1")) return;
    if (!this.waterReady && now >= this.nextWater) { this.request({ t: "receipt", sequence: 0 }); this.nextWater = now + 2000; }
    const p = this.pending;
    if (p && ["sending", "accepted", "executing", "unknown"].includes(p.state) && now >= this.nextReceipt) {
      if (p.hostId !== this.hostId || p.serverEpoch !== this.epoch) {
        p.state = "unknown"; p.error = "server_epoch_changed";
      } else this.request({ t: "receipt", sequence: p.sequence });
      this.nextReceipt = now + 2000;
      this.changed();
    }
  }
  receive(m) {
    if (m.hostId !== this.hostId || m.serverEpoch !== this.epoch) return false;
    if (m.t === "directory") {
      const p = this.page;
      if (!p || m.token !== p.token) return true;
      if (m.error) { this.page = null; this.revision = 0; this.nextDirectory = Date.now() + 2000; if (m.error !== "directory_changed") this.error(m.error); return true; }
      p.bytes += JSON.stringify(m).length;
      if (!Array.isArray(m.entries) || p.bytes > 16 << 20 || p.entries.length + m.entries.length > 50000 || p.cursors.has(m.next || "") || p.revision != null && (p.revision !== m.revision || p.reset !== m.reset)) {
        this.error("deviceDirectoryInvalid"); this.page = null; this.nextDirectory = Date.now() + 10000; return true;
      }
      p.revision = m.revision; p.reset = m.reset; p.entries.push(...m.entries); p.cursors.add(m.next || "");
      if (m.next) { this.request({ t: "directory", token: p.token, since: this.revision, revision: p.revision, cursor: m.next }); return true; }
      const wasReady = this.ready;
      const nextBindings = m.bindings || [];
      const hasChanges = !wasReady || p.reset || p.entries.length > 0 || (m.removed && m.removed.length > 0) ||
        JSON.stringify(this.bindings) !== JSON.stringify(nextBindings);
      if (hasChanges) {
        const key = e => e.kind + ":" + e.id;
        const entries = new Map((p.reset ? [] : this.entries).map(e => [key(e), e]));
        for (const e of m.removed || []) entries.delete(key(e));
        for (const e of p.entries) entries.set(key(e), e);
        this.entries = [...entries.values()];
        this.bindings = nextBindings;
      }
      this.ready = true; this.revision = m.revision; this.page = null; this.nextDirectory = Date.now() + 2000;
      if (hasChanges) this.changed();
      return true;
    }
    if (m.t === "operation") {
      if (!Number.isSafeInteger(m.highWater) || m.highWater < 0) return true;
      this.highWater = Math.max(this.highWater, m.highWater);
      if (m.state === "watermark" && !m.sequence) { this.waterReady = true; this.changed(); return true; }
      const p = this.pending;
      if (!p || p.sequence !== m.sequence || p.serverEpoch !== m.serverEpoch) return true;
      if (m.digest && m.digest !== p.digest) { p.state = "failed"; p.error = "sequence_conflict"; }
      else if (["accepted", "executing", "succeeded", "failed", "unknown"].includes(m.state)) {
        p.state = m.state; p.error = m.error; p.sessionId = m.sessionId; p.runId = m.runId;
      }
      this.changed(); return true;
    }
    if (m.t === "stop-preview") {
      const p = this.stop;
      if (!p || m.token !== p.token || m.id !== p.id || m.runId !== p.runId || !Array.isArray(m.scope) && !m.error) return true;
      this.stop = null;
      if (m.error) this.error(m.error);
      else if (this.canOperate()) this.preview(p, m.scope);
      this.changed(); return true;
    }
    return false;
  }
  submit(operation) {
    if (!this.canOperate() || this.highWater >= Number.MAX_SAFE_INTEGER) return false;
    const p = { hostId: this.hostId, serverEpoch: this.epoch, sequence: this.highWater + 1, operation, digest: operationDigest(operation), state: "sending" };
    if (!this.state) { this.error("deviceStateFailed"); return false; }
    try { this.state.write("operation", p); }
    catch { this.error("deviceStateFailed"); return false; }
    this.pending = p;
    this.highWater = p.sequence;
    if (!this.request({ t: "operate", ...p })) p.state = "unknown";
    this.nextReceipt = Date.now() + 2000;
    this.changed(); return true;
  }
  review() {
    if (!this.pending || !["succeeded", "failed", "unknown"].includes(this.pending.state)) return;
    try { this.state.write("operation", null); }
    catch { this.error("deviceStateFailed"); return; }
    this.pending = null; this.waterReady = false; this.nextWater = 0; this.tick(); this.changed();
  }
  previewStop(entry) {
    if (!this.canOperate() || this.stop || entry.state !== "running" || !entry.runId) return;
    this.stop = { id: entry.id, name: entry.name, runId: entry.runId, token: token(), epoch: this.epoch, deadline: Date.now() + 10000 };
    if (!this.request({ t: "stop-preview", ...this.stop })) this.stop = null;
    this.changed();
  }
}
