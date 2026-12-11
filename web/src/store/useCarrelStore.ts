import { create } from "zustand";
import { connectNoiseWS, type CarrelLink } from "../core/client";
import {
  deviceIdentity,
  isLoopbackHTTP,
  loadActiveDeviceId,
  loadDevices,
  parseFragmentString,
  parseInitialFragment,
  parsePairingLink,
  saveActiveDeviceId,
  saveDevices,
  type DeviceEntry,
  type ParsedFragment,
} from "../core/devices";
import { sha256Hex } from "../core/noise";
import { PhonePush, type PushSnapshot } from "../core/push";
import type {
  AgentPrompt,
  BoardAgent,
  ChatItem,
  ConnectionState,
  DirectoryEntry,
  FileContent,
  FileEntry,
  GitCommit,
  GitCommitDetail,
  GitStatusData,
} from "../core/types";

type TerminalListener = (chunk: string | Uint8Array) => void;

const textEncoder = new TextEncoder();

let activeLink: CarrelLink | null = null;
let connectAbort: AbortController | null = null;
let connectionGen = 0;
let reconnectTimer: number | null = null;
let pingTimer: number | null = null;
let directoryTimer: number | null = null;
let reqCounter = 0;
let bootstrapped = false;

let activeHostId = "";
let activeServerEpoch = "";
let opHighWater = 0;
let opWaterReady = false;
let activeTermSession = "";
let activeTermToken = "";
let activeTermRunId = "";

let dirRevision = 0;
let pushController: PhonePush | null = null;
let dirPage: {
  token: string;
  revision: number | null;
  reset: boolean;
  entries: DirectoryEntry[];
  cursors: Set<string>;
} | null = null;

const terminalListeners = new Map<string, Set<TerminalListener>>();
const pendingRpc = new Map<string, { resolve: (msg: Record<string, unknown>) => void; reject: (err: Error) => void }>();
const pendingOpBySeq = new Map<number, { sessionId: string; action: "stop" | "resume"; timer: number }>();
const askedPromptBySession = new Map<string, string>();

export function subscribeTerminal(sessionId: string, fn: TerminalListener): () => void {
  let set = terminalListeners.get(sessionId);
  if (!set) {
    set = new Set();
    terminalListeners.set(sessionId, set);
  }
  set.add(fn);
  return () => {
    set?.delete(fn);
    if (set && set.size === 0) terminalListeners.delete(sessionId);
  };
}

function nextToken(prefix: string): string {
  return `${prefix}-${Date.now().toString(36)}-${++reqCounter}`;
}

