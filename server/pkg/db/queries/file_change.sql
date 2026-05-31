-- name: CreateFileChange :one
INSERT INTO file_change (
    change_set_id,
    chat_session_id,
    task_id,
    file_path,
    old_path,
    change_type,
    diff_content,
    lines_added,
    lines_removed,
    old_snapshot_id,
    new_snapshot_id,
    is_binary,
    is_truncated
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
)
RETURNING *;

-- name: ListFileChangesByChangeSet :many
SELECT * FROM file_change
WHERE change_set_id = $1
ORDER BY file_path ASC;

-- name: ListFileChangesByTask :many
SELECT * FROM file_change
WHERE task_id = $1
ORDER BY file_path ASC;

-- name: ListChangedFilesBySession :many
SELECT DISTINCT ON (file_path)
    id,
    change_set_id,
    chat_session_id,
    task_id,
    file_path,
    old_path,
    change_type,
    diff_content,
    lines_added,
    lines_removed,
    old_snapshot_id,
    new_snapshot_id,
    is_binary,
    is_truncated,
    review_status,
    created_at
FROM file_change
WHERE chat_session_id = $1
ORDER BY file_path ASC, created_at DESC;

-- name: UpdateFileChangeReviewStatus :one
UPDATE file_change
SET review_status = $2
WHERE id = $1
RETURNING *;

-- name: GetFileChangeByID :one
SELECT * FROM file_change
WHERE id = $1;
