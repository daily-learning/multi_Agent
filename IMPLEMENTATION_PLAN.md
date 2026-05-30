# 📋 代码 Diff 视图、版本历史、对话式局部修改 — 最终实现计划

> 文档版本：2026-05-28 v3（基于对项目实际代码的核查与双文档交叉验证）  
> 三件功能相互独立、可分开验收，但共享同一张数据表和同一套 API。

---

## 📌 功能定义（必须分开理解）

| # | 功能 | 类比 | 用户看到什么 | 核心交互 |
|---|------|------|-------------|----------|
| **A** | **Diff 视图** | `git diff` | Agent 一次回复改了哪些文件；每个文件显示 **+N −M** 行数、红绿差异块 | 在聊天回复下方浏览变更，像看 PR diff |
| **B** | **版本历史** | `git log` + `git show` | 某文件在本 Session 内的版本时间线（v1→v2→v3），可点任意版本查看全文或两版本 diff | 按文件查历史，不是按消息查 |
| **C** | **对话式局部修改** | Cursor「Add to Chat」 | 在文件内容视图里拖选代码 → Chat Input 出现引用卡片 → 用自然语言描述怎么改 | 选中源码上下文，不是整文件重写 |

三者关系：
```
Agent 改文件
    ├─► A. Diff 视图     ← 展示「这次改了什么」（task 维度）
    ├─► B. 版本历史      ← 展示「这个文件以前长什么样」（file 维度）
    └─► C. 对话式修改    ← 用户选中一段代码，在聊天里描述局部改动（与 A/B 独立）
```

---

## ⚙️ 技术栈

| 层级 | 技术 | 说明 |
|------|------|------|
| 数据库 | PostgreSQL | sqlc 自动生成 ORM |
| 后端框架 | Go + Chi | HTTP 路由（已有 `server/cmd/server/router.go`） |
| Diff 生成 | `github.com/pmezard/go-difflib/difflib` | Go 端 unified diff（比 sergi/go-diff 更轻量） |
| Diff 解析 | `diff` npm 包 ^7.0.0 | 前端解析（可选，也可直接渲染 API 返回的 diff 字符串） |
| 前端框架 | Next.js + React | App Router（`apps/web`） |
| 状态管理 | Zustand | `packages/core/chat/store.ts` |
| 服务端状态 | React Query | `packages/core/chat/queries.ts` |
| WebSocket | gorilla/websocket | 实时推送（已有 `server/pkg/protocol/events.go`） |
| 代码展示 | 只读 `<pre>` + 行号 | MVP 不引入 Monaco；后续可加 `react-syntax-highlighter` |

---

## 🗃️ 数据层设计

### 表：`file_version`

**迁移文件编号：109**（当前仓库最新迁移为 `108_task_token`，下一个为 **109**）

```sql
-- server/migrations/109_file_versions.up.sql
CREATE TABLE file_version (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_session_id UUID        NOT NULL REFERENCES chat_session(id) ON DELETE CASCADE,
    task_id         UUID        REFERENCES agent_task_queue(id) ON DELETE SET NULL,
    file_path       TEXT        NOT NULL,
    change_type     TEXT        NOT NULL CHECK (change_type IN ('create', 'modify', 'delete')),
    content         TEXT,                          -- 该版本完整内容；delete 时可为 NULL
    diff_content    TEXT        NOT NULL DEFAULT '',  -- 相对上一版的 unified diff
    lines_added     INT         NOT NULL DEFAULT 0,   -- 功能 A 用，入库时由后端计算
    lines_removed   INT         NOT NULL DEFAULT 0,   -- 功能 A 用，入库时由后端计算
    version_number  INT         NOT NULL,
    review_status   TEXT        NOT NULL DEFAULT 'pending'
                    CHECK (review_status IN ('pending', 'accepted', 'rejected')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX idx_fv_session_path_ver
    ON file_version(chat_session_id, file_path, version_number);
CREATE INDEX idx_fv_session ON file_version(chat_session_id);
CREATE INDEX idx_fv_task    ON file_version(task_id);
CREATE INDEX idx_fv_path    ON file_version(chat_session_id, file_path);
```

