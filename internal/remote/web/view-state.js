// Origin-local UI state, additionally namespaced by the full target public key.
// Never included in a device directory or navigation fragment. Each session has
// its own key so another tab editing a different draft cannot overwrite it.
const MAX_BYTES = 4 << 20;
const MAX_SESSIONS = 256;
function fail() { throw new Error("deviceStateFailed"); }
function text(value, limit = 1 << 20) {
  if (typeof value !== "string" || value.length > limit) fail();
  return value;
}
function draftValue(value) {
  const d = { text: text(value.text), error: text(value.error || "", 4096), pending: null };
  if (value.pending) {
    const p = value.pending;
    if (!/^[a-f0-9]{32}$/.test(p.token) || !["sending", "pending", "unknown"].includes(p.state)) fail();
    d.pending = { token: p.token, text: text(p.text), state: p.state };
  }
  return d;
}
function viewValue(value) {
  return {
    view: value.view === "projects" ? "projects" : "agents",
    project: typeof value.project === "string" ? text(value.project, 512) : null,
    agent: typeof value.agent === "string" ? text(value.agent, 512) : null,
    tab: value.tab === "term" ? "term" : "chat",
    scroll: Number.isFinite(value.scroll) ? Math.max(0, value.scroll) : null,
  };
}

export class ViewState {
  constructor(storage, key) {
    if (!/^[A-Za-z0-9_-]{43}$/.test(key)) fail();
    this.storage = storage;
    this.prefix = "carrel.state.v1." + key + ".";
    this.drafts = new Map();
  }
  read(key) {
    try {
      const raw = this.storage.getItem(this.prefix + key);
      if (!raw) return null;
      if (raw.length > MAX_BYTES) fail();
      return JSON.parse(raw);
    } catch { fail(); }
  }
  write(key, value) {
    try {
      const raw = JSON.stringify(value);
      if (raw.length > MAX_BYTES) fail();
      this.storage.setItem(this.prefix + key, raw);
    } catch { fail(); }
  }
  draft(id) {
    text(id, 512);
    if (!this.drafts.has(id)) {
      const value = this.read("draft." + id);
      this.drafts.set(id, value ? draftValue(value) : { text: "", pending: null, error: "" });
    }
    return this.drafts.get(id);
  }
  saveDraft(id, draft) {
    text(id, 512);
    const key = "draft." + id;
    const value = draftValue(draft);
    try {
      if (!value.text && !value.pending && !value.error) {
        this.storage.removeItem(this.prefix + key);
        return;
      }
      if (!this.storage.getItem(this.prefix + key)) {
        let count = 0;
        for (let i = 0; i < this.storage.length; i++) {
          if (this.storage.key(i)?.startsWith(this.prefix + "draft.")) count++;
        }
        if (count >= MAX_SESSIONS) fail(); // Never evict an unsent draft.
      }
      this.write(key, value);
    } catch { fail(); }
  }
  view() { return viewValue(this.read("view") || {}); }
  saveView(view) { this.write("view", viewValue(view)); }
  session(id) { return viewValue(this.read("session." + text(id, 512)) || {}); }
  saveSession(id, view) { this.write("session." + text(id, 512), viewValue(view)); }
}
