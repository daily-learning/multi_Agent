export interface ChatParticipant {
  agent_id: string;
  role: string;
  name?: string;
  avatar_url?: string | null;
}

export interface ChatSession {
  id: string;
  workspace_id: string;
  agent_id: string;
  creator_id: string;
  title: string;
  status: "active" | "archived";
  /** True when the session has any unread assistant replies. List-only. */
  has_unread: boolean;
  created_at: string;
  updated_at: string;
  // IM view fields — populated when view=im.
  kind?: string;
  participants?: ChatParticipant[];
  orchestrator_agent_id?: string | null;
  is_pinned?: boolean;
  archived_at?: string | null;
  last_message_preview?: string | null;
  last_message_at?: string | null;
}

export interface PendingChatTaskItem {
  task_id: string;
  status: string;
  chat_session_id: string;
}

export interface PendingChatTasksResponse {
  tasks: PendingChatTaskItem[];
}

export interface ChatMessage {
  id: string;
  chat_session_id: string;
  role: "user" | "assistant" | "system";
  content: string;
  task_id: string | null;
  created_at: string;
  agent_id?: string | null;
  message_type?: string;
  metadata?: Record<string, unknown>;
  /**
   * Attachments linked to this message via the attachment table's
   * chat_message_id FK. Populated by ListChatMessages. UI renders these
   * as file/image cards inside the bubble; the markdown URL inline in
   * `content` may have an expiring signature, while attachment metadata
   * here is stable and the source of truth for click-time download.
   */
  attachments?: import("./attachment").Attachment[];
  /**
   * When set, this is an assistant message synthesized by the server's
   * FailTask fallback (mirrors the issue path's failure system comment).
   * `content` carries the raw daemon-reported errMsg; the front-end maps
   * `failure_reason` (an enum like "agent_error" / "connection_error" /
   * "timeout") to a user-facing label and renders a destructive bubble.
   * Null on success messages and on user messages.
   */
  failure_reason?: string | null;
  /**
   * Wall-clock duration from `task.created_at` (user hit send) to terminal
   * state (completed/failed). Set by the server on assistant messages
   * synthesized by CompleteTask/FailTask. UI renders it as "Replied in
   * 38s" / "Failed after 12s" beneath the bubble. Null on user messages
   * and on legacy assistant messages predating migration 063.
   */
  elapsed_ms?: number | null;
}

export interface SendChatMessageResponse {
  message_id: string;
  task_id: string;
  /**
   * Server-authoritative task creation time. Optimistic StatusPill seed
   * uses this as its anchor so the timer starts from the real `0s` —
   * without it the front-end falls back to its local clock and the
   * timer "snaps backwards" later when WS events update the cache.
   */
  created_at: string;
}

/**
 * Response from GET /api/chat/sessions/{id}/pending-task.
 * All fields are absent when the session has no in-flight task.
 *
 * `created_at` is the server-authoritative anchor for the chat StatusPill's
 * elapsed-seconds timer — the optimistic seed in chat-window.tsx fills in
 * task_id/status only, then this query catches up with the real created_at
 * so the timer survives refresh / reopen without "resetting to 0s".
 */
export interface ChatPendingTask {
  task_id?: string;
  status?: string;
  created_at?: string;
}

// PR7: Step execution types

export interface StepAttempt {
  id: string;
  attempt_number: number;
  task_id?: string;
  approved_prompt: string;
  status: string;
  failure_reason?: string;
  error?: string;
  created_at: string;
}

export interface ExecutionStep {
  id: string;
  plan_id: string;
  sequence: number;
  agent_id: string;
  agent_name: string;
  status: string;
  planned_prompt: string;
  approved_prompt?: string;
  attempts: StepAttempt[];
}

export interface ExecutionPlan {
  id: string;
  session_id: string;
  status: string;
  steps: ExecutionStep[];
  created_at: string;
}

export interface ActivePlanResponse {
  plan: ExecutionPlan | null;
}

// ---------------------------------------------------------------------------
// Code Artifact types (diff view / version history / selected code context)
// ---------------------------------------------------------------------------

export interface ChangeSet {
  id: string;
  chat_session_id: string;
  task_id: string | null;
  repo_url?: string | null;
  base_sha?: string | null;
  head_sha?: string | null;
  status: "collecting" | "ready" | "failed";
  total_files_changed: number;
  total_lines_added: number;
  total_lines_removed: number;
  created_at: string;
  updated_at: string;
  files?: FileChangeSummary[];
}

export interface FileChangeSummary {
  id: string;
  change_set_id: string;
  task_id: string | null;
  file_path: string;
  old_path?: string | null;
  change_type: "create" | "modify" | "delete" | "rename" | "copy";
  lines_added: number;
  lines_removed: number;
  is_binary: boolean;
  is_truncated: boolean;
  review_status: "pending" | "accepted" | "rejected";
  created_at: string;
}

export interface FileChangeDetail extends FileChangeSummary {
  diff_content: string;
  old_snapshot_id?: string | null;
  new_snapshot_id?: string | null;
  revert?: FileChangeRevertRequest | null;
}

export interface FileChangeRevertRequest {
  file_change_id: string;
  worktree_path: string;
  base_sha?: string;
  change_type: FileChangeSummary["change_type"];
  file_path: string;
  old_path?: string;
  old_content?: string;
  has_old_content: boolean;
  is_binary: boolean;
  is_truncated: boolean;
}

export interface FileSnapshot {
  id: string;
  chat_session_id: string;
  file_path: string;
  content: string | null;
  content_sha256: string;
  version_number: number;
  size_bytes: number;
  is_binary: boolean;
  is_truncated: boolean;
  created_at: string;
}

export interface ChangedFile {
  file_path: string;
  latest_version_number: number;
  latest_snapshot_id: string;
  last_changed_at: string;
  total_versions: number;
}

export interface SelectedCodeContext {
  filePath: string;
  snapshotId: string;
  versionNumber: number;
  startLine: number;
  endLine: number;
  selectedText: string;
}
