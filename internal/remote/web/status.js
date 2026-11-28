// Match the desktop's status marks. Seen errors keep their red mark on the
// agent itself; project summaries only count errors that still need attention.
export function agentState(agent, project = false) {
  if (agent.shell) return "shell";
  const state = agent.state || "idle";
  if (agent.seen && (state === "done" || state === "attention" || project && state === "error")) return "idle";
  return state;
}

export function workDuration(since, now, words) {
  if (!Number.isFinite(since) || since <= 0) return "";
  const seconds = Math.max(0, Math.floor((now - since) / 1000));
  return words.duration(seconds);
}

// Transcript failures can precede the board's status update. A later turn
// or transcript entry supersedes them; acknowledging an error does not.
export function agentActivity(agent, lastEntry, words, now = Date.now()) {
  if (!agent || agent.shell) return { state: "idle", text: "" };
  if (lastEntry?.kind === "error" && !(agent.state === "working" && lastEntry.at > 0 && agent.since > lastEntry.at)) {
    return { state: "error", text: lastEntry.text || words.failed };
  }
  const state = agent.state || "idle";
  let text = agent.status || words.states[state] || "";
  if (state === "working") {
    const duration = workDuration(agent.since, now, words);
    if (duration) text += " · " + duration;
  }
  return { state, text: state === "idle" ? "" : text };
}
