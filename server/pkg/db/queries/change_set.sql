-- name: CreateChangeSet :one
INSERT INTO change_set (
    chat_session_id,
    task_id,
    repo_url,
    repo_resource_id,
    worktree_path,
    base_sha,
    head_sha,
    status
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
RETURNING *;

-- name: GetChangeSetByID :one
SELECT * FROM change_set
WHERE id = $1;

-- name: GetChangeSetByTaskID :one
SELECT * FROM change_set
WHERE task_id = $1
ORDER BY created_at DESC
LIMIT 1;

-- name: ListChangeSetsBySession :many
SELECT * FROM change_set
WHERE chat_session_id = $1
ORDER BY created_at DESC;

-- name: ListChangeSetsBySessionAndTask :many
SELECT * FROM change_set
WHERE chat_session_id = $1
  AND task_id = $2
ORDER BY created_at DESC;

-- name: UpdateChangeSetStatus :one
UPDATE change_set
SET status = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateChangeSetTotals :one
UPDATE change_set
SET
    total_files_changed = $2,
    total_lines_added   = $3,
    total_lines_removed = $4,
    head_sha            = COALESCE(sqlc.narg('head_sha'), head_sha),
    status              = $5,
    updated_at          = now()
WHERE id = $1
RETURNING *;