function decodeBase64Bytes(b64: string): Uint8Array {
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

function operationDigest(op: Record<string, unknown>): string {
  const ordered: Record<string, unknown> = {};
  for (const key of ["action", "sessionId", "runId", "project", "checkout", "agent", "prompt", "scope"]) {
    if (key === "action" || op[key] !== undefined && op[key] !== "") {
      ordered[key] = op[key];
    }
  }
  const json = JSON.stringify(ordered).replace(
    /[<>&\u2028\u2029]/g,
    (c) => "\\u" + c.charCodeAt(0).toString(16).padStart(4, "0")
  );
  return sha256Hex(textEncoder.encode(json));
}

export interface InspectorState {
  tab: "files" | "changes" | "graph";
  projectId: string;
  checkoutId: string;
  dirPath: string;
  files: FileEntry[];
  filePreview: FileContent | null;
  gitStatus: GitStatusData | null;
  diffPath: string;
  diffStaged: boolean;
  diffText: string;
  commits: GitCommit[];
  commitDetail: GitCommitDetail | null;
  loading: boolean;
  error: string;
}

const emptyInspector = (): InspectorState => ({
  tab: "changes",
  projectId: "",
  checkoutId: "",
  dirPath: "",
  files: [],
  filePreview: null,
  gitStatus: null,
  diffPath: "",
  diffStaged: false,
  diffText: "",
  commits: [],
  commitDetail: null,
  loading: false,
  error: "",
});

interface CarrelStore {
  devices: DeviceEntry[];
  activeDeviceId: string | null;
  activeEndpoint: string | null;
  activeKey: string | null;
  hostName: string;
  role: string;
  capabilities: string[];
  connState: ConnectionState;
  errorText: string;
  mixedContentURL: string | null;

  directory: DirectoryEntry[];
  directoryLoaded: boolean;
  boardAgents: BoardAgent[];
  selectedSessionId: string | null;
  selectedView: "chat" | "terminal";
  mobileTab: "sessions" | "projects";
  searchQuery: string;
  inspectorOpen: boolean;

  chatBySession: Record<string, ChatItem[]>;
  promptBySession: Record<string, AgentPrompt | null>;
  pendingSessionOp: Record<string, "stop" | "resume">;
  inspector: InspectorState;
  pushState: PushSnapshot;
  toastText: string | null;

  bootstrap: () => void;
  handleFragment: (hash: string) => void;
  connectDevice: (target: DeviceEntry, pairingCode?: string | null) => void;
  pairFromLink: (rawLink: string) => void;
  removeDevice: (id: string) => void;
  retryConnect: () => void;
  selectSession: (id: string | null) => void;
  setSelectedView: (v: "chat" | "terminal") => void;
  setMobileTab: (t: "sessions" | "projects") => void;
  setSearchQuery: (q: string) => void;
  setInspectorOpen: (open: boolean) => void;
  setInspectorTab: (tab: "files" | "changes" | "graph") => void;
  setInspectorTarget: (projectId: string, checkoutId?: string) => void;
  loadFiles: (dirPath?: string) => Promise<void>;
  readFile: (path: string) => Promise<void>;
  clearFilePreview: () => void;
  loadGitStatus: () => Promise<void>;
  loadGitDiff: (path: string, staged: boolean) => Promise<void>;
  loadGitGraph: () => Promise<void>;
  loadGitCommit: (hash: string) => Promise<void>;
  sendChatMessage: (sessionId: string, text: string) => boolean;
  answerPrompt: (sessionId: string, fp: string, key: string) => boolean;
  sendTerminalInput: (sessionId: string, data: string) => boolean;
  resizeTerminal: (sessionId: string, cols: number, rows: number) => boolean;
  createSession: (projectId: string, checkoutId: string, agent: string, prompt: string) => boolean;
  stopOrResumeSession: (action: "stop" | "resume", sessionId: string, runId?: string) => boolean;
  refreshPush: () => void;
  enablePush: () => void;
  disablePush: () => void;
  testPush: () => void;
  showToast: (text: string) => void;
}

function clearTimers() {
  if (reconnectTimer !== null) {
    window.clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  if (pingTimer !== null) {
    window.clearInterval(pingTimer);
    pingTimer = null;
  }
  if (directoryTimer !== null) {
    window.clearInterval(directoryTimer);
    directoryTimer = null;
  }
}

function resetProtocolState() {
  activeHostId = "";
  activeServerEpoch = "";
  opHighWater = 0;
  opWaterReady = false;
  activeTermSession = "";
  activeTermToken = "";
  activeTermRunId = "";
  dirRevision = 0;
  dirPage = null;
  askedPromptBySession.clear();
}

function teardownLink() {
  connectionGen++;
  clearTimers();
  if (connectAbort) {
    connectAbort.abort();
    connectAbort = null;
  }
  for (const [, p] of pendingRpc) {
    p.reject(new Error("连接已重置"));
  }
  pendingRpc.clear();
  for (const [, op] of pendingOpBySeq) {
    window.clearTimeout(op.timer);
  }
  pendingOpBySeq.clear();
  if (activeLink) {
    try {
      activeLink.send({ t: "close" });
      activeLink.close();
    } catch {
      // ignore
    }
    activeLink = null;
  }
  resetProtocolState();
  pushController?.disconnect();
}

function sendRpc(payload: Record<string, unknown>, timeoutMs = 15000): Promise<Record<string, unknown>> {
  return new Promise((resolve, reject) => {
    if (!activeLink) {
      reject(new Error("设备未连接"));
      return;
    }
    const token = nextToken("rpc");
    const timer = window.setTimeout(() => {
      pendingRpc.delete(token);
      reject(new Error("请求超时"));
    }, timeoutMs);
    pendingRpc.set(token, {
      resolve: (msg) => {
        window.clearTimeout(timer);
        resolve(msg);
      },
      reject: (err) => {
        window.clearTimeout(timer);
        reject(err);
      },
    });
    if (!activeLink.send({ ...payload, token, hostId: activeHostId, serverEpoch: activeServerEpoch })) {
      window.clearTimeout(timer);
      pendingRpc.delete(token);
      reject(new Error("发送失败"));
    }
  });
}

function parseChatMessages(raw: unknown): ChatItem[] {
  if (!Array.isArray(raw)) return [];
  const items: ChatItem[] = [];
  for (const m of raw) {
    if (!m || typeof m !== "object") continue;
    const obj = m as Record<string, unknown>;
    const kind = String(obj.kind || obj.role || "agent");
    if (kind === "tool") {
      const toolName = String(obj.tool || obj.name || "tool");
      const detail = typeof obj.text === "string" ? obj.text : "";
      const prev = items[items.length - 1];
      if (prev && prev.role === "assistant" && !prev.text) {
        prev.tools = [...(prev.tools || []), { name: toolName, input: detail || undefined }];
      } else {
        items.push({
          role: "assistant",
          tools: [{ name: toolName, input: detail || undefined }],
          time: typeof obj.at === "number" ? obj.at : typeof obj.time === "number" ? obj.time : undefined,
        });
      }
      continue;
    }
    const role: ChatItem["role"] =
      kind === "user" ? "user" : kind === "error" || kind === "system" ? "system" : "assistant";
    const toolsRaw = Array.isArray(obj.tools) ? obj.tools : [];
    const tools = toolsRaw.map((t) => {
      const tr = (t || {}) as Record<string, unknown>;
      return {
        id: typeof tr.id === "string" ? tr.id : undefined,
        name: String(tr.name || tr.tool || "tool"),
        input: typeof tr.input === "string" ? tr.input : tr.input ? JSON.stringify(tr.input, null, 2) : undefined,
        output: typeof tr.output === "string" ? tr.output : undefined,
        status: typeof tr.status === "string" ? tr.status : undefined,
      };
    });
    items.push({
      id: typeof obj.id === "string" ? obj.id : undefined,
      role,
      text: typeof obj.text === "string" ? obj.text : typeof obj.content === "string" ? obj.content : "",
      thinking: typeof obj.thinking === "string" ? obj.thinking : undefined,
      tools: tools.length ? tools : undefined,
      time: typeof obj.at === "number" ? obj.at : typeof obj.time === "number" ? obj.time : undefined,
    });
  }
  return items;
}

function requestDirectoryPage(link: CarrelLink) {
  if (dirPage) return;
  const token = nextToken("dir");
  dirPage = { token, revision: null, reset: false, entries: [], cursors: new Set() };
  link.send({
    t: "directory",
    token,
    hostId: activeHostId,
    serverEpoch: activeServerEpoch,
    since: dirRevision,
  });
}

let toastTimer: number | null = null;

function sessionMeta(directory: DirectoryEntry[], boardAgents: BoardAgent[], sessionId: string) {
  const entry = directory.find((e) => e.kind === "session" && e.id === sessionId);
  const board = boardAgents.find(
    (b) =>
      b.id === sessionId ||
      (entry?.terminalId && (b.id === entry.terminalId || b.terminalId === entry.terminalId)) ||
      (entry?.runId && b.runId === entry.runId)
  );
  return {
    runId: entry?.runId || board?.runId || "",
    terminalId: entry?.terminalId || board?.terminalId || "",
    entry,
  };
}

function syncBoardPrompts(agents: BoardAgent[], directory: DirectoryEntry[], capabilities: string[]) {
  if (!activeLink) return;
  const need = new Set<string>();
  const useStream = capabilities.includes("terminal-stream/1");
  for (const a of agents) {
    if (a.group !== 0) continue;
    const entry = directory.find(
      (d) =>
        d.kind === "session" &&
        (d.id === a.id ||
          d.terminalId === a.id ||
          (a.terminalId && d.terminalId === a.terminalId) ||
          (a.runId && d.runId === a.runId))
    );
    const id = entry?.id || a.id;
    const runId = entry?.runId || a.runId || "";
    const terminalId = entry?.terminalId || a.terminalId || a.id;
    need.add(id);
    if (terminalId) need.add(terminalId);
    const key = `${a.state || ""}|${a.kind || ""}|${a.since || 0}|${runId}`;
    if (askedPromptBySession.get(id) === key) continue;
    if (useStream) {
      if (!runId) continue;
      askedPromptBySession.set(id, key);
      activeLink.send({
        t: "prompt",
        id,
        runId,
        hostId: activeHostId,
        serverEpoch: activeServerEpoch,
      });
    } else {
      askedPromptBySession.set(id, key);
      activeLink.send({ t: "prompt", id: terminalId });
    }
  }
  for (const id of Array.from(askedPromptBySession.keys())) {
    if (!need.has(id)) askedPromptBySession.delete(id);
  }
  useCarrelStore.setState((st) => {
    let changed = false;
    const next: Record<string, AgentPrompt | null> = { ...st.promptBySession };
    for (const [id, pr] of Object.entries(next)) {
      if (pr && !need.has(id)) {
        next[id] = null;
        changed = true;
      }
    }
    return changed ? { promptBySession: next } : st;
  });
}

function openTerminalForSession(link: CarrelLink, sessionId: string, runId: string, terminalId: string, capabilities: string[]) {
  if (activeTermSession && activeTermToken) {
    link.send({
      t: "unterm",
      id: activeTermSession,
      token: activeTermToken,
      runId: activeTermRunId,
      hostId: activeHostId,
      serverEpoch: activeServerEpoch,
    });
  }
  const token = nextToken("term");
  activeTermSession = sessionId;
  activeTermToken = token;
  activeTermRunId = runId;
  if (capabilities.includes("terminal-stream/1")) {
    if (!runId) return;
    link.send({
      t: "term",
      id: sessionId,
      token,
      runId,
      hostId: activeHostId,
      serverEpoch: activeServerEpoch,
    });
  } else {
    link.send({ t: "term", id: terminalId || sessionId });
  }
}

function closeTerminalIfActive(link: CarrelLink | null) {
  if (!link || !activeTermSession || !activeTermToken) return;
  link.send({
    t: "unterm",
    id: activeTermSession,
    token: activeTermToken,
    runId: activeTermRunId,
    hostId: activeHostId,
    serverEpoch: activeServerEpoch,
  });
  activeTermSession = "";
  activeTermToken = "";
  activeTermRunId = "";
}

function applyParsedFragment(frag: ParsedFragment, store: CarrelStore) {
  const saved = loadDevices();
  if (frag.key) {
    const endpoint = frag.endpoint || location.origin;
    const id = deviceIdentity(frag.key);
    const conflict = saved.find((d) => d.endpoint === endpoint && d.id !== id);
    if (conflict) {
      store.showToast("该设备地址已绑定不同公钥，请先移除旧设备再重新配对");
      return;
    }
    const existing = saved.find((d) => d.id === id);
    const target: DeviceEntry = existing
      ? { ...existing, endpoint }
      : { id, endpoint, key: frag.key, name: new URL(endpoint).host, lastUsed: Date.now() };
    store.connectDevice(target, frag.code);
    if (frag.sessionId) store.selectSession(frag.sessionId);
    return;
  }

  if (frag.hostId) {
    const byHost = saved.find((d) => d.id === frag.hostId);
    if (byHost && byHost.id !== store.activeDeviceId) {
      store.connectDevice(byHost);
    }
  }
  if (frag.sessionId) {
    store.selectSession(frag.sessionId);
    if (frag.answerKey && frag.answerFP) {
      store.answerPrompt(frag.sessionId, frag.answerFP, frag.answerKey);
    }
  }
}

export const useCarrelStore = create<CarrelStore>((set, get) => ({
  devices: loadDevices(),
  activeDeviceId: loadActiveDeviceId(),
  activeEndpoint: null,
  activeKey: null,
  hostName: "Carrel",
  role: "",
  capabilities: [],
  connState: "idle",
  errorText: "",
  mixedContentURL: null,

  directory: [],
  directoryLoaded: false,
  boardAgents: [],
  selectedSessionId: null,
  selectedView: "chat",
  mobileTab: "sessions",
  searchQuery: "",
  inspectorOpen: false,

  chatBySession: {},
  promptBySession: {},
  pendingSessionOp: {},
  inspector: emptyInspector(),
  pushState: {
    enabled: false,
    status: "pushOffline",
    canEnable: false,
    canDisable: false,
    canTest: false,
    busy: false,
  },
  toastText: null,

  refreshPush() {
    void pushController?.refresh();
  },
  enablePush() {
    pushController?.enable();
  },
  disablePush() {
    pushController?.disable();
  },
  testPush() {
    pushController?.test();
  },

  showToast(text) {
    set({ toastText: text });
    if (toastTimer !== null) window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(() => set({ toastText: null }), 3200);
  },

  handleFragment(hash) {
    if (!hash) return;
    const frag = parseFragmentString(hash);
    applyParsedFragment(frag, get());
  },

  bootstrap() {
    if (bootstrapped) return;
    bootstrapped = true;

    window.addEventListener("hashchange", () => {
      const hash = location.hash;
      if (!hash) return;
      history.replaceState(history.state, "", location.pathname + location.search);
      get().handleFragment(hash);
    });

    document.addEventListener("visibilitychange", () => {
      if (activeLink) {
        activeLink.send({ t: "visible", on: !document.hidden });
      }
      if (!document.hidden) {
        void pushController?.refresh();
      }
    });

    navigator.serviceWorker?.addEventListener("message", (ev: MessageEvent) => {
      if (ev.data?.type === "carrel-open" && typeof ev.data.hash === "string") {
        get().handleFragment(ev.data.hash);
      }
    });

    const frag = parseInitialFragment();
    const saved = loadDevices();
    set({ devices: saved });

    if (frag.key || frag.hostId) {
      applyParsedFragment(frag, get());
      return;
    }

    const activeId = loadActiveDeviceId();
    const chosen =
      saved.find((d) => d.id === activeId) ||
      saved.find((d) => d.endpoint === location.origin) ||
      [...saved].sort((a, b) => (b.lastUsed || 0) - (a.lastUsed || 0))[0];

    if (chosen) {
      get().connectDevice(chosen);
      if (frag.sessionId) set({ selectedSessionId: frag.sessionId });
    }
  },

  connectDevice(target, pairingCode = null) {
    // TOFU pinning: reject if endpoint is already bound to a different host key
    const conflict = get().devices.find((d) => d.endpoint === target.endpoint && d.id !== target.id);
    if (conflict) {
      set({
        connState: "error",
        errorText: "该设备地址已绑定不同公钥，请先在设备列表中移除旧记录再重新配对。",
      });
      return;
    }

    teardownLink();
    const gen = connectionGen;

    const mixed =
      location.protocol === "https:" && target.endpoint.startsWith("http://") && !isLoopbackHTTP(target.endpoint);

    set({
      activeDeviceId: target.id,
      activeEndpoint: target.endpoint,
      activeKey: target.key,
      hostName: target.name || new URL(target.endpoint).host,
      connState: mixed ? "offline" : "connecting",
      errorText: mixed ? "此设备使用局域网 HTTP 地址，HTTPS 页面受浏览器安全策略限制无法直连 ws://。" : "",
      mixedContentURL: mixed
        ? `${target.endpoint}/#k=${target.key}${pairingCode ? `&c=${pairingCode}` : ""}`
        : null,
      directory: [],
      directoryLoaded: false,
      boardAgents: [],
      selectedSessionId: null,
      chatBySession: {},
      promptBySession: {},
      pendingSessionOp: {},
      capabilities: [],
      role: "",
      inspector: emptyInspector(),
    });

    if (mixed) return;

    pushController = new PhonePush({
      env: {
        secure: window.isSecureContext && location.protocol === "https:",
        navigator,
        Notification: window.Notification,
        PushManager: window.PushManager,
        matchMedia: (q) => window.matchMedia(q),
        origin: location.origin,
      },
      send: (m) => (activeLink ? activeLink.send(m) : false),
      changed: (snapshot) => set({ pushState: snapshot }),
      storage: localStorage,
      storageKey: "carrel.push." + (target.key || "none"),
    });
    void pushController.prepare();

    const existing = get().devices;
    if (existing.some((d) => d.id === target.id)) {
      saveActiveDeviceId(target.id);
    }

    let attempt = 0;
    const openOnce = async (codeOnce: string | null) => {
      if (gen !== connectionGen) return;
      set({ connState: "connecting", errorText: "" });
      const ac = new AbortController();
      connectAbort = ac;
      try {
        const link = await connectNoiseWS({
          endpoint: target.endpoint,
          serverKey: target.key,
          code: codeOnce,
          signal: ac.signal,
          onMessage: (msg) => {
            if (gen !== connectionGen) return;
            if (pushController?.receive(msg)) return;
            const t = String(msg.t || "");
            const tok = typeof msg.token === "string" ? msg.token : "";
            if (tok && pendingRpc.has(tok)) {
              const p = pendingRpc.get(tok)!;
              pendingRpc.delete(tok);
              p.resolve(msg);
              return;
            }

            if (t === "board") {
              const agents = Array.isArray(msg.agents) ? (msg.agents as BoardAgent[]) : [];
              set((st) => ({
                boardAgents: agents,
                directoryLoaded: st.directoryLoaded || !st.capabilities.includes("directory/1"),
              }));
              syncBoardPrompts(agents, get().directory, get().capabilities);
              return;
            }

            if (t === "directory") {
              if (!dirPage || tok !== dirPage.token) return;
              if (msg.error) {
                dirPage = null;
                dirRevision = 0;
                return;
              }
              const pageEntries = Array.isArray(msg.entries) ? (msg.entries as DirectoryEntry[]) : [];
              const rev = typeof msg.revision === "number" ? msg.revision : 0;
              const reset = Boolean(msg.reset);
              const next = typeof msg.next === "string" ? msg.next : "";
              if (dirPage.revision !== null && (dirPage.revision !== rev || dirPage.reset !== reset)) {
                dirPage = null;
                return;
              }
              if (next && dirPage.cursors.has(next)) {
                dirPage = null;
                return;
              }
              dirPage.revision = rev;
              dirPage.reset = reset;
              dirPage.entries.push(...pageEntries);
              if (next) {
                dirPage.cursors.add(next);
                activeLink?.send({
                  t: "directory",
                  token: dirPage.token,
                  hostId: activeHostId,
                  serverEpoch: activeServerEpoch,
                  since: dirRevision,
                  revision: rev,
                  cursor: next,
                });
                return;
              }
              const finished = dirPage;
              dirPage = null;
              dirRevision = rev;
              const removed = Array.isArray(msg.removed) ? (msg.removed as DirectoryEntry[]) : [];
              const bindings = Array.isArray(msg.bindings)
                ? (msg.bindings as Array<{ from?: string; to?: string }>)
                : [];
              set((st) => {
                const keyOf = (e: DirectoryEntry) => `${e.kind}:${e.id}`;
                const map = new Map((finished.reset ? [] : st.directory).map((e) => [keyOf(e), e]));
                for (const r of removed) map.delete(keyOf(r));
                for (const e of finished.entries) map.set(keyOf(e), e);
                let nextSel = st.selectedSessionId;
                for (const b of bindings) {
                  if (b.from && b.to && b.from !== b.to) {
                    map.delete(`session:${b.from}`);
                    if (nextSel === b.from) {
                      nextSel = b.to;
                    }
                  }
                }
                const merged = Array.from(map.values());
                const nextInsp = { ...st.inspector };
                if (!nextInsp.projectId) {
                  const firstProj = merged.find((e) => e.kind === "project" && e.id !== "general");
                  if (firstProj) {
                    nextInsp.projectId = firstProj.id;
                    nextInsp.checkoutId = "";
                  }
                }
                return { directory: merged, directoryLoaded: true, selectedSessionId: nextSel, inspector: nextInsp };
              });
              syncBoardPrompts(get().boardAgents, get().directory, get().capabilities);
              return;
            }

            if (t === "chat") {
              const id = String(msg.id || "");
              if (!id) return;
              const items = parseChatMessages(msg.entries);
              const reset = Boolean(msg.reset);
              set((st) => {
                if (reset) {
                  return {
                    chatBySession: {
                      ...st.chatBySession,
                      [id]: items,
                    },
                  };
                }
                const prev = st.chatBySession[id] || [];
                const next = prev.slice();
                for (const incoming of items) {
                  if (incoming.role === "user") {
                    const normIn = (incoming.text || "").trim();
                    const optIdx = next.findIndex(
                      (m) => m.optimistic && m.role === "user" && (m.text || "").trim() === normIn
                    );
                    if (optIdx !== -1) {
                      next[optIdx] = incoming;
                      continue;
                    }
                  }
                  if (incoming.id) {
                    const existIdx = next.findIndex((m) => m.id === incoming.id);
                    if (existIdx !== -1) {
                      next[existIdx] = incoming;
                      continue;
                    }
                  }
                  next.push(incoming);
                }
                return {
                  chatBySession: {
                    ...st.chatBySession,
                    [id]: next,
                  },
                };
              });
              return;
            }

            if (t === "prompt") {
              const id = String(msg.id || "");
              if (!id) return;
              const pr = msg.prompt as Record<string, unknown> | null | undefined;
              const opts = pr && Array.isArray(pr.options) ? pr.options : [];
              const question =
                pr && typeof pr.question === "string" && pr.question
                  ? pr.question
                  : pr && typeof pr.title === "string"
                    ? pr.title
                    : undefined;
              set((st) => ({
                promptBySession: {
                  ...st.promptBySession,
                  [id]:
                    pr && opts.length
                      ? {
                          id,
                          fp: String(pr.fp || ""),
                          title: question,
                          body: typeof pr.body === "string" ? pr.body : undefined,
                          options: opts as AgentPrompt["options"],
                        }
                      : null,
                },
              }));
              return;
            }

            if (t === "answered") {
              const id = String(msg.id || "");
              if (!id) return;
              askedPromptBySession.delete(id);
              set((st) => ({
                promptBySession: {
                  ...st.promptBySession,
                  [id]: null,
                },
              }));
              return;
            }

            if (t === "out") {
              const id = String(msg.id || "");
              const b64 = typeof msg.data === "string" ? msg.data : "";
              if (id && b64) {
                try {
                  const bytes = decodeBase64Bytes(b64);
                  terminalListeners.get(id)?.forEach((fn) => fn(bytes));
                } catch {
                  // ignore malformed base64
                }
              }
              return;
            }

            if (t === "screen") {
              const id = String(msg.id || "");
              const data = typeof msg.data === "string" ? msg.data : "";
              if (id && data) {
                terminalListeners.get(id)?.forEach((fn) => fn(data));
              }
              return;
            }

            if (t === "operation") {
              if (typeof msg.highWater === "number" && msg.highWater >= opHighWater) {
                opHighWater = msg.highWater;
              }
              if (msg.state === "watermark") {
                opWaterReady = true;
                return;
              }
              const seq = typeof msg.sequence === "number" ? msg.sequence : null;
              const done = msg.state === "succeeded" || msg.state === "failed";
              if (done && seq !== null) {
                const pending = pendingOpBySeq.get(seq);
                if (pending) {
                  window.clearTimeout(pending.timer);
                  pendingOpBySeq.delete(seq);
                  set((st) => {
                    if (!st.pendingSessionOp[pending.sessionId]) return st;
                    const next = { ...st.pendingSessionOp };
                    delete next[pending.sessionId];
                    return { pendingSessionOp: next };
                  });
                }
              }
              if (msg.state === "succeeded") {
                if (activeLink) requestDirectoryPage(activeLink);
                if (typeof msg.sessionId === "string" && msg.sessionId) {
                  get().selectSession(msg.sessionId);
                }
              } else if (msg.state === "failed" && typeof msg.error === "string" && msg.error) {
                get().showToast(`操作失败：${msg.error}`);
              }
              return;
            }

            if (t === "submission" && msg.state === "failed" && typeof msg.error === "string" && msg.error) {
              get().showToast(`发送失败：${msg.error}`);
            }
          },
          onClose: () => {
            if (gen !== connectionGen) return;
            activeLink = null;
            clearTimers();
            resetProtocolState();
            pushController?.disconnect();
            for (const [, op] of pendingOpBySeq) window.clearTimeout(op.timer);
            pendingOpBySeq.clear();
            set({ connState: "offline", pendingSessionOp: {} });
            const delay = Math.min(12000, 1200 * Math.pow(1.6, attempt++));
            reconnectTimer = window.setTimeout(() => openOnce(null), delay);
          },
        });

        if (gen !== connectionGen) {
          link.close();
          return;
        }
        connectAbort = null;
        activeLink = link;
        attempt = 0;

        const w = link.welcome;
        activeHostId = w.hostId || target.id;
        activeServerEpoch = w.serverEpoch || "";
        opHighWater = 0;
        opWaterReady = false;
        dirRevision = 0;
        dirPage = null;

        const confirmedName = w.name || target.name || new URL(target.endpoint).host;
        const updatedEntry: DeviceEntry = {
          id: target.id,
          endpoint: target.endpoint,
          key: target.key,
          name: confirmedName,
          lastUsed: Date.now(),
        };
        const list = get().devices.filter((d) => d.id !== target.id && d.endpoint !== target.endpoint);
        const nextDevices = [updatedEntry, ...list];
        saveDevices(nextDevices);
        saveActiveDeviceId(updatedEntry.id);

        const caps = w.capabilities || [];
        set({
          devices: nextDevices,
          activeDeviceId: updatedEntry.id,
          hostName: confirmedName,
          role: w.role || "",
          capabilities: caps,
          connState: "connected",
          errorText: "",
        });

        link.send({ t: "visible", on: !document.hidden });
        pushController?.connect(w);
        if (caps.includes("directory/1")) {
          requestDirectoryPage(link);
          directoryTimer = window.setInterval(() => {
            if (activeLink) requestDirectoryPage(activeLink);
          }, 2500);
        }
        if (caps.includes("operations/1")) {
          link.send({
            t: "receipt",
            hostId: activeHostId,
            serverEpoch: activeServerEpoch,
            sequence: 0,
          });
        }
        const sel = get().selectedSessionId;
        if (sel) {
          const meta = sessionMeta(get().directory, get().boardAgents, sel);
          link.send({
            t: "open",
            id: sel,
            token: nextToken("chat"),
            hostId: activeHostId,
            serverEpoch: activeServerEpoch,
            runId: meta.runId || undefined,
          });
          if (get().selectedView === "terminal") {
            openTerminalForSession(link, sel, meta.runId, meta.terminalId, caps);
          }
        }

        pingTimer = window.setInterval(() => {
          activeLink?.send({ t: "ping" });
        }, 20000);
      } catch (err: unknown) {
        if (gen !== connectionGen) return;
        const e = err as Error & { code?: string; closeCode?: number; aborted?: boolean };
        if (e.aborted) return;
        if (e.code) {
          const msgMap: Record<string, string> = {
            not_paired: "设备尚未配对或已被桌面端移除，请重新扫码配对",
            code_wrong: "配对码错误，请核对桌面端 6 位配对码",
            code_expired: "配对码已过期，请在桌面端刷新后重试",
            paused: "失败次数过多，配对已临时暂停",
            handshake: "密钥握手失败，请重新配对",
          };
          set({ connState: "error", errorText: msgMap[e.code] || e.message || e.code });
          return;
        }
        set({ connState: "offline", errorText: "桌面端当前离线，正在自动重连…" });
        const delay = Math.min(12000, 1500 * Math.pow(1.6, attempt++));
        reconnectTimer = window.setTimeout(() => openOnce(null), delay);
      }
    };

    openOnce(pairingCode);
  },

  pairFromLink(rawLink) {
    const { target, code } = parsePairingLink(rawLink);
    get().connectDevice(target, code);
  },

  removeDevice(id) {
    const next = get().devices.filter((d) => d.id !== id);
    saveDevices(next);
    const wasActive = get().activeDeviceId === id;
    set({ devices: next });
    if (wasActive) {
      teardownLink();
      if (next.length > 0) {
        get().connectDevice(next[0]);
      } else {
        saveActiveDeviceId(null);
        set({
          activeDeviceId: null,
          activeEndpoint: null,
          activeKey: null,
          hostName: "Carrel",
          connState: "idle",
          errorText: "",
          mixedContentURL: null,
          directory: [],
          boardAgents: [],
          selectedSessionId: null,
        });
      }
    }
  },

  retryConnect() {
    const { activeDeviceId, activeEndpoint, activeKey, hostName } = get();
    if (!activeDeviceId || !activeEndpoint || !activeKey) return;
    get().connectDevice({
      id: activeDeviceId,
      endpoint: activeEndpoint,
      key: activeKey,
      name: hostName,
      lastUsed: Date.now(),
    });
  },

  selectSession(id) {
    closeTerminalIfActive(activeLink);
    set({ selectedSessionId: id });
    if (!id || !activeLink) return;
    const { directory, boardAgents, capabilities, selectedView } = get();
    const meta = sessionMeta(directory, boardAgents, id);
    activeLink.send({
      t: "open",
      id,
      token: nextToken("chat"),
      hostId: activeHostId,
      serverEpoch: activeServerEpoch,
      runId: meta.runId || undefined,
    });
    if (capabilities.includes("terminal-stream/1")) {
      if (meta.runId) {
        activeLink.send({
          t: "prompt",
          id,
          runId: meta.runId,
          hostId: activeHostId,
          serverEpoch: activeServerEpoch,
        });
      }
    } else {
      activeLink.send({ t: "prompt", id: meta.terminalId || id });
    }
    if (selectedView === "terminal") {
      openTerminalForSession(activeLink, id, meta.runId, meta.terminalId, capabilities);
    }
    if (meta.entry?.project && meta.entry.project !== "general") {
      get().setInspectorTarget(meta.entry.project, meta.entry.checkout || "");
    }
  },

  setSelectedView(v) {
    set({ selectedView: v });
    const id = get().selectedSessionId;
    if (!id || !activeLink) return;
    const { directory, boardAgents, capabilities } = get();
    const meta = sessionMeta(directory, boardAgents, id);
    if (v === "terminal") {
      openTerminalForSession(activeLink, id, meta.runId, meta.terminalId, capabilities);
    } else {
      closeTerminalIfActive(activeLink);
      activeLink.send({
        t: "open",
        id,
        token: nextToken("chat"),
        hostId: activeHostId,
        serverEpoch: activeServerEpoch,
        runId: meta.runId || undefined,
      });
    }
  },

  setMobileTab(t) {
    set({ mobileTab: t });
  },

  setSearchQuery(q) {
    set({ searchQuery: q });
  },

  setInspectorOpen(open) {
    set({ inspectorOpen: open });
    if (open) {
      const tab = get().inspector.tab;
      if (tab === "files") void get().loadFiles(get().inspector.dirPath);
      else if (tab === "changes") void get().loadGitStatus();
      else void get().loadGitGraph();
    }
  },

  setInspectorTab(tab) {
    set((st) => ({ inspector: { ...st.inspector, tab, error: "" } }));
    if (tab === "files") void get().loadFiles(get().inspector.dirPath);
    else if (tab === "changes") void get().loadGitStatus();
    else void get().loadGitGraph();
  },

  setInspectorTarget(projectId, checkoutId = "") {
    const cur = get().inspector;
    if (cur.projectId === projectId && cur.checkoutId === checkoutId) return;
    set((st) => ({
      inspector: {
        ...emptyInspector(),
        tab: st.inspector.tab,
        projectId,
        checkoutId,
      },
    }));
    if (get().inspectorOpen) {
      const tab = get().inspector.tab;
      if (tab === "files") void get().loadFiles("");
      else if (tab === "changes") void get().loadGitStatus();
      else void get().loadGitGraph();
    }
  },

  async loadFiles(dirPath = "") {
    const { capabilities, inspector } = get();
    if (!capabilities.includes("files/1")) {
      set((st) => ({ inspector: { ...st.inspector, error: "当前桌面端暂不支持远程文件浏览 (files/1)" } }));
      return;
    }
    const { projectId, checkoutId } = inspector;
    if (!projectId) return;
    set((st) => ({ inspector: { ...st.inspector, loading: true, error: "", dirPath, filePreview: null } }));
    try {
      const res = await sendRpc({
        t: "files-list",
        project: projectId,
        checkout: checkoutId,
        path: dirPath,
      });
      if (res.error) throw new Error(String(res.error));
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId || cur.dirPath !== dirPath) return;
      set((st) => ({
        inspector: {
          ...st.inspector,
          loading: false,
          dirPath: String(res.path ?? dirPath),
          files: Array.isArray(res.entries) ? (res.entries as FileEntry[]) : [],
        },
      }));
    } catch (err) {
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId || cur.dirPath !== dirPath) return;
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  async readFile(path) {
    const { projectId, checkoutId } = get().inspector;
    if (!projectId) return;
    set((st) => ({ inspector: { ...st.inspector, loading: true, error: "" } }));
    try {
      const res = await sendRpc({
        t: "files-read",
        project: projectId,
        checkout: checkoutId,
        path,
      });
      if (res.error) throw new Error(String(res.error));
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId) return;
      set((st) => ({
        inspector: {
          ...st.inspector,
          loading: false,
          filePreview: {
            path: String(res.path || path),
            content: String(res.content || ""),
            size: Number(res.size || 0),
            binary: Boolean(res.binary),
            truncated: Boolean(res.truncated),
          },
        },
      }));
    } catch (err) {
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId) return;
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  clearFilePreview() {
    set((st) => ({ inspector: { ...st.inspector, filePreview: null } }));
  },

  async loadGitStatus() {
    const { capabilities, inspector } = get();
    if (!capabilities.includes("git/1")) {
      set((st) => ({ inspector: { ...st.inspector, error: "当前桌面端暂不支持远程 Git 检查 (git/1)" } }));
      return;
    }
    const { projectId, checkoutId } = inspector;
    if (!projectId) return;
    set((st) => ({ inspector: { ...st.inspector, loading: true, error: "" } }));
    try {
      const res = await sendRpc({
        t: "git-status",
        project: projectId,
        checkout: checkoutId,
      });
      if (res.error) throw new Error(String(res.error));
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId) return;
      const status: GitStatusData = {
        branch: typeof res.branch === "string" ? res.branch : undefined,
        changes: Array.isArray(res.changes) ? (res.changes as GitStatusData["changes"]) : [],
      };
      set((st) => ({ inspector: { ...st.inspector, loading: false, gitStatus: status } }));
      const first = status.changes?.[0];
      if (first && !get().inspector.diffPath) {
        const idx = (first.index || "").trim();
        const wt = (first.worktree || "").trim();
        const wantStaged = idx !== "" && idx !== "?" && wt === "";
        void get().loadGitDiff(first.path, wantStaged);
      }
    } catch (err) {
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId) return;
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  async loadGitDiff(path, staged) {
    const { projectId, checkoutId } = get().inspector;
    if (!projectId) return;
    set((st) => ({ inspector: { ...st.inspector, diffPath: path, diffStaged: staged, loading: true, error: "" } }));
    try {
      const res = await sendRpc({
        t: "git-diff",
        project: projectId,
        checkout: checkoutId,
        path,
        staged,
      });
      if (res.error) throw new Error(String(res.error));
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId || cur.diffPath !== path || cur.diffStaged !== staged) {
        return;
      }
      set((st) => ({
        inspector: {
          ...st.inspector,
          loading: false,
          diffText: String(res.diff || ""),
        },
      }));
    } catch (err) {
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId || cur.diffPath !== path) return;
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  async loadGitGraph() {
    const { capabilities, inspector } = get();
    if (!capabilities.includes("git/1")) {
      set((st) => ({ inspector: { ...st.inspector, error: "当前桌面端暂不支持远程 Git 检查 (git/1)" } }));
      return;
    }
    const { projectId, checkoutId } = inspector;
    if (!projectId) return;
    set((st) => ({ inspector: { ...st.inspector, loading: true, error: "", commitDetail: null } }));
    try {
      const res = await sendRpc({
        t: "git-graph",
        project: projectId,
        checkout: checkoutId,
      });
      if (res.error) throw new Error(String(res.error));
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId) return;
      set((st) => ({
        inspector: {
          ...st.inspector,
          loading: false,
          commits: Array.isArray(res.commits) ? (res.commits as GitCommit[]) : [],
        },
      }));
    } catch (err) {
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId) return;
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  async loadGitCommit(hash) {
    const { projectId, checkoutId } = get().inspector;
    if (!projectId) return;
    set((st) => ({ inspector: { ...st.inspector, loading: true, error: "" } }));
    try {
      const res = await sendRpc({
        t: "git-commit",
        project: projectId,
        checkout: checkoutId,
        hash,
      });
      if (res.error) throw new Error(String(res.error));
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId) return;
      const detail: GitCommitDetail = {
        hash: String(res.hash || hash),
        message: typeof res.message === "string" ? res.message : undefined,
        email: typeof res.email === "string" ? res.email : undefined,
        files: Array.isArray(res.files) ? (res.files as GitCommitDetail["files"]) : undefined,
        diff: typeof res.diff === "string" ? res.diff : undefined,
        truncated: Boolean(res.truncated),
      };
      set((st) => ({
        inspector: {
          ...st.inspector,
          loading: false,
          commitDetail: detail,
        },
      }));
    } catch (err) {
      const cur = get().inspector;
      if (cur.projectId !== projectId || cur.checkoutId !== checkoutId) return;
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  sendChatMessage(sessionId, text) {
    const trimmed = text.trim();
    if (!activeLink || !trimmed) return false;
    const { directory, boardAgents, capabilities } = get();
    const meta = sessionMeta(directory, boardAgents, sessionId);
    const token = nextToken("sub");
    const payload: Record<string, unknown> = {
      t: "submit",
      id: sessionId,
      data: trimmed,
      token,
    };
    if (capabilities.includes("chat-stream/1")) {
      if (!meta.runId) {
        get().showToast("当前会话未在运行，请先恢复会话");
        return false;
      }
      payload.hostId = activeHostId;
      payload.serverEpoch = activeServerEpoch;
      payload.runId = meta.runId;
    }
    const ok = activeLink.send(payload);
    if (ok) {
      set((st) => ({
        chatBySession: {
          ...st.chatBySession,
          [sessionId]: [
            ...(st.chatBySession[sessionId] || []),
            { id: `opt-${token}`, role: "user", text: trimmed, time: Date.now(), optimistic: true },
          ],
        },
      }));
    }
    return ok;
  },

  answerPrompt(sessionId, fp, key) {
    if (!activeLink) return false;
    const { directory, boardAgents, capabilities } = get();
    const meta = sessionMeta(directory, boardAgents, sessionId);
    const payload: Record<string, unknown> = capabilities.includes("terminal-stream/1")
      ? {
          t: "answer",
          id: sessionId,
          fp,
          key,
          runId: meta.runId,
          hostId: activeHostId,
          serverEpoch: activeServerEpoch,
        }
      : { t: "answer", id: meta.terminalId || sessionId, fp, key };
    const ok = activeLink.send(payload);
    if (ok) {
      askedPromptBySession.delete(sessionId);
      set((st) => {
        const next = { ...st.promptBySession, [sessionId]: null };
        if (meta.terminalId) next[meta.terminalId] = null;
        return { promptBySession: next };
      });
    }
    return ok;
  },

  sendTerminalInput(sessionId, data) {
    if (!activeLink) return false;
    const { directory, boardAgents, capabilities } = get();
    const meta = sessionMeta(directory, boardAgents, sessionId);
    if (capabilities.includes("terminal-stream/1")) {
      const runId = activeTermSession === sessionId ? activeTermRunId : meta.runId;
      if (!runId) return false;
      return activeLink.send({
        t: "input",
        id: sessionId,
        data,
        token: activeTermSession === sessionId ? activeTermToken : undefined,
        runId,
        hostId: activeHostId,
        serverEpoch: activeServerEpoch,
      });
    }
    return activeLink.send({ t: "input", id: meta.terminalId || sessionId, data });
  },

  resizeTerminal(sessionId, cols, rows) {
    if (!activeLink || cols <= 0 || rows <= 0) return false;
    const { directory, boardAgents, capabilities } = get();
    const meta = sessionMeta(directory, boardAgents, sessionId);
    if (capabilities.includes("terminal-stream/1")) {
      if (activeTermSession !== sessionId || !activeTermToken || !activeTermRunId) return false;
      return activeLink.send({
        t: "resize",
        id: sessionId,
        cols,
        rows,
        token: activeTermToken,
        runId: activeTermRunId,
        hostId: activeHostId,
        serverEpoch: activeServerEpoch,
      });
    }
    return activeLink.send({ t: "resize", id: meta.terminalId || sessionId, cols, rows });
  },

  createSession(projectId, checkoutId, agent, prompt) {
    if (!activeLink) return false;
    if (!opWaterReady) {
      get().showToast("正在同步设备操作序号，请稍后再试");
      return false;
    }
    const sequence = ++opHighWater;
    const operation: Record<string, unknown> = {
      action: "create",
      project: projectId,
      checkout: checkoutId || undefined,
      agent,
      prompt: prompt.trim() || undefined,
    };
    return activeLink.send({
      t: "operate",
      hostId: activeHostId,
      serverEpoch: activeServerEpoch,
      sequence,
      digest: operationDigest(operation),
      operation,
    });
  },

  stopOrResumeSession(action, sessionId, runId) {
    if (!activeLink) return false;
    if (get().pendingSessionOp[sessionId]) return false;
    if (!opWaterReady) {
      get().showToast("正在同步设备操作序号，请稍后再试");
      return false;
    }
    const sequence = ++opHighWater;
    const operation: Record<string, unknown> = {
      action,
      sessionId,
      runId: runId || undefined,
    };
    const ok = activeLink.send({
      t: "operate",
      hostId: activeHostId,
      serverEpoch: activeServerEpoch,
      sequence,
      digest: operationDigest(operation),
      operation,
    });
    if (ok) {
      const timer = window.setTimeout(() => {
        pendingOpBySeq.delete(sequence);
        set((st) => {
          if (!st.pendingSessionOp[sessionId]) return st;
          const next = { ...st.pendingSessionOp };
          delete next[sessionId];
          return { pendingSessionOp: next };
        });
      }, 15000);
      pendingOpBySeq.set(sequence, { sessionId, action, timer });
      set((st) => ({
        pendingSessionOp: { ...st.pendingSessionOp, [sessionId]: action },
      }));
    }
    return ok;
  },
}));