**`lines_added / lines_removed` 设计说明：** 在后端写入时由 `pkg/diff.CountLineChanges(unifiedDiff)` 统计后直接存库，前端只展示 API 字段，无需重复计算。

### sqlc 查询（`server/pkg/db/queries/file_version.sql`）

| 查询名 | 用途 |
|--------|------|
| `CreateFileVersion` | 追踪器写入 |
| `ListFileVersionsByTask` | 功能 A：某次任务的变更列表 |
| `ListFileVersionsBySession` | 功能 B：某文件的版本历史（可按 `file_path` 筛选） |
| `GetFileVersionByID` | 功能 B/C：查看某版本的完整 `content` |
| `GetLatestFileVersion` | 追踪器：取上一版本内容用于 diff |
| `GetNextVersionNumber` | 追踪器：递增版本号 |
| `ListDistinctFilePathsInSession` | 侧栏「已变更文件」列表 |
| `UpdateFileVersionReviewStatus` | 可选：审阅标记 |

执行：`make sqlc && make migrate-up`

---

## 🛠️ 阶段规划

### P0 — 数据基础（1-2 天）

| 序号 | 任务 | 文件路径 |
|------|------|----------|
| P0.1 | 创建迁移文件（up） | `server/migrations/109_file_versions.up.sql` |
| P0.2 | 创建迁移文件（down） | `server/migrations/109_file_versions.down.sql` |
| P0.3 | 编写 sqlc 查询 | `server/pkg/db/queries/file_version.sql` |
| P0.4 | 生成 sqlc 代码 | 执行 `make sqlc && make migrate-up` |

**完成条件：** `file_version` 表创建成功，sqlc 代码生成无报错。

---

### P1 — 后端实现（3 天）

#### P1.1 — Diff 工具包

**新建** `server/pkg/diff/diff.go`

导出三个函数：
```
GenerateUnifiedDiff(old, new, path string) string
DetectChangeType(oldExists, newExists bool) string   // "create" / "modify" / "delete"
CountLineChanges(unifiedDiff string) (added, removed int)
```

依赖：`github.com/pmezard/go-difflib/difflib`（加入 `server/go.mod`）

**新建** `server/pkg/diff/diff_test.go`（单元测试）

#### P1.2 — HTTP Handler

**新建** `server/internal/handler/file_version.go`，实现以下端点：

| 方法 | 路径 | 查询参数 | 功能 | 对应 |
|------|------|----------|------|------|
| GET | `/{sessionId}/file-versions` | `task_id=` | 某次任务的变更列表 | A |
| GET | `/{sessionId}/file-versions` | `file_path=` | 某文件的版本历史 | B |
| GET | `/{sessionId}/file-versions/{versionId}` | — | 单版本完整内容 | B/C |
| GET | `/{sessionId}/file-versions/diff` | `file_path=&from=&to=` | 两版本对比 | B |
| GET | `/{sessionId}/changed-files` | — | 本 session 变更过的路径列表 | 侧栏 |
| PATCH | `/{sessionId}/file-versions/{versionId}/review` | — | 审阅状态（可选） | — |

权限：统一复用现有 `gateChatSessionForUser` 中间件（参考 `chat.go`）。

**API 响应示例（功能 A，List）：**
```json
{
  "id": "...",
  "file_path": "src/auth/login.ts",
  "change_type": "modify",
  "lines_added": 12,
  "lines_removed": 3,
  "diff_content": "--- a/src/auth/login.ts\n+++ b/src/auth/login.ts\n...",
  "version_number": 3,
  "task_id": "...",
  "review_status": "pending"
}
```

