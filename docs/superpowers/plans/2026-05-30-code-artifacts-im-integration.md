# Multica Code Artifacts × IM Chat Integration Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans. Steps use checkbox (`- [x]`) syntax for tracking.
>
> **Prerequisite plan:** [`2026-05-26-chat-redesign.md`](./2026-05-26-chat-redesign.md) (PR1–PR9 IM-first chat) must already be merged/applied.
>
> **Source reference:** Multica 主仓 commit `efacd09a` + `f634fe6d`，以及 `docs/CODE_ARTIFACT_THREE_TASKS_PR_SUMMARY.zh-CN.md`。

**Goal:** 在 **保留 mulAgent IM 群聊/单聊全部能力**（PR1–PR9）的前提下，接入 **Code Artifact Layer**，实现：

1. **任务一 — Diff 视图**：assistant 回复下方展示文件变更卡片（+N −M、unified diff、双段对比）
2. **任务二 — 版本历史**：Session 内 per-file 版本链，可查看全文与两版本 diff
3. **任务三 — 对话式局部修改**：文件内容视图选区 → 输入框引用卡片 → 结构化注入 user message

**Architecture:** Daemon workdir baseline/git diff → Server `change_set` / `file_change` / `file_snapshot` → WebSocket → IM 聊天 UI。**不替换** PR9 的 `artifact_summary` 系统消息；两者共存。

**Tech Stack:** 与 chat-redesign 相同（Next.js、TanStack Query、Go Chi、sqlc、PostgreSQL、daemon WebSocket）。

---

## 与 PR9 Artifact 的关系（必读）

| 能力 | PR9（已有） | Code Artifacts（本计划） |
|------|------------|-------------------------|
| 触发范围 | 仅 `IsExecutionStep` 群聊步骤 | **所有**带 `chat_session_id` 的完成任务 |
| 数据来源 | `filepath.Walk` + mtime/size 启发式 | baseline 快照 + git diff + 全文 snapshot |
| 存储 | `chat_execution_step.artifact_summary` JSONB | `change_set` / `file_change` / `file_snapshot` 表 |
| UI | 居中 `ArtifactSummaryCard` 系统消息 | assistant 下方 `FileChangesPanel` + 版本历史面板 |
| Diff 详情 | 无 | unified diff、相对上次/相对最初、accept/reject |

**共存策略：**

- PR9 卡片继续服务 **Orchestrator 步骤流**（群聊步骤完成时的轻量摘要）。
- Code Artifacts 服务 **所有 IM 对话**（单聊 + 群聊）中 agent 改文件的完整 diff/历史/选区。
- 长期可在 `ArtifactSummaryCard` 加「查看完整 Diff」跳转到 `FileChangesPanel`（可选 PR13）。

---

## Fixed Product Decisions

- Diff 卡片挂在 **assistant 消息气泡下方**（需 `message.task_id` + IM 线程传入 `sessionId`）。
- 版本历史通过 Diff 卡片「查看历史」或（可选）侧栏 `ChangedFilesList` 打开。
- 选区修改主场景：**FileHistoryPanel / FileContentViewer** 内拖选 → `SelectedCodeBadge` → 发送。
- 拒绝变更会触发 daemon **workdir 撤回**（与主仓行为一致）。
- Migration 编号：**105**（mulAgent 在 104 之后）。
- `runGit` 与 mulAgent PR8 `revision.go` 冲突：changeset 内函数命名为 **`runGitRepo`**。

---

## PR Order

| PR | Title | Key Deliverables | Status |
|----|-------|------------------|--------|
| 10 | Code Artifact Backend | migration 105、sqlc、handler、router、WS 事件、daemon 上报 | ✅ Implemented |
| 11 | Diff View + Version History UI | FileChangesPanel、FileHistoryPanel、IM 消息列表集成 | ✅ Implemented |
| 12 | Conversational Code Selection | useCodeSelection、SelectedCodeBadge、buildMessageWithSelection、单聊/群聊 send 集成 | ✅ Implemented |

---

## PR 10: Code Artifact Backend

