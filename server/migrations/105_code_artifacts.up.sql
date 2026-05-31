-- change_set: one batch of code changes produced by a single agent task.
CREATE TABLE change_set (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    chat_session_id      UUID NOT NULL REFERENCES chat_session(id) ON DELETE CASCADE,
    task_id              UUID REFERENCES agent_task_queue(id) ON DELETE SET NULL,

    repo_url             TEXT,
    repo_resource_id     UUID,
    worktree_path        TEXT,

    base_sha             TEXT,
    head_sha             TEXT,

    status               TEXT NOT NULL DEFAULT 'ready'
                         CHECK (status IN ('collecting', 'ready', 'failed')),

    summary              TEXT,
    total_files_changed  INT NOT NULL DEFAULT 0,
    total_lines_added    INT NOT NULL DEFAULT 0,
    total_lines_removed  INT NOT NULL DEFAULT 0,

    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_change_set_session
    ON change_set(chat_session_id);

CREATE INDEX idx_change_set_task
    ON change_set(task_id);

CREATE INDEX idx_change_set_repo
    ON change_set(chat_session_id, repo_url);

-- file_change: one file's diff within a change_set.
CREATE TABLE file_change (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    change_set_id       UUID NOT NULL REFERENCES change_set(id) ON DELETE CASCADE,
    chat_session_id     UUID NOT NULL REFERENCES chat_session(id) ON DELETE CASCADE,
    task_id             UUID REFERENCES agent_task_queue(id) ON DELETE SET NULL,

    file_path           TEXT NOT NULL,
    old_path            TEXT,

    change_type         TEXT NOT NULL
                        CHECK (change_type IN (
                            'create',
                            'modify',
                            'delete',
                            'rename',
                            'copy'
                        )),

    diff_content        TEXT NOT NULL DEFAULT '',
    lines_added         INT NOT NULL DEFAULT 0,
    lines_removed       INT NOT NULL DEFAULT 0,

    old_snapshot_id     UUID,
    new_snapshot_id     UUID,

    is_binary           BOOLEAN NOT NULL DEFAULT false,
    is_truncated        BOOLEAN NOT NULL DEFAULT false,

    review_status       TEXT NOT NULL DEFAULT 'pending'
                        CHECK (review_status IN (
                            'pending',
                            'accepted',
                            'rejected'
                        )),

    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_file_change_change_set
    ON file_change(change_set_id);

CREATE INDEX idx_file_change_session_path
    ON file_change(chat_session_id, file_path);

CREATE INDEX idx_file_change_task
    ON file_change(task_id);

-- file_snapshot: complete content of a file at a specific version within a session.
CREATE TABLE file_snapshot (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    chat_session_id      UUID NOT NULL REFERENCES chat_session(id) ON DELETE CASCADE,

    repo_url             TEXT,
    repo_resource_id     UUID,
    worktree_path        TEXT,

    file_path            TEXT NOT NULL,
    content              TEXT,
    content_sha256       TEXT NOT NULL,
    size_bytes           BIGINT NOT NULL DEFAULT 0,

    version_number       INT NOT NULL,

    source_task_id       UUID REFERENCES agent_task_queue(id) ON DELETE SET NULL,
    source_change_set_id UUID REFERENCES change_set(id) ON DELETE SET NULL,

    is_binary            BOOLEAN NOT NULL DEFAULT false,
    is_truncated         BOOLEAN NOT NULL DEFAULT false,

    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX idx_file_snapshot_session_path_version
    ON file_snapshot(chat_session_id, file_path, version_number);

CREATE INDEX idx_file_snapshot_session_path
    ON file_snapshot(chat_session_id, file_path);

CREATE INDEX idx_file_snapshot_hash
    ON file_snapshot(content_sha256);
