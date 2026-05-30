import type { FileChangeRevertRequest } from "../types";

/** Default local daemon health port (see server/internal/daemon/config.go). */
export const DEFAULT_DAEMON_HEALTH_PORT = 19514;

/**
 * Ask the local multica daemon to restore a rejected file change in the
 * task worktree. Best-effort: callers should still treat the server-side
 * review status as the source of truth.
 */
export async function revertFileChangeOnLocalDaemon(
  payload: FileChangeRevertRequest,
  port = DEFAULT_DAEMON_HEALTH_PORT,
): Promise<void> {
  const res = await fetch(`http://127.0.0.1:${port}/file-changes/revert`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  if (!res.ok) {
    const detail = await res.text().catch(() => "");
    throw new Error(detail || `daemon revert failed (${res.status})`);
  }
}
