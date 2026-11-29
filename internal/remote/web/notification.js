// Notification metadata can navigate, but cannot grant authority. Modern
// actions must match the target, server lifetime and current process.
export function notificationTarget(pending, sessions, agents, canAnswer) {
  if (pending.hostId && pending.hostId !== sessions?.hostId) return { error: "deviceIdentityChanged" };
  const entries = sessions?.entries || [];
  const entry = entries.find(e => e.kind === "session" && e.id === pending.id) || entries.find(e => e.kind === "session" && e.terminalId === pending.id);
  const id = entry?.id || pending.id;
  if (!agents.some(a => a.id === id)) return {};
  const result = { id };
  if (!pending.key || !pending.fp) return result;
  if (!canAnswer) return { ...result, error: "watchOnly" };
  if (sessions?.supports("terminal-stream/1") && (pending.hostId !== sessions.hostId || pending.epoch !== sessions.epoch || !pending.runId || pending.runId !== entry?.runId || entry?.state !== "running")) return { ...result, error: "changed" };
  return { ...result, answer: { id, key: pending.key, fp: pending.fp, runId: pending.runId } };
}
