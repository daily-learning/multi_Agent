# Multica 二次开发完整 Plan：Diff 视图、版本历史、对话式局部修改

## 0. 文档目标

本文档用于指导基于 `multica-ai/multica` 的二次开发，围绕三个核心任务展开：

1. **任务一：支持 Diff 视图**  
   在 Agent 完成一次任务后，展示本次任务真实修改了哪些文件、每个文件新增/删除多少行、具体 diff 内容是什么。

2. **任务二：支持版本历史**  
   在当前 Chat Session 内，记录某个文件被 Agent 多次修改后的版本演进，支持查看任意版本内容、比较两个版本 diff。

3. **任务三：支持对话式局部修改**  
   用户在文件内容视图中选中一段代码，然后在聊天中描述修改要求，系统把选区作为上下文注入下一轮 Agent 任务。

整体目标不是简单给聊天消息加一个附属组件，而是在 Multica 中增加一个相对独立的 **Code Artifact Layer（代码产物层）**。

---

## 1. 总体设计结论

最终推荐方案：

```txt
Agent 执行任务
  -> daemon 在真实 worktree 中采集 git diff / 文件快照
  -> server 持久化 change_set / file_change / file_snapshot
  -> frontend 展示 Diff 视图 / 文件历史 / 代码选区上下文
```

不要把核心变更追踪建立在 `tool_use` 消息解析上。`tool_use` 可以作为辅助日志，但不能作为最终文件变更的唯一来源。

原因：

```txt
1. 不同 coding agent 的写文件工具名不统一。
2. 有些修改来自 shell、sed、python 脚本、git apply，而不是 write_file/edit 工具。
3. tool_use input 可能被脱敏、截断、格式变化。
4. tool_use 表示“尝试修改”，不代表最终真实文件状态。
5. 多次修改同一文件时，单靠消息流很难可靠还原最终 diff。
```

最终核心数据来源应为：

```txt
主来源：daemon 工作区真实 git diff / 文件快照
辅来源：task messages / tool_use 日志
```

---

## 2. 三个任务之间的关系

三个任务不是完全独立的，推荐按下面的依赖关系理解：

```txt
公共底座
  ├── 数据表：change_set / file_change / file_snapshot
  ├── daemon：真实 git diff 采集
  ├── server：持久化与查询 API
  └── frontend：类型、API client、React Query、WebSocket 同步

任务一：Diff 视图
  └── 基于 change_set + file_change

任务二：版本历史
  └── 基于 file_snapshot + file_change

任务三：对话式局部修改
  └── 基于 file_snapshot 内容展示 + 选区上下文注入
```

所以推荐开发顺序是：

```txt
公共底座 -> 任务一 Diff 视图 -> 任务二 版本历史 -> 任务三 对话式局部修改
```

---

# 第一部分：公共底座设计

## 3. 后端数据模型

### 3.1 `change_set`：一次任务产生的一批变更

`change_set` 表示一次 Agent task 结束后产生的一组代码变更。

```sql
CREATE TABLE change_set (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),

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
```

字段说明：

| 字段 | 作用 |
|---|---|
| `chat_session_id` | 归属哪个聊天会话 |
| `task_id` | 归属哪个 Agent task |
| `repo_url` | 当前任务对应的仓库 |
| `worktree_path` | daemon 本地工作区路径，仅作为元信息保存 |
| `base_sha` | task 开始前的 commit sha |
| `head_sha` | task 结束后的 commit sha，可为空 |
| `total_files_changed` | 文件变更总数 |
| `total_lines_added` | 新增行数 |
| `total_lines_removed` | 删除行数 |

---

### 3.2 `file_change`：一个文件在某个任务中的变更

```sql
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
```

字段说明：

| 字段 | 作用 |
|---|---|
| `change_set_id` | 属于哪一批变更 |
| `file_path` | 当前文件路径，必须是 repo root 下的相对路径 |
| `old_path` | rename/copy 时的旧路径 |
| `change_type` | create / modify / delete / rename / copy |
| `diff_content` | unified diff 文本 |
| `old_snapshot_id` | 修改前文件快照 |
| `new_snapshot_id` | 修改后文件快照 |
| `review_status` | 用户审阅状态 |
| `is_binary` | 是否二进制文件 |
| `is_truncated` | diff 或内容是否被截断 |

---

### 3.3 `file_snapshot`：某文件的某个完整版本

```sql
CREATE TABLE file_snapshot (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),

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
```

字段说明：

| 字段 | 作用 |
|---|---|
| `file_path` | 文件相对路径 |
| `content` | 文件完整内容，二进制或超大文件可为空 |
| `content_sha256` | 内容哈希，用于去重和完整性校验 |
| `version_number` | 当前 Chat Session 内的文件版本号 |
| `source_task_id` | 这个版本由哪个任务产生 |
| `source_change_set_id` | 这个版本由哪批变更产生 |

---

## 4. 后端查询与 API 设计

### 4.1 sqlc 查询文件

新增：

```txt
server/pkg/db/queries/change_set.sql
server/pkg/db/queries/file_change.sql
server/pkg/db/queries/file_snapshot.sql
```