**API 响应示例（功能 B/C，单版本，含 content）：**
```json
{
  "id": "...",
  "file_path": "src/auth/login.ts",
  "content": "import ...\nexport function login() {...}",
  "version_number": 2,
  "created_at": "2026-05-28T03:28:00Z"
}
```

**新建** `server/internal/handler/file_version_test.go`

#### P1.3 — 路由注册

**修改** `server/cmd/server/router.go`

在第 637-645 行的 `/{sessionId}` 路由块内追加（在 `r.Post("/read", ...)` 之后）：
```go
r.Get("/file-versions", h.ListFileVersions)
r.Get("/file-versions/diff", h.GetFileVersionDiff)
r.Get("/file-versions/{versionId}", h.GetFileVersion)
r.Patch("/file-versions/{versionId}/review", h.UpdateFileVersionReview)
r.Get("/changed-files", h.ListChangedFiles)
```

#### P1.4 — 变更追踪器（MVP 核心）

**新建** `server/internal/handler/file_version_tracker.go`，导出一个函数：
```go
func (h *Handler) trackFileChange(ctx context.Context, taskID, sessionID string, msg TaskMessage)
```

**修改** `server/internal/handler/daemon.go`

在 `ReportTaskMessages` 的 for 循环（约 1888 行）内，`CreateTaskMessage` 之后插入调用：
```go
if task.ChatSessionID.Valid {
    h.trackFileChange(r.Context(), taskID, uuidToString(task.ChatSessionID), msg)
}
```

追踪器内部逻辑：
1. 判断 `msg.Type == "tool_use"` 且 `msg.Tool` 属于写文件工具集（白名单：`write_file`、`str_replace_based_edit_tool`、`create`、`edit` 等，**需与实际 Agent 工具名对齐**）
2. 从 `msg.Input` 提取 `path`、新文件内容
3. 调 `GetLatestFileVersion` 得到旧内容（不存在则为 `create` 类型）
4. 调 `diff.GenerateUnifiedDiff` 生成 diff，`diff.CountLineChanges` 统计 +/-
5. 调 `GetNextVersionNumber` 递增版本号
6. `CreateFileVersion` 入库
7. WS 广播 `file_version:created` 事件（Payload 含 `lines_added`、`lines_removed`、`file_path`、`task_id`）

#### P1.5 — WebSocket 事件

**修改** `server/pkg/protocol/events.go`，追加：
```go
EventFileVersionCreated = "file_version:created"
```

**修改** `server/pkg/protocol/messages.go`，追加 Payload 结构体（含 `FileVersionID`、`FilePath`、`ChangeType`、`LinesAdded`、`LinesRemoved`、`TaskID`、`ChatSessionID`）。

**完成条件：** API 端点通过单元测试，写一个文件后 `file_version` 表有记录，WS 能收到事件。

---

### P2 — 前端基础层（1 天）

| 序号 | 任务 | 文件路径 |
|------|------|----------|
| P2.1 | 新增类型 `FileVersion`、`SelectedCodeContext` | `packages/core/types/chat.ts` |
| P2.2 | WS 事件类型追加 `"file_version:created"` | `packages/core/types/events.ts` |
| P2.3 | API 客户端新增 4 个方法 | `packages/core/api/client.ts` |
| P2.4 | React Query 新增 `queryOptions` | `packages/core/chat/queries.ts` |
| P2.5 | Store 扩展选中代码状态 | `packages/core/chat/store.ts` |
| P2.6 | WS 实时同步监听新事件 | `packages/core/realtime/use-realtime-sync.ts` |
| P2.7 | 安装前端依赖 | `packages/views/package.json` 加 `"diff": "^7.0.0"` |

