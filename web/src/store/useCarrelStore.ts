import { create } from "zustand";
import { connectNoiseWS, type CarrelLink } from "../core/client";
import {
  deviceIdentity,
  isLoopbackHTTP,
  loadActiveDeviceId,
  loadDevices,
  parseInitialFragment,
  parsePairingLink,
  saveActiveDeviceId,
  saveDevices,
  type DeviceEntry,
} from "../core/devices";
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

type TerminalListener = (chunk: string) => void;

let activeLink: CarrelLink | null = null;
let connectionGen = 0;
let reconnectTimer: number | null = null;
let pingTimer: number | null = null;
let reqCounter = 0;
const terminalListeners = new Map<string, Set<TerminalListener>>();
const pendingRpc = new Map<string, { resolve: (msg: Record<string, unknown>) => void; reject: (err: Error) => void }>();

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
  boardAgents: BoardAgent[];
  selectedSessionId: string | null;
  selectedView: "chat" | "terminal";
  mobileTab: "sessions" | "projects";
  searchQuery: string;
  inspectorOpen: boolean;

  chatBySession: Record<string, ChatItem[]>;
  promptBySession: Record<string, AgentPrompt | null>;
  inspector: InspectorState;
  toastText: string | null;

  bootstrap: () => void;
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
}

function teardownLink() {
  clearTimers();
  for (const [, p] of pendingRpc) {
    p.reject(new Error("连接已重置"));
  }
  pendingRpc.clear();
  if (activeLink) {
    try {
      activeLink.send({ t: "close" });
      activeLink.close();
    } catch {
      // ignore
    }
    activeLink = null;
  }
}

function sendRpc(payload: Record<string, unknown>, timeoutMs = 15000): Promise<Record<string, unknown>> {
  return new Promise((resolve, reject) => {
    if (!activeLink) {
      reject(new Error("设备未连接"));
      return;
    }
    const reqId = `w-${++reqCounter}`;
    const timer = window.setTimeout(() => {
      pendingRpc.delete(reqId);
      reject(new Error("请求超时"));
    }, timeoutMs);
    pendingRpc.set(reqId, {
      resolve: (msg) => {
        window.clearTimeout(timer);
        resolve(msg);
      },
      reject: (err) => {
        window.clearTimeout(timer);
        reject(err);
      },
    });
    if (!activeLink.send({ ...payload, reqId })) {
      window.clearTimeout(timer);
      pendingRpc.delete(reqId);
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
    const roleStr = String(obj.role || obj.kind || "assistant");
    const role: ChatItem["role"] =
      roleStr === "user" ? "user" : roleStr === "tool" ? "tool" : roleStr === "system" ? "system" : "assistant";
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
      time: typeof obj.time === "number" ? obj.time : undefined,
    });
  }
  return items;
}

