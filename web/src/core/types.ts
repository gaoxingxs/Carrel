export type ConnectionState = "idle" | "connecting" | "connected" | "offline" | "error";

export interface WelcomeMessage {
  v?: number;
  name?: string;
  lang?: string;
  role?: string;
  hostId?: string;
  serverEpoch?: string;
  vapid?: string;
  capabilities?: string[];
  error?: string;
}

export interface DirectoryEntry {
  kind: "project" | "checkout" | "session";
  id: string;
  name: string;
  project?: string;
  checkout?: string;
  parent?: string;
  agent?: string;
  state?: string;
  updated?: number;
  terminalId?: string;
  runId?: string;
  chat?: boolean;
  terminal?: string | boolean;
  resume?: string;
  branch?: string;
  missing?: boolean;
  launch?: string[];
}

export interface BoardAgent {
  id: string;
  name: string;
  agent?: string;
  project?: string;
  projectId?: string;
  group?: number;
  state?: string;
  kind?: string;
  status?: string;
  title?: string;
  doing?: string;
  since?: number;
  terminalId?: string;
  runId?: string;
  lifecycle?: string;
  checkout?: string;
  capabilities?: { conversation?: boolean; terminal?: boolean };
}

export interface ChatToolCall {
  id?: string;
  name: string;
  input?: string;
  output?: string;
  status?: string;
}

export interface ChatItem {
  id?: string;
  role: "user" | "assistant" | "system" | "tool";
  text?: string;
  thinking?: string;
  tools?: ChatToolCall[];
  time?: number;
  optimistic?: boolean;
}

export interface PromptOption {
  key: string;
  label: string;
  description?: string;
}

export interface AgentPrompt {
  id: string;
  fp: string;
  title?: string;
  body?: string;
  options: PromptOption[];
}

export interface FileEntry {
  name: string;
  path: string;
  dir?: boolean;
  size?: number;
  modTime?: number;
}

export interface FileContent {
  path: string;
  content: string;
  size: number;
  binary?: boolean;
  truncated?: boolean;
}

export interface GitChange {
  path: string;
  original?: string;
  index?: string;
  worktree?: string;
}

export interface GitStatusData {
  branch?: string;
  changes?: GitChange[];
}

export interface GitCommit {
  hash: string;
  short: string;
  subject: string;
  author?: string;
  refs?: string;
  parents?: string[];
  time?: number;
}

export interface GitCommitDetail {
  hash: string;
  message?: string;
  email?: string;
  files?: GitChange[];
  diff?: string;
  truncated?: boolean;
}