核心查询：

```txt
CreateChangeSet
GetChangeSetByID
GetChangeSetByTaskID
ListChangeSetsBySession
UpdateChangeSetStatus
UpdateChangeSetTotals

CreateFileChange
ListFileChangesByChangeSet
ListFileChangesByTask
ListChangedFilesBySession
UpdateFileChangeReviewStatus

CreateFileSnapshot
GetFileSnapshotByID
GetLatestFileSnapshot
ListFileSnapshotsByPath
GetNextFileSnapshotVersion
```

---

### 4.2 daemon 上报接口

新增：

```txt
POST /api/daemon/tasks/{taskId}/change-set
```

请求体：

```json
{
  "chat_session_id": "...",
  "task_id": "...",
  "repo_url": "...",
  "worktree_path": "...",
  "base_sha": "...",
  "head_sha": "...",
  "files": [
    {
      "file_path": "src/auth/login.ts",
      "old_path": null,
      "change_type": "modify",
      "diff_content": "...",
      "lines_added": 12,
      "lines_removed": 3,
      "old_content": "...",
      "new_content": "...",
      "is_binary": false,
      "is_truncated": false
    }
  ]
}
```

处理逻辑：

```txt
1. 校验 daemon 权限。
2. 校验 task_id 是否存在。
3. 校验 task 是否属于 chat_session。
4. 创建 change_set。
5. 遍历 files：
   - 根据 old_content 创建 old_snapshot。
   - 根据 new_content 创建 new_snapshot。
   - 创建 file_change。
6. 汇总 files_changed / lines_added / lines_removed。
7. 更新 change_set totals。
8. 发送 WebSocket 事件。
```

---

### 4.3 前端查询 API

#### 查询某 task 的变更批次

```txt
GET /api/chat/sessions/{sessionId}/change-sets?task_id={taskId}
```

#### 查询某 change_set 的文件 diff

```txt
GET /api/chat/sessions/{sessionId}/change-sets/{changeSetId}/file-changes
```

#### 查询当前 Session 的已变更文件

```txt
GET /api/chat/sessions/{sessionId}/changed-files
```

#### 查询某文件版本历史

```txt
GET /api/chat/sessions/{sessionId}/files/history?path=src/auth/login.ts
```

#### 查询某个文件快照

```txt
GET /api/chat/sessions/{sessionId}/file-snapshots/{snapshotId}
```

#### 查询两个版本之间的 diff

```txt
GET /api/chat/sessions/{sessionId}/files/diff?from={snapshotId1}&to={snapshotId2}
```

#### 更新审阅状态

```txt
PATCH /api/chat/sessions/{sessionId}/file-changes/{fileChangeId}/review
```

请求体：

```json
{
  "review_status": "accepted"
}
```

---

## 5. daemon 真实变更采集设计

### 5.1 task 开始前记录 base 状态

在 daemon 领取 task 后、Agent 正式执行前记录：

```txt
chat_session_id
task_id
repo_url
worktree_path
base_sha = git rev-parse HEAD
```

命令：

```bash
git rev-parse HEAD
git status --porcelain
```

### 5.2 task 结束后采集变更

任务结束后执行：

```bash
git status --porcelain
git diff --patch --binary
git diff --numstat
```

对未追踪新文件，额外执行：

```bash
git ls-files --others --exclude-standard
```

因为普通 `git diff` 不一定包含 untracked 文件。

### 5.3 daemon 需要识别的文件类型

```txt
M  modify
A  create
D  delete
R  rename
C  copy
?? untracked create
```

### 5.4 daemon 需要读取的内容

| change_type | old_content | new_content |
|---|---|---|
| create | null | 读取当前文件 |
| modify | 读取 base 版本 | 读取当前文件 |
| delete | 读取 base 版本 | null |
| rename | 读取 old_path base 版本 | 读取 new_path 当前版本 |
| copy | 读取 old_path base 版本 | 读取 new_path 当前版本 |

读取 base 版本可以使用：

```bash
git show {base_sha}:{file_path}
```

读取当前版本可以直接读 worktree 文件。

### 5.5 安全限制

```txt
1. 只允许 repo root 下的相对路径。
2. 禁止绝对路径。
3. 禁止 ../ 路径穿越。
4. 超大文件不保存全文。
5. 二进制文件不保存 content。
6. diff 超过阈值时截断。
```

---

## 6. WebSocket 事件设计

新增事件：

```txt
change_set:created
file_change:created
file_change:review_updated
```

### 6.1 `change_set:created`

```json
{
  "chat_session_id": "...",
  "task_id": "...",
  "change_set_id": "...",
  "total_files_changed": 3,
  "total_lines_added": 24,
  "total_lines_removed": 9
}
```

前端处理：

```txt
1. invalidate changeSetsByTask(sessionId, taskId)
2. invalidate changedFiles(sessionId)
3. 当前打开的 fileHistory 也刷新
```

### 6.2 `file_change:created`