**P2.1 新增类型：**
```typescript
// packages/core/types/chat.ts
export interface FileVersion {
  id: string;
  chat_session_id: string;
  task_id: string | null;
  file_path: string;
  change_type: "create" | "modify" | "delete";
  content: string | null;       // 单版本查询时有值，列表查询时省略
  diff_content: string;
  lines_added: number;
  lines_removed: number;
  version_number: number;
  review_status: "pending" | "accepted" | "rejected";
  created_at: string;
}

export interface SelectedCodeContext {
  filePath: string;
  startLine: number;
  endLine: number;
  selectedText: string;
  versionId?: string;
  versionNumber?: number;
}
```

**P2.5 Store 扩展：**
在 `ChatState` interface 追加：
```typescript
selectedCodeBySession: Record<string, SelectedCodeContext | null>;
setSelectedCodeContext: (sessionId: string, ctx: SelectedCodeContext | null) => void;
```

**P2.6 WS 监听逻辑：** 监听 `file_version:created`，同时使 `fileVersions(taskId)` 和 `fileVersions(filePath)` 两个 cache key 失效/追加，触发 A/B 实时更新。

**完成条件：** 前端能调通 API，类型无 TS 报错，WS 事件能收到。

---

### P3 — 功能 A：Diff 视图（3-4 天）

**目标交互：**
```
┌─ Assistant 回复文本 ──────────────────────────────────┐
│ 我已经更新了 auth 模块...                              │
└───────────────────────────────────────────────────────┘
┌─ 文件变更 (3) ─────────────────────────────────────────┐
│  ✏ src/auth/login.ts          +12  −3    [修改]  [历史] │
│  ✚ src/auth/types.ts           +5  −0    [新建]  [历史] │
│  ✖ src/auth/legacy.ts          +0  −48   [删除]  [历史] │
└───────────────────────────────────────────────────────┘
  ▼ 展开 login.ts（unified diff，红绿渲染）
```

#### 新建组件（按依赖顺序）：

| 组件文件 | 职责 |
|----------|------|
| `packages/views/chat/components/code-diff-view.tsx` | 解析 unified diff 字符串，渲染 hunk 头 + 红/绿行；默认折叠 |
| `packages/views/chat/components/file-change-summary-row.tsx` | 单文件行：路径 + `+N −M` badge + 变更类型标签 + 展开按钮 + 「历史」链接 |
| `packages/views/chat/components/file-changes-panel.tsx` | 接收 `sessionId + taskId`；调 `listFileVersions({ task_id })`；渲染整个变更区块 |

#### 修改现有文件：

**修改** `packages/views/chat/components/chat-message-list.tsx`

在渲染 AssistantMessage 的地方，正文下方挂载（`msg.task_id` 和 `sessionId` 均可取到）：
```tsx
{msg.task_id && (
  <FileChangesPanel sessionId={sessionId} taskId={msg.task_id} />
)}
```

> ⚠️ **确认点**：需核查 `chat-message-list.tsx` 中 `AssistantMessage` 组件是否能拿到 `sessionId`（当前代码只传 `message` 和 `isPending`），若需要则在 `ChatMessageListProps` 中补充 `sessionId: string`。

**完成条件：**
- 一次 Agent 回复改 3 个文件 → 列表显示 3 行，各有 `+N −M`
- 展开后 unified diff 红绿正确
- Created 文件只有绿色行，Deleted 文件只有红色行
- WS 推送后无需刷新即出现新文件行

---

### P4 — 功能 B：版本历史（2-3 天）

**目标交互：**
```
文件: src/auth/login.ts
┌─ 版本历史（本对话内）──────────────────────────────────┐
│ ● v3  2026-05-28 11:32  task abc…  +12 −3  [当前]       │
│ ● v2  2026-05-28 11:28  task def…   +4  −1              │
│ ● v1  2026-05-28 11:20  task ghi…   新建文件             │
└───────────────────────────────────────────────────────┘
  对比：[ v2 ▼ ] → [ v3 ▼ ]    [ 查看 Diff ]
┌─ v2 文件内容（只读）──────────────────────────────────┐
│  1  import ...                                         │
│  2  export function login() {                          │
└───────────────────────────────────────────────────────┘
```

#### 新建组件：