let toastTimer: number | null = null;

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
  boardAgents: [],
  selectedSessionId: null,
  selectedView: "chat",
  mobileTab: "sessions",
  searchQuery: "",
  inspectorOpen: false,

  chatBySession: {},
  promptBySession: {},
  inspector: emptyInspector(),
  toastText: null,

  showToast(text) {
    set({ toastText: text });
    if (toastTimer !== null) window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(() => set({ toastText: null }), 3200);
  },

  bootstrap() {
    const frag = parseInitialFragment();
    const saved = loadDevices();
    set({ devices: saved });

    if (frag.key) {
      const endpoint = frag.endpoint || location.origin;
      const id = deviceIdentity(frag.key);
      const existing = saved.find((d) => d.id === id);
      const target: DeviceEntry = existing
        ? { ...existing, endpoint }
        : { id, endpoint, key: frag.key, name: new URL(endpoint).host, lastUsed: Date.now() };
      get().connectDevice(target, frag.code);
      if (frag.sessionId) set({ selectedSessionId: frag.sessionId });
      return;
    }

    if (frag.hostId) {
      const byHost = saved.find((d) => d.id === frag.hostId);
      if (byHost) {
        get().connectDevice(byHost);
        if (frag.sessionId) set({ selectedSessionId: frag.sessionId });
        return;
      }
    }

    const activeId = loadActiveDeviceId();
    const chosen =
      saved.find((d) => d.id === activeId) ||
      saved.find((d) => d.endpoint === location.origin) ||
      [...saved].sort((a, b) => (b.lastUsed || 0) - (a.lastUsed || 0))[0];

    if (chosen) {
      get().connectDevice(chosen);
    }
  },

  connectDevice(target, pairingCode = null) {
    teardownLink();
    const gen = ++connectionGen;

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
      boardAgents: [],
      selectedSessionId: null,
      chatBySession: {},
      promptBySession: {},
      capabilities: [],
      role: "",
      inspector: emptyInspector(),
    });

    if (mixed) return;

    const existing = get().devices;
    if (existing.some((d) => d.id === target.id)) {
      saveActiveDeviceId(target.id);
    }

    let attempt = 0;
    const openOnce = async (codeOnce: string | null) => {
      if (gen !== connectionGen) return;
      set({ connState: "connecting", errorText: "" });
      try {
        const link = await connectNoiseWS({
          endpoint: target.endpoint,
          serverKey: target.key,
          code: codeOnce,
          onMessage: (msg) => {
            if (gen !== connectionGen) return;
            const t = String(msg.t || "");
            const reqId = typeof msg.reqId === "string" ? msg.reqId : "";
            if (reqId && pendingRpc.has(reqId)) {
              const p = pendingRpc.get(reqId)!;
              pendingRpc.delete(reqId);
              p.resolve(msg);
              return;
            }

            if (t === "board") {
              const agents = Array.isArray(msg.agents) ? (msg.agents as BoardAgent[]) : [];
              set({ boardAgents: agents });
              return;
            }
            if (t === "directory") {
              const entries = Array.isArray(msg.entries) ? (msg.entries as DirectoryEntry[]) : [];
              set((st) => {
                const nextInsp = { ...st.inspector };
                if (!nextInsp.projectId) {
                  const firstProj = entries.find((e) => e.kind === "project" && e.id !== "general");
                  if (firstProj) {
                    nextInsp.projectId = firstProj.id;
                    nextInsp.checkoutId = "";
                  }
                }
                return { directory: entries, inspector: nextInsp };
              });
              return;
            }
            if (t === "chat" || t === "conversation") {
              const id = String(msg.id || msg.sessionId || "");
              if (!id) return;
              const items = parseChatMessages(msg.messages || msg.items);
              set((st) => ({
                chatBySession: { ...st.chatBySession, [id]: items },
              }));
              return;
            }
            if (t === "prompt") {
              const id = String(msg.id || "");
              if (!id) return;
              const opts = Array.isArray(msg.options) ? msg.options : [];
              set((st) => ({
                promptBySession: {
                  ...st.promptBySession,
                  [id]: opts.length
                    ? {
                        id,
                        fp: String(msg.fp || ""),
                        title: typeof msg.title === "string" ? msg.title : undefined,
                        body: typeof msg.body === "string" ? msg.body : undefined,
                        options: opts as AgentPrompt["options"],
                      }
                    : null,
                },
              }));
              return;
            }
            if (t === "term" || t === "terminal" || t === "screen") {
              const id = String(msg.id || msg.sessionId || "");
              const data = typeof msg.data === "string" ? msg.data : typeof msg.text === "string" ? msg.text : "";
              if (id && data) {
                terminalListeners.get(id)?.forEach((fn) => fn(data));
              }
              return;
            }
            if (t === "operation" && msg.status === "succeeded" && typeof msg.sessionId === "string") {
              get().selectSession(msg.sessionId);
            }
          },
          onClose: () => {
            if (gen !== connectionGen) return;
            activeLink = null;
            clearTimers();
            set({ connState: "offline" });
            const delay = Math.min(12000, 1200 * Math.pow(1.6, attempt++));
            reconnectTimer = window.setTimeout(() => openOnce(null), delay);
          },
        });

        if (gen !== connectionGen) {
          link.close();
          return;
        }
        activeLink = link;
        attempt = 0;

        const w = link.welcome;
        const confirmedName = w.name || target.name || new URL(target.endpoint).host;
        const updatedEntry: DeviceEntry = {
          id: target.id,
          endpoint: target.endpoint,
          key: target.key,
          name: confirmedName,
          lastUsed: Date.now(),
        };
        const list = get().devices.filter((d) => d.id !== target.id);
        const nextDevices = [updatedEntry, ...list];
        saveDevices(nextDevices);
        saveActiveDeviceId(updatedEntry.id);

        set({
          devices: nextDevices,
          activeDeviceId: updatedEntry.id,
          hostName: confirmedName,
          role: w.role || "",
          capabilities: w.capabilities || [],
          connState: "connected",
          errorText: "",
        });

        link.send({ t: "visible", on: !document.hidden });
        if (w.capabilities?.includes("directory/1")) {
          link.send({ t: "directory" });
        }
        const sel = get().selectedSessionId;
        if (sel) {
          link.send({ t: "open", id: sel });
          link.send({ t: "chat", id: sel });
        }

        pingTimer = window.setInterval(() => {
          activeLink?.send({ t: "ping" });
        }, 20000);
      } catch (err: unknown) {
        if (gen !== connectionGen) return;
        const e = err as Error & { code?: string; closeCode?: number };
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
    set({ selectedSessionId: id });
    if (!id || !activeLink) return;
    activeLink.send({ t: "open", id });
    activeLink.send({ t: "chat", id });
    activeLink.send({ t: "prompt", id });
    const entry = get().directory.find((e) => e.kind === "session" && e.id === id);
    if (entry?.project && entry.project !== "general") {
      get().setInspectorTarget(entry.project, entry.checkout || "");
    }
  },

  setSelectedView(v) {
    set({ selectedView: v });
    const id = get().selectedSessionId;
    if (id && activeLink) {
      if (v === "terminal") activeLink.send({ t: "terminal-open", id });
      else activeLink.send({ t: "chat", id });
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
    if (!inspector.projectId) return;
    set((st) => ({ inspector: { ...st.inspector, loading: true, error: "", dirPath, filePreview: null } }));
    try {
      const res = await sendRpc({
        t: "files-list",
        project: inspector.projectId,
        checkout: inspector.checkoutId,
        path: dirPath,
      });
      if (res.error) throw new Error(String(res.error));
      set((st) => ({
        inspector: {
          ...st.inspector,
          loading: false,
          dirPath: String(res.path ?? dirPath),
          files: Array.isArray(res.entries) ? (res.entries as FileEntry[]) : [],
        },
      }));
    } catch (err) {
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  async readFile(path) {
    const { inspector } = get();
    if (!inspector.projectId) return;
    set((st) => ({ inspector: { ...st.inspector, loading: true, error: "" } }));
    try {
      const res = await sendRpc({
        t: "files-read",
        project: inspector.projectId,
        checkout: inspector.checkoutId,
        path,
      });
      if (res.error) throw new Error(String(res.error));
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
    if (!inspector.projectId) return;
    set((st) => ({ inspector: { ...st.inspector, loading: true, error: "" } }));
    try {
      const res = await sendRpc({
        t: "git-status",
        project: inspector.projectId,
        checkout: inspector.checkoutId,
      });
      if (res.error) throw new Error(String(res.error));
      const status = (res.status || res) as GitStatusData;
      set((st) => ({ inspector: { ...st.inspector, loading: false, gitStatus: status } }));
      const first = status.changes?.[0];
      if (first && !get().inspector.diffPath) {
        void get().loadGitDiff(first.path, first.section === "staged");
      }
    } catch (err) {
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  async loadGitDiff(path, staged) {
    const { inspector } = get();
    if (!inspector.projectId) return;
    set((st) => ({ inspector: { ...st.inspector, diffPath: path, diffStaged: staged, loading: true, error: "" } }));
    try {
      const res = await sendRpc({
        t: "git-diff",
        project: inspector.projectId,
        checkout: inspector.checkoutId,
        path,
        staged,
      });
      if (res.error) throw new Error(String(res.error));
      set((st) => ({
        inspector: {
          ...st.inspector,
          loading: false,
          diffText: String(res.diff || ""),
        },
      }));
    } catch (err) {
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  async loadGitGraph() {
    const { capabilities, inspector } = get();
    if (!capabilities.includes("git/1")) {
      set((st) => ({ inspector: { ...st.inspector, error: "当前桌面端暂不支持远程 Git 检查 (git/1)" } }));
      return;
    }
    if (!inspector.projectId) return;
    set((st) => ({ inspector: { ...st.inspector, loading: true, error: "", commitDetail: null } }));
    try {
      const res = await sendRpc({
        t: "git-graph",
        project: inspector.projectId,
        checkout: inspector.checkoutId,
      });
      if (res.error) throw new Error(String(res.error));
      set((st) => ({
        inspector: {
          ...st.inspector,
          loading: false,
          commits: Array.isArray(res.commits) ? (res.commits as GitCommit[]) : [],
        },
      }));
    } catch (err) {
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  async loadGitCommit(hash) {
    const { inspector } = get();
    if (!inspector.projectId) return;
    set((st) => ({ inspector: { ...st.inspector, loading: true, error: "" } }));
    try {
      const res = await sendRpc({
        t: "git-commit",
        project: inspector.projectId,
        checkout: inspector.checkoutId,
        hash,
      });
      if (res.error) throw new Error(String(res.error));
      set((st) => ({
        inspector: {
          ...st.inspector,
          loading: false,
          commitDetail: (res.commit || res) as GitCommitDetail,
        },
      }));
    } catch (err) {
      set((st) => ({ inspector: { ...st.inspector, loading: false, error: (err as Error).message } }));
    }
  },

  sendChatMessage(sessionId, text) {
    if (!activeLink || !text.trim()) return false;
    const ok = activeLink.send({ t: "send", id: sessionId, text: text.trim() });
    if (ok) {
      set((st) => ({
        chatBySession: {
          ...st.chatBySession,
          [sessionId]: [
            ...(st.chatBySession[sessionId] || []),
            { role: "user", text: text.trim(), time: Date.now() },
          ],
        },
      }));
    }
    return ok;
  },

  answerPrompt(sessionId, fp, key) {
    if (!activeLink) return false;
    const ok = activeLink.send({ t: "answer", id: sessionId, fp, key });
    if (ok) {
      set((st) => ({ promptBySession: { ...st.promptBySession, [sessionId]: null } }));
    }
    return ok;
  },

  sendTerminalInput(sessionId, data) {
    if (!activeLink) return false;
    return activeLink.send({ t: "input", id: sessionId, data });
  },

  resizeTerminal(sessionId, cols, rows) {
    if (!activeLink) return false;
    return activeLink.send({ t: "resize", id: sessionId, cols, rows });
  },

  createSession(projectId, checkoutId, agent, prompt) {
    if (!activeLink) return false;
    return activeLink.send({
      t: "operate",
      opId: `op-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
      action: "create",
      project: projectId,
      checkout: checkoutId,
      agent,
      prompt: prompt.trim() || undefined,
    });
  },

  stopOrResumeSession(action, sessionId, runId) {
    if (!activeLink) return false;
    return activeLink.send({
      t: "operate",
      opId: `op-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
      action,
      sessionId,
      runId,
    });
  },
}));