```json
{
  "chat_session_id": "...",
  "task_id": "...",
  "change_set_id": "...",
  "file_change_id": "...",
  "file_path": "src/auth/login.ts",
  "change_type": "modify",
  "lines_added": 12,
  "lines_removed": 3
}
```

### 6.3 `file_change:review_updated`

```json
{
  "chat_session_id": "...",
  "file_change_id": "...",
  "review_status": "accepted"
}
```

---

## 7. 前端公共状态与类型设计

### 7.1 类型定义

新增或修改：

```txt
packages/core/types/chat.ts
packages/core/types/events.ts
```

核心类型：

```ts
export interface ChangeSet {
  id: string;
  chat_session_id: string;
  task_id: string | null;
  repo_url?: string | null;
  base_sha?: string | null;
  head_sha?: string | null;
  total_files_changed: number;
  total_lines_added: number;
  total_lines_removed: number;
  created_at: string;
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
}

export interface FileSnapshot {
  id: string;
  file_path: string;
  content: string | null;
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
  total_changes: number;
}

export interface SelectedCodeContext {
  filePath: string;
  snapshotId: string;
  versionNumber: number;
  startLine: number;
  endLine: number;
  selectedText: string;
}
```

---

### 7.2 API client 方法

修改：

```txt
packages/core/api/client.ts
```

新增方法：

```ts
listChangeSets(sessionId: string, params?: { taskId?: string })

listFileChanges(sessionId: string, changeSetId: string)

listChangedFiles(sessionId: string)

listFileHistory(sessionId: string, filePath: string)

getFileSnapshot(sessionId: string, snapshotId: string)

getFileDiff(sessionId: string, fromSnapshotId: string, toSnapshotId: string)

updateFileChangeReview(
  sessionId: string,
  fileChangeId: string,
  reviewStatus: "pending" | "accepted" | "rejected"
)
```

---

### 7.3 React Query keys

修改：

```txt
packages/core/chat/queries.ts
```

新增：

```ts
export const codeArtifactsKeys = {
  changeSets: (sessionId: string) => ["code-artifacts", sessionId, "change-sets"],
  changeSetsByTask: (sessionId: string, taskId: string) => ["code-artifacts", sessionId, "change-sets", "task", taskId],
  fileChanges: (sessionId: string, changeSetId: string) => ["code-artifacts", sessionId, "file-changes", changeSetId],
  changedFiles: (sessionId: string) => ["code-artifacts", sessionId, "changed-files"],
  fileHistory: (sessionId: string, filePath: string) => ["code-artifacts", sessionId, "file-history", filePath],
  fileSnapshot: (sessionId: string, snapshotId: string) => ["code-artifacts", sessionId, "snapshot", snapshotId],
  fileDiff: (sessionId: string, from: string, to: string) => ["code-artifacts", sessionId, "diff", from, to],
};
```

---

### 7.4 Zustand Store

修改：

```txt
packages/core/chat/store.ts
```

新增状态：

```ts
selectedCodeBySession: Record<string, SelectedCodeContext | null>;

activeFileHistoryBySession: Record<string, {
  filePath: string;
} | null>;

setSelectedCodeContext(sessionId: string, ctx: SelectedCodeContext | null): void;

setActiveFileHistory(sessionId: string, value: { filePath: string } | null): void;
```

---

# 第二部分：任务一：支持 Diff 视图

## 8. 任务目标

在 Agent 完成一次任务后，用户能在 assistant 消息下方看到：

```txt
1. 本次任务修改了几个文件。
2. 每个文件是新增、修改、删除、重命名还是复制。
3. 每个文件新增/删除多少行。
4. 展开后可以查看 unified diff。
5. 对大文件、二进制文件、截断 diff 有明确提示。
```

---

## 9. 后端实现

### 9.1 Diff 数据来源

Diff 视图的数据来自：

```txt
change_set + file_change
```

其中：

```txt
change_set 表示某个 task 的整体变更。
file_change 表示某个文件的具体 diff。
```

### 9.2 后端需要提供的 API

```txt
GET /api/chat/sessions/{sessionId}/change-sets?task_id={taskId}
GET /api/chat/sessions/{sessionId}/change-sets/{changeSetId}/file-changes
PATCH /api/chat/sessions/{sessionId}/file-changes/{fileChangeId}/review
```

### 9.3 server handler

新增：

```txt
server/internal/handler/code_artifacts.go
```

核心函数：

```go
func ListChangeSets(w http.ResponseWriter, r *http.Request)
func ListFileChanges(w http.ResponseWriter, r *http.Request)
func UpdateFileChangeReview(w http.ResponseWriter, r *http.Request)
```

---

## 10. 前端实现

### 10.1 新增组件

```txt
packages/views/chat/components/file-changes-panel.tsx
packages/views/chat/components/file-change-summary-row.tsx
packages/views/chat/components/code-diff-view.tsx
packages/views/chat/components/file-change-review-actions.tsx
```

---

### 10.2 `FileChangesPanel`

Props：

```ts
interface FileChangesPanelProps {
  sessionId: string;
  taskId: string;
}
```

职责：

