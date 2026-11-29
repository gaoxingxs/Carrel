// Keep drafts when navigating between agents. A dropped acknowledgement is
// resolved by querying its token, never by silently submitting a second time.
const drafts = new Map();
export function messageDraft(id) {
  if (!drafts.has(id)) drafts.set(id, { text: "", pending: null, error: "" });
  return drafts.get(id);
}

export function submitDraft(draft, send, id, persist = () => {}) {
  if (draft.pending || !draft.text.trim()) return false;
  const token = [...crypto.getRandomValues(new Uint8Array(16))].map(b => b.toString(16).padStart(2, "0")).join("");
  draft.pending = { token, text: draft.text, state: "sending" };
  // Store the query token before any side effect. A reload can only query it.
  try { persist(); }
  catch { draft.pending = null; draft.error = "deviceStateFailed"; return false; }
  try {
    if (send({ t: "submit", id, token, data: draft.text }) !== false) {
      draft.error = "";
      return true;
    }
  } catch {}
  draft.pending = null;
  try { persist(); } catch { draft.error = "deviceStateFailed"; }
  return false;
}

export function receiveSubmission(draft, message) {
  if (!draft.pending || message.token !== draft.pending.token) return false;
  if (message.state === "sent") {
    if (draft.text === draft.pending.text) draft.text = "";
    draft.pending = null;
    draft.error = "";
  } else if (message.state === "failed") {
    draft.pending = null;
    draft.error = message.error || "failed";
  } else draft.pending.state = message.state;
  return true;
}
