import { b64url, unb64url } from "./noise.js";
import { sha256 } from "./crypto.js";
import { textEncoder } from "./dom.js";

export function pushEnvironment(env) {
  if (!env.secure) return "pushHTTPS";
  const nav = env.navigator;
  const ios = /iPhone|iPad|iPod/.test(nav.userAgent || "") || /Mac/.test(nav.platform || "") && nav.maxTouchPoints > 1;
  if (ios && !(nav.standalone || env.matchMedia?.("(display-mode: standalone)").matches)) return "homeScreen";
  if (!nav.serviceWorker || !env.PushManager || !env.Notification) return "pushUnsupported";
  return "";
}

function subscriptionData(sub, origin) {
  const json = sub.toJSON();
  return { endpoint: json.endpoint, p256dh: json.keys.p256dh.replace(/=+$/, ""), auth: json.keys.auth.replace(/=+$/, ""), subject: origin };
}

export function subscriptionDigest(sub, vapid, origin) {
  if (!sub) return "";
  const s = subscriptionData(sub, origin);
  return b64url(sha256(textEncoder.encode(JSON.stringify([s.endpoint, s.p256dh, s.auth, vapid]))));
}

// The server's subscription, browser permission, and local subscription are
// independent facts. Only their agreement makes the bell appear enabled.
export class PhonePush {
  constructor({ env, send, changed, storage = null, storageKey = "carrel.push", timeout = 15000 }) {
    this.env = env; this.send = send; this.changed = changed; this.storage = storage; this.storageKey = storageKey; this.timeout = timeout;
    this.generation = 0; this.sequence = 0; this.requests = new Map(); this.online = false; this.supported = false;
    this.server = null; this.current = null; this.reg = null; this.error = ""; this.busy = false; this.vapid = "";
    try { this.intent = JSON.parse(storage?.getItem(storageKey) || "null"); } catch { this.intent = null; }
    this.preparing = false; this.initFailed = false;
  }
  notify() { this.changed(this.state()); }
  state() {
    const permission = this.env.Notification?.permission || "default";
    const enabled = !pushEnvironment(this.env) && this.online && permission === "granted" && !!this.current && !!this.server?.enabled && this.digest() === this.server.digest;
    let status = pushEnvironment(this.env);
    if (!status && permission === "denied") status = "alertsDenied";
    if (!status && (this.initFailed || this.error === "pushInitFailed")) status = "pushInitFailed";
    if (!status && !this.online) status = "pushOffline";
    if (!status && !this.supported) status = "pushLegacy";
    if (!status && (!this.reg || this.preparing)) status = "pushPreparing";
    if (!status && this.busy) status = "pushPending";
    if (!status && this.error) status = this.error;
    if (!status && !this.server) status = "pushUnknown";
    if (!status && this.intent) status = "pushUnknown";
    if (!status) status = enabled ? "alertsOn" : (this.current || this.server?.enabled) ? "pushRepair" : "alertsOff";
    const ready = !pushEnvironment(this.env) && !!this.reg && this.online && this.supported && !!this.server && !this.busy;
    return { enabled, status, result: this.server?.result, canEnable: ready && permission !== "denied", canDisable: ready && !!(this.current || this.server?.enabled || this.intent), canTest: ready && enabled && !this.intent, busy: this.busy };
  }
  digest() { return subscriptionDigest(this.current, this.vapid, this.env.origin); }
  remember(value) {
    this.intent = value;
    try { if (value) this.storage?.setItem(this.storageKey, JSON.stringify(value)); else this.storage?.removeItem(this.storageKey); } catch { /* server query remains authoritative */ }
  }
  async prepare() {
    if (pushEnvironment(this.env) || this.preparing) { this.notify(); return; }
    this.preparing = true; this.initFailed = false; this.error = ""; this.notify();
    let timer;
    try {
      this.reg = await Promise.race([
        (async () => { await this.env.navigator.serviceWorker.register("sw.js"); return await this.env.navigator.serviceWorker.ready; })(),
        new Promise((_, reject) => { timer = setTimeout(() => reject(new Error("pushInitFailed")), this.timeout); }),
      ]);
      await this.refreshLocal();
    } catch { this.initFailed = true; }
    finally { clearTimeout(timer); this.preparing = false; this.notify(); }
  }
  async refreshLocal() {
    if (!this.reg) return;
    const generation = this.generation;
    const sub = await this.reg.pushManager.getSubscription();
    if (generation !== this.generation) return;
    this.current = sub;
    this.localChecked = true;
    this.reconcileLocal();
    this.notify();
  }
  connect(welcome) {
    this.disconnect();
    this.online = true; this.supported = (welcome.capabilities || []).includes("push-status-v1");
    this.epoch = welcome.serverEpoch; this.vapid = welcome.vapid || "";
    this.error = ""; this.server = null;
    this.localChecked = false;
    if (this.supported) this.query();
    this.refreshLocal().catch(() => { this.error = "pushInitFailed"; this.notify(); });
    this.notify();
  }
  disconnect() {
    this.generation++; this.online = false; this.busy = false;
    for (const r of this.requests.values()) clearTimeout(r.timer);
    this.requests.clear(); this.notify();
  }
  request(t, data = {}, kind = "query") {
    if (!this.online || !this.supported) return false;
    if (kind === "query" && [...this.requests.values()].some(r => r.kind === kind)) return false;
    const id = `${this.generation}-${++this.sequence}-${Date.now()}`;
    const r = { kind, generation: this.generation };
    r.timer = setTimeout(() => {
      this.requests.delete(id); this.busy = false; this.error = "pushUnknown"; this.notify();
    }, this.timeout);
    this.requests.set(id, r);
    if (this.send({ t, requestId: id, ...data }) === false) {
      clearTimeout(r.timer); this.requests.delete(id); this.error = "pushOffline"; this.busy = false; this.notify(); return false;
    }
    return id;
  }
  query() { return this.request("push-status"); }
  async refresh() {
    if (!this.reg && !this.preparing) await this.prepare();
    await this.refreshLocal();
    if (this.online && this.supported) this.query();
    this.notify();
  }
  receive(m) {
    if (m.t !== "push-state") return false;
    if (!this.online || m.serverEpoch !== this.epoch) return true;
    const req = m.requestId ? this.requests.get(m.requestId) : null;
    if (m.requestId && !req) return true;
    if (req) { clearTimeout(req.timer); this.requests.delete(m.requestId); }
    if (this.server && BigInt(m.revision) < BigInt(this.server.revision)) return true;
    const last = this.server?.result;
    if (last && m.result && BigInt(m.result.sequence || "0") < BigInt(last.sequence || "0") && m.revision === this.server.revision) m = { ...m, result: last };
    this.server = m;
    if (req?.kind === "enable" || req?.kind === "disable" || req?.kind === "test") this.busy = false;
    this.error = m.code ? "pushError_" + m.code : "";
    if (this.intent?.enabled === true && !m.code && this.current && m.enabled && this.digest() === m.digest) this.remember(null);
    if (this.intent?.enabled === false && !m.code && !m.enabled) this.finishDisable();
    // Never rebuild a subscription on reconnect. A revoked local permission
    // only retires the now unusable server record.
    this.reconcileLocal();
    this.notify(); return true;
  }
  reconcileLocal() {
    if (!this.intent && this.localChecked && this.server?.enabled && !this.busy && (!this.current || this.env.Notification?.permission === "denied")) this.disable();
  }
  enable() {
    if (!this.state().canEnable) return;
    this.busy = true; this.error = ""; this.remember({ enabled: true });
    const generation = this.generation;
    let promise;
    try {
      const expired = this.server?.code === "subscription_gone" || this.server?.result?.code === "subscription_gone";
      const matches = !expired && this.current?.options?.applicationServerKey && b64url(new Uint8Array(this.current.options.applicationServerKey)) === this.vapid;
      if (this.current && matches && this.env.Notification.permission === "granted") promise = Promise.resolve(this.current);
      else if (this.current) {
        // Replacing a key needs cleanup first. Ask for a second explicit click
        // instead of subscribing after an await has consumed the user gesture.
        promise = this.current.unsubscribe().then(() => {
          if (generation === this.generation) { this.current = null; this.busy = false; this.remember(null); this.error = "pushRepair"; this.notify(); }
          return null;
        });
      }
      // subscribe asks permission directly in this click, after SW readiness.
      else promise = this.reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: unb64url(this.vapid) });
    } catch (error) { promise = Promise.reject(error); }
    this.notify();
    Promise.resolve(promise).then(sub => {
      if (generation !== this.generation) return;
      if (!sub) return;
      this.current = sub;
      this.request("push", { pushRevision: this.server.revision, sub: subscriptionData(sub, this.env.origin) }, "enable");
      this.notify();
    }).catch(() => {
      if (generation !== this.generation) return;
      this.busy = false; this.error = this.env.Notification.permission === "denied" ? "alertsDenied" : "pushSubscribeFailed";
      this.remember(null); this.notify();
    });
  }
  disable() {
    if (!this.state().canDisable) return;
    this.busy = true; this.error = ""; this.remember({ enabled: false });
    this.request("push", { pushRevision: this.server.revision, sub: null }, "disable"); this.notify();
  }
  async finishDisable() {
    if (this.unsubscribing) return;
    this.unsubscribing = true; this.busy = true;
    const generation = this.generation;
    try {
      if (this.current) await this.current.unsubscribe();
      if (generation !== this.generation) return;
      this.current = await this.reg?.pushManager.getSubscription() || null;
      if (generation !== this.generation) return;
      if (this.current) throw new Error("still subscribed");
      this.remember(null); this.error = "";
    } catch { if (generation === this.generation) this.error = "pushUnsubscribeFailed"; }
    finally { this.unsubscribing = false; if (generation === this.generation) { this.busy = false; this.notify(); } }
  }
  test() {
    if (!this.state().canTest) return;
    this.busy = true; this.error = "";
    this.request("push-test", { pushRevision: this.server.revision }, "test"); this.notify();
  }
}