```txt
1. 根据 taskId 查询 change_set。
2. 展示总文件数、总新增行、总删除行。
3. 展示文件列表。
4. 点击文件行后加载完整 diff。
5. 提供“查看历史”入口。
6. 提供 accept / reject 审阅操作。
```

UI 示例：

```txt
文件变更 3 个文件  +24  -9

✏ src/auth/login.ts        +12  -3    修改    [展开] [历史]
✚ src/auth/types.ts        +5   -0    新建    [展开] [历史]
✖ src/auth/legacy.ts       +0   -48   删除    [展开] [历史]
```

---

### 10.3 `CodeDiffView`

Props：

```ts
interface CodeDiffViewProps {
  diffContent: string;
  isBinary?: boolean;
  isTruncated?: boolean;
}
```

职责：

```txt
1. 解析 unified diff。
2. 渲染 hunk header。
3. 渲染新增行、删除行、上下文行。
4. 显示行号。
5. 大 diff 支持折叠。
6. 二进制文件显示“无法预览 diff”。
7. 截断 diff 显示“内容已截断”。
```

MVP 阶段不需要 Monaco，直接使用 `<pre>` 或自定义行组件即可。

---

### 10.4 挂载位置

修改：

```txt
packages/views/chat/components/chat-message-list.tsx
packages/views/chat/components/assistant-message.tsx
```

推荐挂载方式：

```tsx
<AssistantMessage message={message} isPending={isPending} />

{message.task_id && (
  <FileChangesPanel
    sessionId={sessionId}
    taskId={message.task_id}
  />
)}
```

如果 `AssistantMessage` 当前拿不到 `sessionId`，就在 `ChatMessageListProps` 中增加：

```ts
sessionId: string;
```

然后逐层传入。

---

## 11. 任务一验收标准

```txt
1. Agent 修改一个文件后，assistant 回复下方出现文件变更卡片。
2. Agent 修改多个文件后，卡片能列出所有文件。
3. 每个文件展示 change_type、+N、-M。
4. 点击文件可以展开 unified diff。
5. 新建文件只显示新增行。
6. 删除文件只显示删除行。
7. 二进制文件不会导致页面崩溃。
8. 大 diff 不会导致前端卡死。
9. WebSocket 推送后页面自动刷新。
10. 用户可以把某个 file_change 标记为 accepted / rejected。
```

---

# 第三部分：任务二：支持版本历史

## 12. 任务目标

用户可以查看当前 Chat Session 内某个文件的演进历史。

需要支持：

```txt
1. 查看当前 Session 中所有被修改过的文件。
2. 点击文件后查看该文件的版本列表。
3. 点击某个版本后查看完整文件内容。
4. 选择两个版本进行 diff 对比。
5. 从 Diff 视图跳转到对应文件的历史。
```

注意：这里的版本历史是 **当前 Chat Session 内版本历史**，不是完整 Git 历史。

---

## 13. 后端实现

### 13.1 数据来源

版本历史主要来自：

```txt
file_snapshot
```

辅助信息来自：

```txt
file_change
change_set
```

### 13.2 后端 API

```txt
GET /api/chat/sessions/{sessionId}/changed-files
GET /api/chat/sessions/{sessionId}/files/history?path={filePath}
GET /api/chat/sessions/{sessionId}/file-snapshots/{snapshotId}
GET /api/chat/sessions/{sessionId}/files/diff?from={snapshotId1}&to={snapshotId2}
```

---

### 13.3 changed files 查询逻辑

查询当前 session 内所有被修改过的文件，返回每个文件最新版本：

```sql
SELECT
    file_path,
    MAX(version_number) AS latest_version_number,
    COUNT(*) AS total_versions,
    MAX(created_at) AS last_changed_at
FROM file_snapshot
WHERE chat_session_id = $1
GROUP BY file_path
ORDER BY last_changed_at DESC;
```

实际实现中，还要返回 `latest_snapshot_id`。

---

### 13.4 文件历史查询逻辑

```sql
SELECT *
FROM file_snapshot
WHERE chat_session_id = $1
  AND file_path = $2
ORDER BY version_number ASC;
```

---

### 13.5 两版本 diff 查询逻辑

```txt
1. 根据 fromSnapshotId 读取 from content。
2. 根据 toSnapshotId 读取 to content。
3. 校验两个 snapshot 属于同一个 session。
4. 校验文件非 binary。
5. 调用 codediff.GenerateUnifiedDiff。
6. 返回 diff_content。
```

---

## 14. 前端实现

### 14.1 新增组件

```txt
packages/views/chat/components/changed-files-list.tsx
packages/views/chat/components/file-history-panel.tsx
packages/views/chat/components/file-version-timeline.tsx
packages/views/chat/components/file-version-picker.tsx
packages/views/chat/components/file-content-viewer.tsx
```

---

### 14.2 `ChangedFilesList`

Props：

```ts
interface ChangedFilesListProps {
  sessionId: string;
}
```

职责：

```txt
1. 调用 listChangedFiles(sessionId)。
2. 展示当前 Session 内所有变更过的文件。
3. 显示 latest version、total changes、last changed time。
4. 点击某个文件后打开 FileHistoryPanel。
```