**Status:** ✅ Implemented and Go-tested.

### Files

**Create:**
- `server/migrations/105_code_artifacts.up.sql`
- `server/migrations/105_code_artifacts.down.sql`
- `server/pkg/db/queries/change_set.sql`
- `server/pkg/db/queries/file_change.sql`
- `server/pkg/db/queries/file_snapshot.sql`
- `server/internal/handler/code_artifacts.go`
- `server/internal/daemon/baseline.go`
- `server/internal/daemon/changeset.go`（`runGitRepo` 命名）
- `server/internal/daemon/revert.go`

**Modify:**
- `server/cmd/server/router.go` — daemon + chat session 路由
- `server/pkg/protocol/events.go` / `messages.go`
- `server/internal/daemonws/hub.go` — `NotifyFileChangeRevert`
- `server/internal/daemon/wakeup.go` — revert WS handler
- `server/internal/daemon/client.go` — `ReportChangeSet`
- `server/internal/daemon/types.go` — `TaskStartBaseline`
- `server/internal/daemon/daemon.go` — baseline capture + `collectAndReportChangeSet`
- `server/pkg/db/generated/*.sql.go` + `models.go`

### API Routes

**Daemon:**
```
POST /api/daemon/tasks/{taskId}/change-set
```

**Chat session (user auth):**
```
GET  /api/chat/sessions/{sessionId}/change-sets?task_id=
GET  /api/chat/sessions/{sessionId}/change-sets/{changeSetId}/file-changes
GET  /api/chat/sessions/{sessionId}/changed-files
GET  /api/chat/sessions/{sessionId}/files/history?path=
GET  /api/chat/sessions/{sessionId}/files/diff?from=&to=
GET  /api/chat/sessions/{sessionId}/file-snapshots/{snapshotId}
GET  /api/chat/sessions/{sessionId}/file-changes/{fileChangeId}/diff?compare=original|incremental
PATCH /api/chat/sessions/{sessionId}/file-changes/{fileChangeId}/review
```

### Daemon 集成要点

```go
// runTask 开始前
CaptureWorkdirBaseline(env.WorkDir)

// handleTask 完成后（reportTaskResult 之后，保留 attachArtifactSummary）
if result.Status == "completed" && result.WorkDir != "" && task.ChatSessionID != "" {
    collectAndReportChangeSet(ctx, d.client, task, result.WorkDir, result.BaseSHA, result.TaskStartBaseline, taskLog)
}
```

### Acceptance

- [x] Migration 105 定义三张表
- [x] Daemon 上报后 DB 有 `change_set` / `file_change` / `file_snapshot`
- [x] WS 广播 `change_set:created`
- [x] reject 时 daemon 收到 revert 并恢复 workdir
- [x] `go test ./internal/daemon/...` 通过
- [x] `go build ./cmd/server` 通过

### Verification

```bash
cd server
go test ./internal/daemon/... -count=1
go build -o /dev/null ./cmd/server
```

**DB 探针（任务完成后）：**
```sql
SELECT id, task_id, total_files_changed, status FROM change_set ORDER BY created_at DESC LIMIT 3;
SELECT file_path, change_type, lines_added, lines_removed FROM file_change ORDER BY created_at DESC LIMIT 5;
```

**Daemon log：**
```
changeset: reported successfully
```

---

## PR 11: Diff View + Version History（IM UI）

**Status:** ✅ Implemented.

### Files

**Create（从 multica 主仓移植）：**
- `packages/views/chat/components/file-changes-panel.tsx`
- `packages/views/chat/components/file-change-summary-row.tsx`
- `packages/views/chat/components/file-change-review-actions.tsx`
- `packages/views/chat/components/code-diff-view.tsx`
- `packages/views/chat/components/file-history-panel.tsx`
- `packages/views/chat/components/file-content-viewer.tsx`
- `packages/views/chat/components/changed-files-list.tsx`（可选侧栏入口）

**Modify（IM 集成点）：**
- `packages/views/chat/components/chat-message-list.tsx`
  - assistant 分支外包一层，挂载 `FileChangesPanel`
  - 条件：`!isPending && message.task_id && sessionId`