| 组件文件 | 职责 |
|----------|------|
| `packages/views/chat/components/file-content-viewer.tsx` | **只读**代码展示：行号 + monospace + `user-select: text`；暴露 `onSelectionChange`（功能 C 复用） |
| `packages/views/chat/components/file-version-picker.tsx` | from / to 版本选择下拉框 |
| `packages/views/chat/components/file-history-panel.tsx` | 版本时间线（git log 风格）；点击版本 → `FileContentViewer`；选两版对比 → `CodeDiffView` |
| `packages/views/chat/components/changed-files-list.tsx` | Session 侧栏：`listChangedFiles(sessionId)` 结果列表，点击打开 `FileHistoryPanel` |

#### 修改现有文件：

**修改** `packages/views/chat/components/chat-window.tsx` 或 session 布局文件，添加「已变更文件」入口（Sheet / Drawer），调用 `ChangedFilesList`。

**功能 B 的「历史」入口**还需在 `FileChangeSummaryRow`（P3 新建）上增加「历史」链接，点击打开 `FileHistoryPanel`。

**完成条件：**
- 同一文件多次修改后，时间线显示 v1、v2、v3
- 点击某版本 → 看到完整源码（不是 diff）
- 选 v1 vs v3 → diff 与功能 A 同款渲染
- 仅当前 Chat Session 内有历史，换 Session 为空

---

### P5 — 功能 C：对话式局部修改（2-3 天）

**目标交互：**
```
1. 用户打开 FileContentViewer（来自 B 的版本查看，或 A 的「查看文件」）
2. 拖选第 12–18 行
3. Chat Input 上方出现引用卡片：
   ┌──────────────────────────────────────────┐
   │ 📎 login.ts : L12–18              [×]    │
   └──────────────────────────────────────────┘
4. 用户输入：「把这里的密码校验改成 bcrypt」
5. 发送时自动注入选中片段 + 元数据到 prompt
```

#### 新建：

| 文件 | 职责 |
|------|------|
| `packages/views/chat/hooks/use-code-selection.ts` | `mouseup` → 计算 `startLine/endLine/selectedText` → 写入 Store |
| `packages/views/chat/components/selected-code-badge.tsx` | 引用卡片；`×` 点击清空选中 |

#### 修改现有文件：

**修改** `packages/views/chat/components/file-content-viewer.tsx`（P4 新建）
- 在组件内部使用 `use-code-selection` hook，选中后调 `setSelectedCodeContext`

**修改** `packages/views/chat/components/chat-input.tsx`
- 从 Store 读 `selectedCodeBySession[sessionId]`
- `topSlot` 传入 `<SelectedCodeBadge />`（已有 `topSlot` prop，可直接使用）
- 有选中时 placeholder 改为「描述要如何修改选中的代码…」

**修改** `packages/views/chat/components/chat-window.tsx`
- `handleSend` 中注入 `buildMessageWithSelection`：
  ```
  <!-- code-selection:{"file":"login.ts","lines":"12-18","version":2} -->
  以下是需要局部修改的代码（login.ts，第 12-18 行）：
  ```[ext]
  [selectedText]
  ```
  [用户原始输入]
  ```
- 发送成功后调 `setSelectedCodeContext(sessionId, null)` 清空

**完成条件：**
- 在 `FileContentViewer` 选中 12–18 行 → Input 出现引用卡片
- 发送后 message content 含 `code-selection` 注释和代码块
- 清除卡片后发送不再携带选中上下文
- Agent 下一轮 task prompt 能看到选中代码片段

---

### P6 — 收尾（1-2 天）

| 序号 | 任务 | 文件路径 |
|------|------|----------|
| P6.1 | i18n（zh-Hans） | `packages/views/locales/zh-Hans/chat.json` |
| P6.2 | i18n（en） | `packages/views/locales/en/chat.json` |
| P6.3 | Go 单元测试 | `server/internal/handler/file_version_test.go` |
| P6.4 | Diff 工具包测试 | `server/pkg/diff/diff_test.go` |
| P6.5 | （可选）Daemon 磁盘快照追踪 | `server/internal/daemon/file_tracker.go` |