UI 示例：

```txt
已变更文件

src/auth/login.ts          v3    修改 4 次
src/auth/types.ts          v1    新建
src/auth/legacy.ts         v2    已删除
```

---

### 14.3 `FileHistoryPanel`

Props：

```ts
interface FileHistoryPanelProps {
  sessionId: string;
  filePath: string;
}
```

职责：

```txt
1. 查询 file history。
2. 展示 v1、v2、v3 时间线。
3. 点击某个版本后加载 snapshot。
4. 展示该版本完整代码。
5. 支持选择两个版本进行 diff。
```

UI 示例：

```txt
src/auth/login.ts

版本历史
● v3  当前版本   task abc   +12 -3
● v2            task def   +4  -1
● v1            task ghi   新建文件

对比版本：
From: v1
To:   v3
[查看 Diff]
```

---

### 14.4 `FileContentViewer`

Props：

```ts
interface FileContentViewerProps {
  sessionId: string;
  snapshot: FileSnapshot;
  enableSelection?: boolean;
}
```

职责：

```txt
1. 展示只读代码。
2. 显示行号。
3. 支持代码复制。
4. 支持代码选中。
5. 为任务三的“对话式局部修改”提供选区能力。
```

MVP 实现建议：

```txt
1. 使用普通 div/pre 渲染。
2. 每一行加 data-line-number。
3. 不引入 Monaco，降低复杂度。
```

示例：

```tsx
<div className="code-viewer">
  {lines.map((line, index) => (
    <div
      key={index}
      data-line-number={index + 1}
      className="code-line"
    >
      <span className="line-number">{index + 1}</span>
      <span className="line-content">{line}</span>
    </div>
  ))}
</div>
```

---

## 15. 版本历史入口设计

### 15.1 入口一：聊天页面侧栏

在聊天页面增加：

```txt
已变更文件
```

点击打开 `ChangedFilesList`。

### 15.2 入口二：Diff 文件行

在 `FileChangeSummaryRow` 中增加：

```txt
[历史]
```

点击后直接打开对应文件的 `FileHistoryPanel`。

---

## 16. 任务二验收标准

```txt
1. 当前 Session 中被 Agent 修改过的文件能出现在 ChangedFilesList。
2. 同一个文件多次修改后，能看到 v1、v2、v3。
3. 点击任意版本，能看到该版本完整源码。
4. 选择两个版本后，能看到它们之间的 diff。
5. 从 Diff 视图点击“历史”，能跳转到对应文件历史。
6. 文件历史不会混入其他 Chat Session 的数据。
7. 二进制文件显示不可预览提示。
8. 超大文件显示截断提示。
```

---

# 第四部分：任务三：对话式局部修改

## 17. 任务目标

用户在文件内容视图中选中一段代码，然后在聊天输入框中描述修改要求。发送后，系统把选区上下文和用户指令一起发送给 Agent。

用户体验：

```txt
1. 用户打开某文件的某个版本。
2. 用户拖选 L12-L18 的代码。
3. ChatInput 上方出现引用卡片：src/auth/login.ts : L12-L18。
4. 用户输入：“把这里的密码校验改成 bcrypt”。
5. 发送消息。
6. Agent 收到完整上下文：文件路径、版本号、行号范围、选中代码、用户要求。
7. Agent 修改代码。
8. daemon 采集真实 diff。
9. 前端展示新的 Diff 视图和版本历史。
```

---

## 18. 实现策略

MVP 不做 AST 级自动 patch，也不直接在前端改文件。

推荐方式：

```txt
选中代码 -> 构造结构化上下文 -> 注入用户消息 -> Agent 执行 -> daemon 采集真实 diff
```

这样最稳，因为：

```txt
1. 不依赖前端直接写文件。
2. 不需要一开始做 AST patch。
3. Agent 能理解自然语言和代码上下文。
4. 最终变更仍然由真实 git diff 验证。
```

---

## 19. 前端实现

### 19.1 新增文件

```txt
packages/views/chat/hooks/use-code-selection.ts
packages/views/chat/components/selected-code-badge.tsx
packages/views/chat/utils/build-message-with-selection.ts
```

修改：

```txt
packages/views/chat/components/file-content-viewer.tsx
packages/views/chat/components/chat-input.tsx
packages/views/chat/components/chat-window.tsx
packages/core/chat/store.ts
```

---

### 19.2 `use-code-selection`

职责：

```txt
1. 监听 mouseup 事件。
2. 判断选区是否在 FileContentViewer 内。
3. 计算 startLine / endLine。
4. 获取 selectedText。
5. 写入 selectedCodeBySession。
```

推荐实现方式：

```txt
1. FileContentViewer 每一行加 data-line-number。
2. mouseup 后读取 window.getSelection()。
3. 从 selection.anchorNode / focusNode 向上查找最近的 data-line-number。
4. 得到 startLine 和 endLine。
5. selectedText 直接用 selection.toString()。
```

---

### 19.3 `SelectedCodeBadge`

Props：

```ts
interface SelectedCodeBadgeProps {
  context: SelectedCodeContext;
  onClear: () => void;
}
```