- `packages/views/chat/components/direct-chat-thread.tsx`
- `packages/views/chat/components/group-chat-thread.tsx`
  - 当 `activeFileHistory` 打开时渲染 `FileHistoryPanel`

**Core：**
- `packages/core/types/chat.ts` — artifact 类型
- `packages/core/api/client.ts` — list/get/patch 方法
- `packages/core/chat/queries.ts` — `codeArtifactsKeys` + options
- `packages/core/chat/store.ts` — `activeFileHistoryBySession`
- `packages/core/realtime/use-realtime-sync.ts` — invalidate on WS
- `packages/core/daemon/revert-local.ts`
- `packages/core/package.json` — export revert-local

### IM 挂载示意

```
DirectChatThread / GroupChatThread
  └─ ChatMessageList (sessionId 已传入)
       └─ MessageBubble (assistant)
            ├─ AssistantMessage（原有 PR4.5/PR5 气泡）
            └─ FileChangesPanel（本 PR）← task_id 驱动
```

群聊 assistant 带 `agent_id` 头像；Diff 卡片在气泡**下方**，与 PR9 居中系统卡片**不冲突**。

### 任务一验证（Diff）

1. 打开 `/{workspaceSlug}/chat`，进入单聊
2. 发消息让 agent 创建/修改文件
3. assistant 回复下方出现 **「文件变更」** 折叠卡片
4. 展开文件行 → 看到「相对上一次的更改」「相对最初文件的更改」
5. 点击 ✓/✗ 测试 accept/reject

### 任务二验证（版本历史）

1. 在 Diff 卡片某文件行点击 **查看历史**
2. 打开 `FileHistoryPanel`：左侧版本时间线，右侧文件内容
3. 选择两个版本 → 查看 diff

---

## PR 12: Conversational Code Selection

**Status:** ✅ Implemented.

### Files

**Create:**
- `packages/views/chat/hooks/use-code-selection.ts`
- `packages/views/chat/hooks/use-code-selection.test.ts`
- `packages/views/chat/utils/build-message-with-selection.ts`
- `packages/views/chat/utils/build-message-with-selection.test.ts`
- `packages/views/chat/components/selected-code-badge.tsx`

**Modify:**
- `packages/views/chat/components/file-content-viewer.tsx` — 集成 `useCodeSelection`
- `packages/views/chat/components/direct-chat-thread.tsx`
- `packages/views/chat/components/group-chat-thread.tsx`
  - `handleSend` 调用 `buildMessageWithSelection`
  - `ChatInput` 的 `topSlot` 渲染 `SelectedCodeBadge`
  - 发送成功后 `setSelectedCodeContext(sessionId, null)`

**Core:**
- `packages/core/chat/store.ts` — `selectedCodeBySession`

### 注入消息格式

```
<!-- code-selection:
{ "file": "...", "snapshot_id": "...", "version": N, "lines": "10-20" }
-->
用户选中了以下代码片段...
```

### 任务三验证（选区修改）

1. 从 Diff「查看历史」打开某版本文件内容
2. 拖选数行代码
3. 输入框上方出现 **SelectedCodeBadge**
4. 输入修改要求并发送
5. 数据库 `chat_message.content` 含 `<!-- code-selection:` 块

### Unit tests

```bash
pnpm --filter @multica/views test -- chat/hooks/use-code-selection.test.ts chat/utils/build-message-with-selection.test.ts
```

---

## 部署（mulAgent 自托管）

```bash
cd ~/multica_v1/mulAgent
make selfhost-build    # 或 docker compose -f docker-compose.selfhost.yml -f docker-compose.selfhost.build.yml up -d --build

cd server && go install ./cmd/multica
multica daemon restart
```

**必须用本地 build 镜像**（`multica-backend:dev` + `multica-web:dev`），不要用 `make selfhost` 拉 GHCR 旧版。

---

## Browser Console 验证（登录后于 /chat 页执行）

