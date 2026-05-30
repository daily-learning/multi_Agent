-- name: CreateFileSnapshot :one
INSERT INTO file_snapshot (
    chat_session_id,
    repo_url,
    repo_resource_id,
    worktree_path,
    file_path,
    content,
    content_sha256,
    size_bytes,
    version_number,
    source_task_id,
    source_change_set_id,
    is_binary,
    is_truncated
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
)
RETURNING *;

-- name: GetFileSnapshotByID :one
SELECT * FROM file_snapshot
WHERE id = $1;

-- name: GetLatestFileSnapshot :one
SELECT * FROM file_snapshot
WHERE chat_session_id = $1
  AND file_path = $2
ORDER BY version_number DESC
LIMIT 1;

-- name: ListFileSnapshotsByPath :many
SELECT * FROM file_snapshot
WHERE chat_session_id = $1
  AND file_path = $2
ORDER BY version_number ASC;

-- name: GetFirstFileSnapshotForPath :one
SELECT * FROM file_snapshot
WHERE chat_session_id = $1
  AND file_path = $2
ORDER BY version_number ASC
LIMIT 1;

-- name: GetNextFileSnapshotVersion :one
SELECT COALESCE(MAX(version_number), 0) + 1 AS next_version
FROM file_snapshot
WHERE chat_session_id = $1
  AND file_path = $2;

-- name: ListChangedFilesWithLatestSnapshot :many
-- Returns the latest snapshot per file for a session, used for the
-- changed-files list view.
SELECT DISTINCT ON (fs.file_path)
    fs.file_path,
    fs.version_number   AS latest_version_number,
    fs.id               AS latest_snapshot_id,
    fs.created_at       AS last_changed_at,
    COUNT(*) OVER (PARTITION BY fs.file_path) AS total_versions
FROM file_snapshot fs
WHERE fs.chat_session_id = $1
ORDER BY fs.file_path ASC, fs.version_number DESC;