UI 示例：

```txt
📎 src/auth/login.ts : L12-L18    [清除]
```

职责：

```txt
1. 显示选中文件路径。
2. 显示行号范围。
3. 提供清除按钮。
4. 可展开预览选中代码。
```

---

### 19.4 ChatInput 集成

如果 `ChatInput` 已经支持 `topSlot`，直接传入：

```tsx
topSlot={
  selectedCode ? (
    <SelectedCodeBadge
      context={selectedCode}
      onClear={() => setSelectedCodeContext(sessionId, null)}
    />
  ) : null
}
```

---

## 20. 消息构造格式

新增工具函数：

```txt
packages/views/chat/utils/build-message-with-selection.ts
```

函数签名：

```ts
export function buildMessageWithSelection(
  userMessage: string,
  selectedCode: SelectedCodeContext | null
): string
```

无选区时：

```txt
直接返回 userMessage。
```

有选区时，构造：

````md
<!-- code-selection:
{
  "file": "src/auth/login.ts",
  "snapshot_id": "xxx",
  "version": 3,
  "lines": "12-18"
}
-->

用户选中了以下代码片段，希望你围绕该片段进行局部修改。

文件：src/auth/login.ts
版本：v3
行号：L12-L18

```ts
const passwordValid = user.password === input.password;
if (!passwordValid) {
  throw new Error("Invalid password");
}
```

用户要求：
把这里的密码校验改成 bcrypt
````

---

## 21. 发送流程

```txt
1. 用户选中代码。
2. Zustand 中保存 selectedCodeContext。
3. ChatInput 展示 SelectedCodeBadge。
4. 用户输入修改要求。
5. 点击发送。
6. 发送前调用 buildMessageWithSelection。
7. 把增强后的 message 发送给后端。
8. 清空 selectedCodeContext。
9. Agent 执行修改。
10. daemon 采集真实 diff。
11. 前端刷新 Diff 视图和版本历史。
```

---

## 22. 任务三验收标准

```txt
1. 用户能在 FileContentViewer 中选中代码。
2. 系统能正确识别选区起止行号。
3. ChatInput 上方能显示选区引用卡片。
4. 点击清除后引用卡片消失。
5. 发送消息时能自动注入文件路径、版本号、行号、代码片段。
6. 发送后自动清空选区。
7. Agent 能基于选中代码完成局部修改。
8. 修改完成后，Diff 视图能展示真实变化。
9. 版本历史能生成新的文件版本。
```

---

# 第五部分：开发顺序 Plan

## 23. Phase 0：确认本地项目结构

执行：

```bash
ls
ls server
ls packages
ls server/migrations | sort | tail -20
```

确认：

```txt
1. server 目录结构。
2. packages/views/chat 组件位置。
3. packages/core API 和 types 位置。
4. migration 最新编号。
5. daemon 目录结构。
```

---

## 24. Phase 1：公共数据底座

任务：

```txt
1. 新增 change_set 表。
2. 新增 file_change 表。
3. 新增 file_snapshot 表。
4. 新增 sqlc 查询。
5. 生成 sqlc。
6. 写最小数据库测试。
```

产物：

```txt
server/migrations/0xx_code_artifacts.up.sql
server/migrations/0xx_code_artifacts.down.sql
server/pkg/db/queries/change_set.sql
server/pkg/db/queries/file_change.sql
server/pkg/db/queries/file_snapshot.sql
```

完成标准：

```txt
可以在测试中创建 change_set，并写入多个 file_change 和 file_snapshot。
```

---

## 25. Phase 2：Diff 工具包

任务：

```txt
1. 实现 GenerateUnifiedDiff。
2. 实现 CountLineChanges。
3. 实现 DetectChangeType。
4. 实现路径 normalize。
5. 实现 binary 判断。
6. 实现大 diff 截断。
7. 写单元测试。
```

产物：

```txt
server/pkg/codediff/diff.go
server/pkg/codediff/diff_test.go
```

完成标准：

```txt
create / modify / delete / rename 文件都能生成正确 diff，行数统计正确。
```

---

## 26. Phase 3：daemon 变更采集

任务：

```txt
1. task 开始前记录 base_sha。
2. task 结束后执行 git status。
3. task 结束后执行 git diff --patch。
4. 处理 untracked 文件。
5. 读取 old_content / new_content。
6. 构造 change_set payload。
7. 上报 server。
```

产物：

```txt
daemon/internal/worktree/git_state.go
daemon/internal/worktree/change_collector.go
daemon/internal/worktree/file_snapshot.go
daemon/internal/api/report_change_set.go
```

完成标准：

```txt
Agent 修改文件后，daemon 能采集并上报真实变更，而不是只依赖 tool_use。
```

---

## 27. Phase 4：server 接收并持久化 change_set

任务：

```txt
1. 新增 POST /api/daemon/tasks/{taskId}/change-set。
2. 校验 task 和 session。
3. 创建 change_set。
4. 创建 old/new snapshots。
5. 创建 file_changes。
6. 汇总 added / removed / files_changed。
7. 发送 WebSocket 事件。
```

