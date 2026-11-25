// Match the desktop's status marks. Seen errors keep their red mark on the
// agent itself; project summaries only count errors that still need attention.
export function agentState(agent, project = false) {
  if (agent.shell) return "shell";
  const state = agent.state || "idle";
  if (agent.seen && (state === "done" || state === "attention" || project && state === "error")) return "idle";
  return state;
}
