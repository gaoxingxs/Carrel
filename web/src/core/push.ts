import { sha256 } from "@noble/hashes/sha2.js";
import { b64url, unb64url } from "./noise";
import type { WelcomeMessage } from "./types";

const textEncoder = new TextEncoder();

export interface PushEnv {
  secure: boolean;
  navigator: Navigator;
  Notification?: typeof Notification;
  PushManager?: typeof PushManager;
  matchMedia?: (q: string) => MediaQueryList;
  origin: string;
}

export interface PushResultInfo {
  sequence?: string;
  state: string;
  code?: string;
}

export interface PushServerState {
  t: "push-state";
  serverEpoch?: string;
  requestId?: string;
  revision: string;
  enabled: boolean;
  digest?: string;
  code?: string;
  result?: PushResultInfo;
}

export interface PushSnapshot {
  enabled: boolean;
  status: string;
  result?: PushResultInfo;
  canEnable: boolean;
  canDisable: boolean;
  canTest: boolean;
  busy: boolean;
}

export const PUSH_MESSAGES: Record<string, string> = {
  pushHTTPS: "通知需要可信的 HTTPS 地址，请通过 HTTPS 访问 Carrel。",
  pushUnsupported: "当前浏览器不支持 Web Push 通知。",
  pushOffline: "连接 Carrel 后可核对通知设置。",
  pushLegacy: "请升级这台电脑上的 Carrel，以管理和核对通知。",
  pushPreparing: "正在准备通知…",
  pushPending: "正在确认…",
  pushUnknown: "状态尚未确认，请重连或重试以核对。",
  pushRepair: "浏览器与 Carrel 的通知设置不一致，请开启或关闭提醒以修复。",
  pushInitFailed: "通知初始化失败，请在当前 HTTPS 地址重试。",
  pushSubscribeFailed: "无法创建通知订阅，请检查通知权限后重试。",
  pushUnsubscribeFailed: "Carrel 已停止发送，请重试以清除浏览器订阅。",
  pushFailed: "通知请求失败，请重试核对当前状态。",
  pushResult_pending: "正在等待推送服务…",
  pushResult_accepted: "推送服务已接收，请以手机实际显示的通知为准。",
  pushResult_failed: "这条通知未被推送服务接收。",
  pushResult_unknown: "发送结果未知，请先查看手机再决定是否重新测试。",
  pushError_conflict: "设置已在其他页面变更，请核对后重试。",
  pushError_save_failed: "Carrel 未能保存通知设置。",
  pushError_rate_limited: "请求过于频繁，请稍后再试。",
  pushError_test_capacity: "测试请求已达到上限，请稍后再试。",
  pushError_not_subscribed: "请先开启通知。",
  pushError_subscription_gone: "通知订阅已过期，请重新开启。",
  pushError_authentication_failed: "推送服务未通过身份验证。",
  pushError_service_rejected: "推送服务拒绝了请求。",
  pushError_network_unknown: "未能可靠连接推送服务。",
  pushError_queue_full: "通知队列已满。",
  pushError_expired: "通知等待发送时已过期。",
  pushError_payload_too_large: "通知内容过大。",
  pushError_superseded: "这条通知已由较新的事件替代。",
  pushError_viewing: "此设备正在查看对应会话。",
  alertsOn: "推送提醒已开启。",
  alertsOff: "推送提醒已关闭。",
  alertsDenied: "浏览器设置中已禁止这个网站的通知。",
  homeScreen: "iOS 16.4 或以上：分享 → 添加到主屏幕，再从主屏幕图标打开 Carrel，即可开启通知。",
};