产物：

```txt
server/internal/handler/daemon_change_set.go
server/internal/handler/daemon_change_set_test.go
```

完成标准：

```txt
数据库能看到 change_set、file_change、file_snapshot 三类数据。
```

---

## 28. Phase 5：前端公共核心层

任务：

```txt
1. 新增 ChangeSet / FileChange / FileSnapshot 类型。
2. 新增 SelectedCodeContext 类型。
3. 新增 API client 方法。
4. 新增 React Query keys。
5. 新增 Zustand 状态。
6. 接入 WebSocket cache invalidation。
```

产物：

```txt
packages/core/types/chat.ts
packages/core/types/events.ts
packages/core/api/client.ts
packages/core/chat/queries.ts
packages/core/chat/store.ts
packages/core/realtime/use-realtime-sync.ts
```

完成标准：

```txt
前端能通过 API 读取某个 task 的 change_set。
```

---

## 29. Phase 6：任务一 Diff 视图

任务：

```txt
1. 实现 FileChangesPanel。
2. 实现 FileChangeSummaryRow。
3. 实现 CodeDiffView。
4. 实现 FileChangeReviewActions。
5. 在 AssistantMessage 下方挂载 FileChangesPanel。
6. 处理 loading / empty / error。
7. 处理 binary / truncated。
```

产物：

```txt
packages/views/chat/components/file-changes-panel.tsx
packages/views/chat/components/file-change-summary-row.tsx
packages/views/chat/components/code-diff-view.tsx
packages/views/chat/components/file-change-review-actions.tsx
```

完成标准：

```txt
Assistant 回复下方能看到本次任务改了哪些文件，并能展开查看 diff。
```

---

## 30. Phase 7：任务二 版本历史

任务：

```txt
1. 实现 ChangedFilesList。
2. 实现 FileHistoryPanel。
3. 实现 FileVersionTimeline。
4. 实现 FileVersionPicker。
5. 实现 FileContentViewer。
6. 在聊天页面加“已变更文件”入口。
7. 在 FileChangeSummaryRow 加“历史”入口。
8. 实现两个 snapshot 的 diff 对比。
```

产物：

```txt
packages/views/chat/components/changed-files-list.tsx
packages/views/chat/components/file-history-panel.tsx
packages/views/chat/components/file-version-timeline.tsx
packages/views/chat/components/file-version-picker.tsx
packages/views/chat/components/file-content-viewer.tsx
```

完成标准：

```txt
用户能打开某文件，查看它在当前 Session 内的 v1、v2、v3，并比较任意两个版本。
```

---

## 31. Phase 8：任务三 对话式局部修改

任务：

```txt
1. FileContentViewer 支持行号和文本选择。
2. 实现 use-code-selection。
3. 实现 SelectedCodeBadge。
4. ChatInput topSlot 展示引用卡片。
5. 实现 buildMessageWithSelection。
6. 发送后清空 selection。
```

产物：

```txt
packages/views/chat/hooks/use-code-selection.ts
packages/views/chat/components/selected-code-badge.tsx
packages/views/chat/utils/build-message-with-selection.ts
```

完成标准：

```txt
用户选中代码并输入修改要求后，Agent 下一轮能收到选中的代码片段和修改要求。
```

---

## 32. Phase 9：产品化与测试收尾

任务：

```txt
1. review_status 完整接入。
2. loading / empty / error 状态补齐。
3. binary 文件提示。
4. truncated diff 提示。
5. 权限校验测试。
6. 大文件测试。
7. 多文件测试。
8. 多次修改同一文件测试。
9. 并发 task 修改同一文件测试。
10. i18n 文案整理。
```

完成标准：

```txt
功能可稳定演示，不依赖手工刷新，不会因大文件或特殊文件导致页面崩溃。
```

---

# 第六部分：文件变更清单

## 33. 后端新增文件

```txt
server/migrations/0xx_code_artifacts.up.sql
server/migrations/0xx_code_artifacts.down.sql

server/pkg/db/queries/change_set.sql
server/pkg/db/queries/file_change.sql
server/pkg/db/queries/file_snapshot.sql

server/pkg/codediff/diff.go
server/pkg/codediff/diff_test.go

server/internal/handler/code_artifacts.go
server/internal/handler/code_artifacts_test.go
server/internal/handler/daemon_change_set.go
server/internal/handler/daemon_change_set_test.go
```

## 34. 后端修改文件

```txt
server/cmd/server/router.go
server/pkg/protocol/events.go
server/pkg/protocol/messages.go
server/go.mod
```

## 35. daemon 新增或修改文件

具体路径按 Multica 当前 daemon 目录结构调整，逻辑上包括：

```txt
daemon/internal/worktree/git_state.go
daemon/internal/worktree/change_collector.go
daemon/internal/worktree/file_snapshot.go
daemon/internal/api/report_change_set.go
```

## 36. 前端核心新增或修改文件

```txt
packages/core/types/chat.ts
packages/core/types/events.ts
packages/core/api/client.ts
packages/core/chat/queries.ts
packages/core/chat/store.ts
packages/core/realtime/use-realtime-sync.ts
```