**i18n Key 建议（`file_diff` / `file_history` / `code_selection` 三个命名空间）：**
```json
{
  "file_diff": {
    "changes_header": "文件变更 ({{count}})",
    "lines_added": "+{{count}}",
    "lines_removed": "−{{count}}",
    "change_create": "新建",
    "change_modify": "修改",
    "change_delete": "删除",
    "view_file": "查看文件",
    "view_history": "版本历史",
    "expand_diff": "展开差异",
    "collapse_diff": "收起"
  },
  "file_history": {
    "title": "版本历史",
    "version_label": "v{{number}}",
    "current": "当前",
    "compare": "对比版本",
    "from": "从",
    "to": "到",
    "view_content": "查看此版本",
    "empty": "该文件尚无变更记录"
  },
  "code_selection": {
    "badge_label": "{{path}} : L{{start}}–{{end}}",
    "clear": "清除选中",
    "placeholder": "描述要如何修改选中的代码…"
  }
}
```

---

## 📁 完整文件清单（速查）

### 新建文件

```
# 后端
server/migrations/109_file_versions.up.sql
server/migrations/109_file_versions.down.sql
server/pkg/db/queries/file_version.sql
server/pkg/diff/diff.go
server/pkg/diff/diff_test.go
server/internal/handler/file_version.go
server/internal/handler/file_version_tracker.go
server/internal/handler/file_version_test.go

# 前端组件
packages/views/chat/components/code-diff-view.tsx              # A
packages/views/chat/components/file-change-summary-row.tsx     # A
packages/views/chat/components/file-changes-panel.tsx          # A
packages/views/chat/components/file-content-viewer.tsx         # B + C 共用
packages/views/chat/components/file-version-picker.tsx         # B
packages/views/chat/components/file-history-panel.tsx          # B
packages/views/chat/components/changed-files-list.tsx          # B
packages/views/chat/components/selected-code-badge.tsx         # C
packages/views/chat/hooks/use-code-selection.ts                # C
```

### 修改文件

```
# 后端
server/go.mod                                    ← 加 go-difflib 依赖
server/cmd/server/router.go                      ← 注册新路由
server/pkg/protocol/events.go                    ← 加 file_version:created
server/pkg/protocol/messages.go                  ← 加 Payload 结构体
server/internal/handler/daemon.go                ← ReportTaskMessages 钩子

# 前端核心
packages/core/types/chat.ts                      ← FileVersion, SelectedCodeContext
packages/core/types/events.ts                    ← WS 事件类型
packages/core/api/client.ts                      ← 4 个新 API 方法
packages/core/chat/queries.ts                    ← queryOptions + cache keys
packages/core/chat/store.ts                      ← selectedCodeBySession 状态
packages/core/realtime/use-realtime-sync.ts      ← 监听 file_version:created

# 前端视图
packages/views/chat/components/chat-message-list.tsx  ← 挂 FileChangesPanel（A）
packages/views/chat/components/chat-window.tsx         ← 发送注入 + 侧栏入口（C）
packages/views/chat/components/chat-input.tsx          ← topSlot 挂 Badge（C）
packages/views/locales/zh-Hans/chat.json               ← i18n
packages/views/locales/en/chat.json                    ← i18n
packages/views/package.json                            ← 加 diff 依赖
```

---

## 🚀 开发顺序

```
P0 数据库（109 迁移 + sqlc）            ← 1-2 天
  └─ P1 后端（diff包 + API + 追踪器 + WS）  ← 3 天
       └─ P2 前端基础层（类型 + API + Store + WS）  ← 1 天
            ├─ P3 功能 A: Diff 视图          ← 3-4 天  ★ 优先，效果最直观
            ├─ P4 功能 B: 版本历史           ← 2-3 天
            └─ P5 功能 C: 对话式修改         ← 2-3 天
                 └─ P6 收尾（i18n + 测试）   ← 1-2 天
```