export function pushEnvironment(env: PushEnv): string {
  if (!env.secure) return "pushHTTPS";
  const nav = env.navigator as Navigator & { standalone?: boolean };
  const ios =
    /iPhone|iPad|iPod/.test(nav.userAgent || "") ||
    (/Mac/.test(nav.platform || "") && nav.maxTouchPoints > 1);
  if (ios && !(nav.standalone || env.matchMedia?.("(display-mode: standalone)").matches)) {
    return "homeScreen";
  }
  if (!nav.serviceWorker || !env.PushManager || !env.Notification) return "pushUnsupported";
  return "";
}

function subscriptionData(sub: PushSubscription, origin: string) {
  const json = sub.toJSON();
  return {
    endpoint: json.endpoint || "",
    p256dh: (json.keys?.p256dh || "").replace(/=+$/, ""),
    auth: (json.keys?.auth || "").replace(/=+$/, ""),
    subject: origin,
  };
}

export function subscriptionDigest(sub: PushSubscription | null, vapid: string, origin: string): string {
  if (!sub) return "";
  const s = subscriptionData(sub, origin);
  return b64url(sha256(textEncoder.encode(JSON.stringify([s.endpoint, s.p256dh, s.auth, vapid]))));
}

export class PhonePush {
  private env: PushEnv;
  private send: (msg: Record<string, unknown>) => boolean;
  private changed: (snapshot: PushSnapshot) => void;
  private storage: Pick<Storage, "getItem" | "setItem" | "removeItem"> | null;
  private storageKey: string;
  private timeout: number;

  private generation = 0;
  private sequence = 0;
  private requests = new Map<string, { kind: string; generation: number; timer: number }>();
  private online = false;
  private supported = false;
  private epoch = "";
  private server: PushServerState | null = null;
  private current: PushSubscription | null = null;
  private reg: ServiceWorkerRegistration | null = null;
  private error = "";
  private busy = false;
  private vapid = "";
  private intent: { enabled: boolean } | null = null;
  private preparing = false;
  private initFailed = false;
  private localChecked = false;
  private unsubscribing = false;

  constructor(opts: {
    env: PushEnv;
    send: (msg: Record<string, unknown>) => boolean;
    changed: (snapshot: PushSnapshot) => void;
    storage?: Pick<Storage, "getItem" | "setItem" | "removeItem"> | null;
    storageKey?: string;
    timeout?: number;
  }) {
    this.env = opts.env;
    this.send = opts.send;
    this.changed = opts.changed;
    this.storage = opts.storage ?? null;
    this.storageKey = opts.storageKey || "carrel.push";
    this.timeout = opts.timeout ?? 15000;
    try {
      this.intent = JSON.parse(this.storage?.getItem(this.storageKey) || "null");
    } catch {
      this.intent = null;
    }
  }

  private notify() {
    this.changed(this.state());
  }

  state(): PushSnapshot {
    const permission = this.env.Notification?.permission || "default";
    const envErr = pushEnvironment(this.env);
    const enabled =
      !envErr &&
      this.online &&
      permission === "granted" &&
      !!this.current &&
      !!this.server?.enabled &&
      this.digest() === this.server.digest;
    let status = envErr;
    if (!status && permission === "denied") status = "alertsDenied";
    if (!status && (this.initFailed || this.error === "pushInitFailed")) status = "pushInitFailed";
    if (!status && !this.online) status = "pushOffline";
    if (!status && !this.supported) status = "pushLegacy";
    if (!status && (!this.reg || this.preparing)) status = "pushPreparing";
    if (!status && this.busy) status = "pushPending";
    if (!status && this.error) status = this.error;
    if (!status && !this.server) status = "pushUnknown";
    if (!status && this.intent) status = "pushUnknown";
    if (!status) status = enabled ? "alertsOn" : this.current || this.server?.enabled ? "pushRepair" : "alertsOff";
    const ready = !envErr && !!this.reg && this.online && this.supported && !!this.server && !this.busy;
    return {
      enabled,
      status,
      result: this.server?.result,
      canEnable: ready && permission !== "denied",
      canDisable: ready && !!(this.current || this.server?.enabled || this.intent),
      canTest: ready && enabled && !this.intent,
      busy: this.busy,
    };
  }