## 37. 前端视图新增文件

```txt
packages/views/chat/components/code-diff-view.tsx
packages/views/chat/components/file-changes-panel.tsx
packages/views/chat/components/file-change-summary-row.tsx
packages/views/chat/components/file-change-review-actions.tsx

packages/views/chat/components/changed-files-list.tsx
packages/views/chat/components/file-history-panel.tsx
packages/views/chat/components/file-version-timeline.tsx
packages/views/chat/components/file-version-picker.tsx
packages/views/chat/components/file-content-viewer.tsx

packages/views/chat/components/selected-code-badge.tsx
packages/views/chat/hooks/use-code-selection.ts
packages/views/chat/utils/build-message-with-selection.ts
```

## 38. 前端视图修改文件

```txt
packages/views/chat/components/chat-message-list.tsx
packages/views/chat/components/assistant-message.tsx
packages/views/chat/components/chat-window.tsx
packages/views/chat/components/chat-input.tsx
packages/views/package.json
```

---

# 第七部分：关键风险与处理方案

## 39. 风险一：daemon 无法确定工作区路径

处理：

```txt
1. task 创建时明确绑定 repo/worktree。
2. daemon 上报 change_set 时必须带 worktree_path。
3. server 只保存路径元信息，不直接访问 daemon 文件系统。
```

---

## 40. 风险二：未追踪新文件被漏掉

处理：

```txt
必须额外执行：

git ls-files --others --exclude-standard
```

然后把这些文件作为 `create` 类型处理。

---

## 41. 风险三：大文件和二进制文件导致性能问题

处理：

```txt
1. 超过 maxBytes 的文件不保存全文。
2. 超过 maxLines 的 diff 截断。
3. binary 文件只保存路径、大小、change_type。
4. 前端显示“二进制文件无法预览”。
```

---

## 42. 风险四：多个 task 并发修改同一文件

处理：

```txt
1. file_snapshot version_number 在事务中分配。
2. 查询 latest version 时加锁。
3. 唯一索引保证 session + file_path + version_number 不重复。
4. 冲突时重试分配 version_number。
```

---

## 43. 风险五：文件路径安全

处理：

```txt
1. 所有 file_path 必须 normalize。
2. 禁止绝对路径。
3. 禁止 ../。
4. server 只接受 repo root 下的相对路径。
```

---

## 44. 风险六：版本历史和 Git 历史混淆

处理：

产品文案明确使用：

```txt
当前会话内版本历史
```

不要写成：

```txt
Git 历史
```

后续需要真正 Git 历史时，再接入 `git log`、branch、commit、PR。

---

# 第八部分：最终 MVP 边界

## 45. MVP 包含

```txt
1. daemon 采集真实 git diff。
2. server 保存 change_set / file_change / file_snapshot。
3. assistant 回复下方显示 Diff 视图。
4. Session 页面显示已变更文件。
5. 文件历史支持查看完整版本。
6. 文件内容视图支持选中代码。
7. ChatInput 支持选区引用卡片。
8. 发送时注入选中代码。
9. 修改完成后自动生成新的 Diff 和版本历史。
```

## 46. MVP 不包含

```txt
1. 自动应用 patch。
2. AST 级局部编辑。
3. Monaco 编辑器。
4. Git commit 可视化历史。
5. 创建 PR。
6. 多分支管理。
7. 跨 Session 文件历史。
8. 自动回滚。
```

---

# 第九部分：最终总览

## 47. 三个任务与核心数据关系

```txt
任务一：Diff 视图
  数据来源：change_set + file_change
  核心组件：FileChangesPanel + CodeDiffView
  目标：看清楚某次 Agent task 改了什么

任务二：版本历史
  数据来源：file_snapshot + file_change
  核心组件：ChangedFilesList + FileHistoryPanel + FileContentViewer
  目标：看清楚某个文件在当前 Session 内如何变化

任务三：对话式局部修改
  数据来源：file_snapshot + SelectedCodeContext
  核心组件：FileContentViewer + SelectedCodeBadge + ChatInput
  目标：选中代码后，用聊天方式让 Agent 做局部修改
```

## 48. 最终推荐实现路线

```txt
1. 先做公共数据底座。
2. 再让 daemon 能采集真实 git diff。
3. 再让 server 能持久化 change_set。
4. 再做任务一 Diff 视图。
5. 再做任务二版本历史。
6. 最后做任务三对话式局部修改。
```

## 49. 最终判断

这三个需求都能实现，且非常适合基于 Multica 做二次开发。

最关键的工程判断是：

```txt
不要把文件变更追踪建立在 tool_use 解析上，
而要建立在 daemon worktree 的真实 git diff / 文件快照上。
```

这样实现后，系统具备稳定的闭环：

```txt
用户提出需求
  -> Agent 修改代码
  -> daemon 采集真实变更
  -> server 保存代码产物
  -> 前端展示 Diff / History
  -> 用户选中代码继续局部修改
  -> 进入下一轮 Agent 修改
```

这就是围绕三个任务划分后的完整 Plan。