**总估算：13-18 天**（前后端同步推进可压缩）

---

## 📊 优先级矩阵

| 优先级 | 阶段 | 任务范围 |
|--------|------|----------|
| 🔴 高（必须完成） | P0 → P3 | 数据库、API、追踪器、Diff 视图 |
| 🟡 中（重要功能） | P4 | 版本历史（依赖 P0-P2） |
| 🟡 中（重要功能） | P5 | 对话式局部修改 |
| 🟢 低（可选增强） | P6.5 | Daemon 磁盘快照完整追踪 |

---

## ⚠️ 风险与注意事项

| 风险 | 描述 | 缓解措施 |
|------|------|----------|
| **工具名不确定** | 追踪器需要白名单写文件工具名，但不同 Agent 工具名可能不同 | 先枚举已知工具名，加日志记录未匹配的 `tool_use`，按需补充 |
| **`sessionId` 透传** | `AssistantMessage` 组件当前不接收 `sessionId`，挂 A 时需要补 | 在 `ChatMessageListProps` 中补充 `sessionId` 字段 |
| **大文件 diff 性能** | 大文件 diff 渲染卡顿 | 限制展开显示的行数（如 ±500 行），超出提示「截断」；虚拟滚动可选 |
| **content 存储占用** | 每版本存完整文件内容，大文件占空间大 | 可对 `content` 字段做 gzip 压缩存储，或定期清理旧版本（Session 结束后 7 天） |
| **并发写同一文件** | 多 task 并发时版本号可能冲突 | `GetNextVersionNumber` 用 `SELECT MAX(version_number)+1 FOR UPDATE` |
| **版本历史跨 Session** | 当前设计仅限当前 Session | 如需全局历史需单独设计，超出本计划范围 |

---

## 📝 各阶段验收清单

### 功能 A — Diff 视图
- [ ] 一次 Agent 回复改 3 个文件 → 列表显示 3 行，各有 `+N −M`
- [ ] 展开后 unified diff 红绿正确
- [ ] Created 文件：只有绿色新增行；Deleted：只有红色删除行
- [ ] WS 推送后无需刷新即实时出现新文件行

### 功能 B — 版本历史
- [ ] 同一文件多次修改 → v1、v2、v3 时间线正确
- [ ] 点击 v2 → 看到 v2 完整源码（不是 diff）
- [ ] 选 v1 vs v3 → diff 与功能 A 同款渲染
- [ ] 仅当前 Chat Session 内有历史；换 Session 为空

### 功能 C — 对话式局部修改
- [ ] 在 FileContentViewer 选中 12–18 行 → Input 出现引用卡片
- [ ] 发送后 message content 含 `code-selection` 注释 + 代码块
- [ ] 清除卡片后发送不再携带选中上下文
- [ ] Agent 下一轮 task prompt 中能看到选中代码片段

---

## ❓ 开始前需确认的问题

在动手写代码之前，以下两点需要你确认：

1. **写文件工具名白名单**：追踪器（`file_version_tracker.go`）需要识别 daemon 上报的写文件工具名。你使用的 Agent 会上报哪些工具名（如 `write_file`、`str_replace_based_edit_tool`、`create`、`edit` 等）？可以在 `task_message` 表里查一条真实记录的 `tool` 字段确认。

2. **`sessionId` 透传**：当前 `chat-message-list.tsx` 的 `AssistantMessage` 组件只接收 `message` 和 `isPending`，不接收 `sessionId`。功能 A 需要 `sessionId` 来调 API。是否允许在 `ChatMessageListProps` 中新增 `sessionId: string` 字段并向下传递？

---

*计划版本：2026-05-28 v3 · 基于代码核查 + 双文档交叉验证*