  private digest(): string {
    return subscriptionDigest(this.current, this.vapid, this.env.origin);
  }

  private remember(value: { enabled: boolean } | null) {
    this.intent = value;
    try {
      if (value) this.storage?.setItem(this.storageKey, JSON.stringify(value));
      else this.storage?.removeItem(this.storageKey);
    } catch {
      // server query remains authoritative
    }
  }

  async prepare(): Promise<void> {
    if (pushEnvironment(this.env) || this.preparing) {
      this.notify();
      return;
    }
    this.preparing = true;
    this.initFailed = false;
    this.error = "";
    this.notify();
    let timer: number | undefined;
    try {
      this.reg = await Promise.race([
        (async () => {
          await this.env.navigator.serviceWorker.register("sw.js");
          return await this.env.navigator.serviceWorker.ready;
        })(),
        new Promise<never>((_, reject) => {
          timer = window.setTimeout(() => reject(new Error("pushInitFailed")), this.timeout);
        }),
      ]);
      await this.refreshLocal();
    } catch {
      this.initFailed = true;
    } finally {
      if (timer !== undefined) window.clearTimeout(timer);
      this.preparing = false;
      this.notify();
    }
  }

  async refreshLocal(): Promise<void> {
    if (!this.reg) return;
    const generation = this.generation;
    const sub = await this.reg.pushManager.getSubscription();
    if (generation !== this.generation) return;
    this.current = sub;
    this.localChecked = true;
    this.reconcileLocal();
    this.notify();
  }

  connect(welcome: WelcomeMessage): void {
    this.disconnect();
    this.online = true;
    this.supported = (welcome.capabilities || []).includes("push-status-v1");
    this.epoch = welcome.serverEpoch || "";
    this.vapid = welcome.vapid || "";
    this.error = "";
    this.server = null;
    this.localChecked = false;
    if (this.supported) this.query();
    this.refreshLocal().catch(() => {
      this.error = "pushInitFailed";
      this.notify();
    });
    this.notify();
  }

  disconnect(): void {
    this.generation++;
    this.online = false;
    this.busy = false;
    for (const r of this.requests.values()) window.clearTimeout(r.timer);
    this.requests.clear();
    this.notify();
  }

  private request(t: string, data: Record<string, unknown> = {}, kind = "query"): string | false {
    if (!this.online || !this.supported) return false;
    if (kind === "query" && Array.from(this.requests.values()).some((r) => r.kind === kind)) return false;
    const id = `${this.generation}-${++this.sequence}-${Date.now()}`;
    const timer = window.setTimeout(() => {
      this.requests.delete(id);
      this.busy = false;
      this.error = "pushUnknown";
      this.notify();
    }, this.timeout);
    this.requests.set(id, { kind, generation: this.generation, timer });
    if (!this.send({ t, requestId: id, ...data })) {
      window.clearTimeout(timer);
      this.requests.delete(id);
      this.error = "pushOffline";
      this.busy = false;
      this.notify();
      return false;
    }
    return id;
  }

  query() {
    return this.request("push-status");
  }

  async refresh(): Promise<void> {
    if (!this.reg && !this.preparing) await this.prepare();
    await this.refreshLocal();
    if (this.online && this.supported) this.query();
    this.notify();
  }