```js
const workspaceSlug = "YOUR_SLUG";
const sessionId = "YOUR_SESSION_UUID";
const taskId = "YOUR_TASK_UUID";
const csrfToken = document.cookie.match(/(?:^|; )multica_csrf=([^;]+)/)?.[1] ?? "";

async function apiFetch(path, options = {}) {
  const headers = {
    "X-Workspace-Slug": workspaceSlug,
    "X-CSRF-Token": csrfToken,
    ...(options.body ? { "Content-Type": "application/json" } : {}),
  };
  const response = await fetch(path, { credentials: "include", ...options, headers });
  const body = await response.json().catch(() => null);
  console.log(options.method ?? "GET", path, response.status, body);
  return { status: response.status, body };
}

// 1. 按 task 查 change sets
await apiFetch(`/api/chat/sessions/${sessionId}/change-sets?task_id=${taskId}`);

// 2. 查 session 内已变更文件列表
await apiFetch(`/api/chat/sessions/${sessionId}/changed-files`);

// 3. 查某文件历史
await apiFetch(`/api/chat/sessions/${sessionId}/files/history?path=${encodeURIComponent("readme.txt")}`);
```

---

## 迁移到新 fork 的 Agent Prompt

```text
请阅读 docs/superpowers/plans/2026-05-30-code-artifacts-im-integration.md，
在已具备 2026-05-26-chat-redesign PR1-PR9 的代码库上实现 PR10-PR12。

要求：
1. 保留 PR9 artifact_summary 与 IM 群聊/单聊全部行为
2. Diff 挂在 assistant 消息下（chat-message-list），不是替换 ArtifactSummaryCard
3. 单聊与群聊 direct-chat-thread / group-chat-thread 都要支持版本历史面板与选区发送
4. changeset.go 内 git  helper 命名为 runGitRepo，避免与 revision.go 的 runGit 冲突
5. 完成后 go test ./internal/daemon/... 与 views 单测
```

---

## 已知问题 / 后续可选

| 项 | 说明 |
|----|------|
| `pnpm install` | mulAgent 根目录若 electron postinstall 失败，可在 `packages/views` 单独装依赖跑 vitest |
| `sqlc` | 环境无 sqlc 时从 multica 主仓复制 generated 文件并手动合并 `models.go` |
| PR13（已实现） | 群聊 `artifact_summary` 卡片在 agent 无文字回复时挂载 `FileChangesPanel`（metadata 含 `task_id`） |
| PR14（可选） | `ChatShell` 侧栏增加 `ChangedFilesList` 常驻入口 |
| `BaseSHA` | mulAgent execenv 暂无 `BaseSHA` 字段；无 git 时 baseline diff 仍可用 |

---

## 变更文件总览（PR10–12）

<details>
<summary>Server / Daemon（点击展开）</summary>

```
server/migrations/105_code_artifacts.{up,down}.sql
server/pkg/db/queries/{change_set,file_change,file_snapshot}.sql
server/pkg/db/generated/{change_set,file_change,file_snapshot}.sql.go
server/pkg/db/generated/models.go
server/internal/handler/code_artifacts.go
server/cmd/server/router.go
server/pkg/protocol/{events,messages}.go
server/internal/daemonws/hub.go
server/internal/daemon/{baseline,changeset,revert}*.go
server/internal/daemon/{client,types,daemon,wakeup}.go
```

</details>

<details>
<summary>Frontend（点击展开）</summary>

```
packages/core/types/{chat,events}.ts
packages/core/api/client.ts
packages/core/chat/{queries,store}.ts
packages/core/realtime/use-realtime-sync.ts
packages/core/daemon/revert-local.ts
packages/views/chat/components/file-*.tsx, code-diff-view.tsx, selected-code-badge.tsx
packages/views/chat/hooks/use-code-selection*.ts
packages/views/chat/utils/build-message-with-selection*.ts
packages/views/chat/components/{chat-message-list,direct-chat-thread,group-chat-thread}.tsx
```

</details>

---

*文档版本：2026-05-30 · mulAgent Code Artifacts × IM 集成*