  receive(msg: Record<string, unknown>): boolean {
    if (msg.t !== "push-state") return false;
    let m = msg as unknown as PushServerState;
    if (!this.online || (m.serverEpoch || "") !== this.epoch) return true;
    const req = m.requestId ? this.requests.get(m.requestId) : null;
    if (m.requestId && !req) return true;
    if (req && m.requestId) {
      window.clearTimeout(req.timer);
      this.requests.delete(m.requestId);
    }
    if (this.server && BigInt(m.revision || "0") < BigInt(this.server.revision || "0")) return true;
    const last = this.server?.result;
    if (
      last &&
      m.result &&
      BigInt(m.result.sequence || "0") < BigInt(last.sequence || "0") &&
      m.revision === this.server?.revision
    ) {
      m = { ...m, result: last };
    }
    this.server = m;
    if (req?.kind === "enable" || req?.kind === "disable" || req?.kind === "test") this.busy = false;
    this.error = m.code ? "pushError_" + m.code : "";
    if (this.intent?.enabled === true && !m.code && this.current && m.enabled && this.digest() === m.digest) {
      this.remember(null);
    }
    if (this.intent?.enabled === false && !m.code && !m.enabled) {
      void this.finishDisable();
    }
    this.reconcileLocal();
    this.notify();
    return true;
  }

  private reconcileLocal() {
    if (
      !this.intent &&
      this.localChecked &&
      this.server?.enabled &&
      !this.busy &&
      (!this.current || this.env.Notification?.permission === "denied")
    ) {
      this.disable();
    }
  }

  enable(): void {
    if (!this.state().canEnable || !this.reg || !this.server) return;
    this.busy = true;
    this.error = "";
    this.remember({ enabled: true });
    const generation = this.generation;
    let promise: Promise<PushSubscription | null>;
    try {
      const expired =
        this.server.code === "subscription_gone" || this.server.result?.code === "subscription_gone";
      const appKey = this.current?.options?.applicationServerKey;
      const matches = !expired && !!appKey && b64url(new Uint8Array(appKey)) === this.vapid;
      if (this.current && matches && this.env.Notification?.permission === "granted") {
        promise = Promise.resolve(this.current);
      } else if (this.current) {
        promise = this.current.unsubscribe().then(() => {
          if (generation === this.generation) {
            this.current = null;
            this.busy = false;
            this.remember(null);
            this.error = "pushRepair";
            this.notify();
          }
          return null;
        });
      } else {
        const keyBytes = unb64url(this.vapid);
        const keyBuf = new Uint8Array(keyBytes.length);
        keyBuf.set(keyBytes);
        promise = this.reg.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: keyBuf,
        });
      }
    } catch (err) {
      promise = Promise.reject(err);
    }
    this.notify();
    Promise.resolve(promise)
      .then((sub) => {
        if (generation !== this.generation || !sub || !this.server) return;
        this.current = sub;
        this.request(
          "push",
          { pushRevision: this.server.revision, sub: subscriptionData(sub, this.env.origin) },
          "enable"
        );
        this.notify();
      })
      .catch(() => {
        if (generation !== this.generation) return;
        this.busy = false;
        this.error =
          this.env.Notification?.permission === "denied" ? "alertsDenied" : "pushSubscribeFailed";
        this.remember(null);
        this.notify();
      });
  }

  disable(): void {
    if (!this.state().canDisable || !this.server) return;
    this.busy = true;
    this.error = "";
    this.remember({ enabled: false });
    this.request("push", { pushRevision: this.server.revision, sub: null }, "disable");
    this.notify();
  }

  private async finishDisable(): Promise<void> {
    if (this.unsubscribing) return;
    this.unsubscribing = true;
    this.busy = true;
    const generation = this.generation;
    try {
      if (this.current) await this.current.unsubscribe();
      if (generation !== this.generation) return;
      this.current = (await this.reg?.pushManager.getSubscription()) || null;
      if (generation !== this.generation) return;
      if (this.current) throw new Error("still subscribed");
      this.remember(null);
      this.error = "";
    } catch {
      if (generation === this.generation) this.error = "pushUnsubscribeFailed";
    } finally {
      this.unsubscribing = false;
      if (generation === this.generation) {
        this.busy = false;
        this.notify();
      }
    }
  }

  test(): void {
    if (!this.state().canTest || !this.server) return;
    this.busy = true;
    this.error = "";
    this.request("push-test", { pushRevision: this.server.revision }, "test");
    this.notify();
  }
}
