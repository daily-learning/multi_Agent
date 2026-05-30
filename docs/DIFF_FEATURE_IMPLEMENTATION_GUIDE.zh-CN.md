# Multica 二次开发指南：Diff 视图 / 版本历史 / 对话式局部修改

> 本文档说明如何在 Multica 上实现 **三件独立但可联动** 的能力，交互参考 **Cursor**。  
> 只提供实现计划与修改指引，不包含自动改码。

---

## 0. 三件事的定义（务必分开理解）

| # | 功能 | 类比 | 用户看到什么 | 核心交互 |
|---|------|------|-------------|----------|
| **A** | **Diff 视图** | `git diff` | Agent 一次回复改了哪些文件；每个文件显示 **+N −M** 行数、红绿差异块 | 在聊天回复下方浏览变更，像看 PR diff |
| **B** | **版本历史** | `git log` + `git show` | 某个文件在本 Session 内的 **版本时间线**（v1→v2→v3），可点任意版本查看全文或两版本 diff | 按文件查历史，不是按聊天消息查 |
| **C** | **对话式局部修改** | Cursor「选中代码 → Add to Chat」 | 在 **文件内容视图** 里拖选代码 → Chat Input 出现引用卡片 → 用自然语言描述怎么改 | 选中的是**源码上下文**，不是整文件重写 |

三者关系：

```
Agent 改文件
    │
    ├─► A. Diff 视图     ← 展示「这次改了什么」（task 维度，git diff 风格）
    │
    ├─► B. 版本历史      ← 展示「这个文件以前长什么样」（file 维度，git log 风格）
    │
    └─► C. 对话式修改    ← 用户选中文件中一段代码，在聊天里描述局部改动
                              （与 A/B 独立；可基于 B 的某一版文件内容做选中）
```

**与旧版文档的重要区别：**

- **C 的选中来源是「文件内容视图」**，不是只在 Diff 里选（Diff 里也可选，但主场景是打开文件看完整内容后选中，更像 Cursor）。
- **A 必须展示 +/− 行数统计**，类似 GitHub / Cursor 的 diff header。
- **B 是 per-file 的版本链**，不是简单的「一次 task 一个 diff 卡片」。

---

## 1. 产品交互（Cursor 式）

### 1.1 功能 A — Diff 视图（Git Diff 风格）

**出现位置：** Agent **assistant 回复气泡下方**（一次 user 消息 → 一次 task → 一组变更）。

**布局示意：**

```
┌─ Assistant 回复文本 ─────────────────────────────┐
│ 我已经更新了 auth 模块...                          │
└──────────────────────────────────────────────────┘

┌─ 文件变更 (3) ───────────────────────────────────┐
│  + src/auth/login.ts          +12  −3   [Modified] │
│  + src/auth/types.ts           +5  −0   [Created]  │
│  − src/auth/legacy.ts          +0  −48  [Deleted] │
└──────────────────────────────────────────────────┘
  ▼ 展开 login.ts
┌──────────────────────────────────────────────────┐
│  @@ -10,7 +10,16 @@                                │
│    context line                                     │
│  - removed line          ← 红底                   │
│  + added line            ← 绿底                   │
│  + another added         ← 绿底                   │
└──────────────────────────────────────────────────┘
```

**必须实现：**

- 文件列表：路径、变更类型（Created / Modified / Deleted）
- **行数统计：`+additions` `−deletions`**（从 unified diff 或前后 content 计算）
- Unified diff 渲染：hunk 头、上下文行、增删行颜色
- 默认折叠，点击文件行展开 diff
- 可选：「View file」跳转到功能 B/C 的文件视图

**不需要（除非你以后要做）：** 真正执行 `git commit`、与 GitHub PR 同步。

---

### 1.2 功能 B — 版本历史（Git Log 风格）

**出现位置：** 独立入口，两种打开方式（二选一或都要）：

1. 从 **Diff 视图** 某文件的「查看历史」进入  
2. 从 **Session 侧栏「已变更文件」列表** 进入  

**布局示意：**

```
文件: src/auth/login.ts
┌─ 版本历史（本对话内）────────────────────────────┐
│ ● v3  2026-05-27 14:32  task abc…  +12 −3  [当前] │
│ ● v2  2026-05-27 14:28  task def…   +4  −1        │
│ ● v1  2026-05-27 14:20  task ghi…   新建文件       │
└──────────────────────────────────────────────────┘

  对比:  [ v2 ▼ ]  →  [ v3 ▼ ]     [ 查看 Diff ]

┌─ v2 文件内容（只读）─────────────────────────────┐
│  1  import ...                                    │
│  2  export function login() {                     │
│  ...                                              │
└──────────────────────────────────────────────────┘
```

**必须实现：**

- 按 **`chat_session_id + file_path`** 查询版本链（仅当前 Session，不跨 Session）
- 每条：版本号、时间、关联 task、该版本的 **+/- 统计**、变更类型
- 点击版本 → 只读展示 **完整 `content`**（不是 diff）
- **任意两版本对比** → 调用 diff API，走功能 A 同款渲染
- 最新版标记为「当前」

**类比 Git：**

| Git | Multica |
|-----|---------|
| `git log -- path` | `ListFileVersions(session, file_path)` |
| `git show rev:path` | 取某 `version_number` 的 `content` |
| `git diff v2 v3 -- path` | `GetFileVersionDiff(from, to)` |

---

### 1.3 功能 C — 对话式局部修改（Cursor Add to Chat）

**出现位置：** **文件内容视图** + **Chat Input**。

**流程：**

```
1. 用户打开某文件某版本（来自 B，或 Diff 卡片「View file」）
2. 在只读代码视图中拖选第 12–18 行
3. Chat Input 上方出现引用卡片：
   ┌──────────────────────────────────────┐
   │ 📎 login.ts : L12–18          [×]    │
   └──────────────────────────────────────┘
4. 用户输入：「把这里的密码校验改成 bcrypt」
5. 发送时自动把选中片段 + 元数据注入 prompt
6. Agent 只改选中范围附近，而不是整文件
```

**必须实现：**

- **文件内容视图组件**（只读代码展示 + 行号 + 文本可选中）
- 选中后写入 Store：`{ filePath, startLine, endLine, selectedText, versionId? }`
- Chat Input **引用卡片**（可清除）
- 发送时 prepend 结构化上下文（见 §6.3），**无需改 SendChatMessage API 字段**
- 发送成功后清空选中

**与 A/B 的关系：**

- C **不依赖** A 的 diff 才能工作；只要 B 能拿到文件 content 即可选中
- A 的 diff 里 **也可以** 支持选中（复用同一套 `onSelectionChange`），但 **主入口是文件内容视图**

---

## 2. 整体架构

```mermaid
flowchart TB
  subgraph backend [Backend]
    DB[(file_version 表)]
    DiffPkg[pkg/diff]
    API[file_version HTTP API]
    Tracker[变更追踪 task_message / daemon]
  end

  subgraph frontend [Frontend]
    DiffPanel["A. FileChangesPanel\n(git diff + +/-)"]
    HistoryPanel["B. FileHistoryPanel\n(git log)"]
    FileViewer["C. FileContentViewer\n(只读 + 选中)"]
    ChatInput[ChatInput + 引用卡片]
    Store[chat store]
  end

  Tracker --> DB
  API --> DB
  DiffPkg --> Tracker
  DiffPanel --> API
  HistoryPanel --> API
  FileViewer --> API
  FileViewer -->|选中| Store
  Store --> ChatInput
  DiffPanel -->|View file| FileViewer
  HistoryPanel -->|查看版本| FileViewer
```

---

## 3. 数据层设计

### 3.1 表 `file_version`

**迁移文件：** `server/migrations/109_file_versions.up.sql`（编号以仓库最新为准）

```sql
CREATE TABLE file_version (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_session_id UUID NOT NULL REFERENCES chat_session(id) ON DELETE CASCADE,
    task_id         UUID REFERENCES agent_task_queue(id) ON DELETE SET NULL,
    file_path       TEXT NOT NULL,
    change_type     TEXT NOT NULL CHECK (change_type IN ('create', 'modify', 'delete')),
    content         TEXT,              -- 该版本完整内容；delete 时可为 NULL
    diff_content    TEXT NOT NULL,     -- 相对上一版的 unified diff
    lines_added     INT NOT NULL DEFAULT 0,   -- ★ 功能 A 用
    lines_removed   INT NOT NULL DEFAULT 0,   -- ★ 功能 A 用
    version_number  INT NOT NULL,
    review_status   TEXT NOT NULL DEFAULT 'pending'
                    CHECK (review_status IN ('pending', 'accepted', 'rejected')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX idx_file_version_session_path_ver
    ON file_version(chat_session_id, file_path, version_number);
CREATE INDEX idx_file_version_session ON file_version(chat_session_id);
CREATE INDEX idx_file_version_task ON file_version(task_id);
CREATE INDEX idx_file_version_session_path ON file_version(chat_session_id, file_path);
```

**`lines_added` / `lines_removed`：** 在写入时由 `pkg/diff` 解析 unified diff 统计（或对比前后 content），避免前端重复计算。

### 3.2 sqlc 查询

**文件：** `server/pkg/db/queries/file_version.sql`

| 查询 | 服务于 |
|------|--------|
| `CreateFileVersion` | 追踪器写入 |
| `ListFileVersionsBySession` | B：某 session 下所有版本；可筛 `file_path` |
| `ListFileVersionsByTask` | A：某次回复下的变更列表 |
| `GetFileVersionByNumber` | B：查看指定版本全文 |
| `GetLatestFileVersion` | 追踪器取上一版 |
| `GetNextVersionNumber` | 追踪器递增版本号 |
| `GetFileVersionDiff`（或用两次 Get + diff 包） | B：两版本对比 |
| `ListDistinctFilePathsInSession` | Session 侧栏「已变更文件」 |
| `UpdateFileVersionReviewStatus` | 可选审阅标记 |

```bash
make sqlc && make migrate-up
```

---

## 4. 后端实现步骤

### 步骤 1 — Diff 工具 `server/pkg/diff/diff.go`

```go
// 导出
func GenerateUnifiedDiff(old, new, path string) string
func DetectChangeType(oldExists, newExists bool) string
func CountLineChanges(unifiedDiff string) (added, removed int)  // ★ +/− 统计
```

依赖建议：`github.com/pmezard/go-difflib/difflib`

### 步骤 2 — HTTP API `server/internal/handler/file_version.go`

| 方法 | 路径 | 功能 | 对应 |
|------|------|------|------|
| GET | `/api/chat/sessions/{id}/file-versions` | `?task_id=` → A；`?file_path=` → B | diff / log |
| GET | `/api/chat/sessions/{id}/file-versions/diff` | `?file_path=&from=&to=` | git diff v1 v2 |
| GET | `/api/chat/sessions/{id}/file-versions/{versionId}` | 单条含 **content** | git show |
| GET | `/api/chat/sessions/{id}/changed-files` | 本 session 变更过的文件路径列表 | 侧栏 |
| PATCH | `/api/chat/sessions/{id}/file-versions/{versionId}/review` | 审阅状态（可选） | — |

权限：统一 `gateChatSessionForUser`（`chat.go`）。

**List 响应示例（功能 A）：**

```json
{
  "id": "...",
  "file_path": "src/auth/login.ts",
  "change_type": "modify",
  "lines_added": 12,
  "lines_removed": 3,
  "diff_content": "--- a/...\n+++ b/...",
  "version_number": 3,
  "task_id": "..."
}
```

**单版本响应（功能 B / C）：** 含完整 `content` + 行号渲染用。

### 步骤 3 — 路由 `server/cmd/server/router.go`

在 `/{sessionId}` 内注册上述路由（约 L637–645 旁）。

### 步骤 4 — 变更追踪（写入 file_version）

**MVP（推荐先做）：** `server/internal/handler/file_version_tracker.go`  
在 `daemon.go` → `ReportTaskMessages` 循环里，遇到 chat task 的 `tool_use` 写文件工具时：

1. 归一化 tool 名（write / edit / StrReplace …）
2. 从 input 提取 path、新旧内容
3. 对比 `GetLatestFileVersion` → 生成 diff、**统计 +/-**、递增 version
4. `CreateFileVersion` + WS 广播

**完整版（可选）：** `server/internal/daemon/file_tracker.go` 读磁盘快照，精度更高。

### 步骤 5 — WebSocket

`server/pkg/protocol/events.go`：

```go
EventFileVersionCreated = "file_version:created"
```

Payload 含 `lines_added`, `lines_removed`, `file_path`, `task_id`, …

---

## 5. 前端实现步骤

### 5.1 类型与 API（三件共用）

**`packages/core/types/chat.ts`** 增加：

```typescript
export interface FileVersion {
  id: string;
  chat_session_id: string;
  task_id: string | null;
  file_path: string;
  change_type: "create" | "modify" | "delete";
  content: string | null;
  diff_content: string;
  lines_added: number;      // ★ A
  lines_removed: number;    // ★ A
  version_number: number;
  review_status: "pending" | "accepted" | "rejected";
  created_at: string;
}

export interface SelectedCodeContext {   // ★ C
  filePath: string;
  startLine: number;
  endLine: number;
  selectedText: string;
  versionId?: string;
  versionNumber?: number;
}
```

**`packages/core/api/client.ts`：**

- `listFileVersions(sessionId, { task_id?, file_path? })`
- `getFileVersion(sessionId, versionId)` — 含 content
- `getFileVersionDiff(sessionId, { file_path, from, to })`
- `listChangedFiles(sessionId)`

**`packages/core/chat/queries.ts`：** 对应 `queryOptions` + cache keys。

---

### 5.2 功能 A 组件 — Diff 视图

| 文件 | 职责 |
|------|------|
| `code-diff-view.tsx` | 解析 unified diff；红绿行；可选中（复用 C 的 hook） |
| `file-change-summary-row.tsx` | 单行：`path` **`+12 −3`** badge `[Modified]` |
| `file-changes-panel.tsx` | 按 `task_id` 拉列表；汇总「N 个文件变更」 |

**嵌入点：** `chat-message-list.tsx` → `AssistantMessage` 正文下方：

```tsx
{taskId && <FileChangesPanel sessionId={...} taskId={taskId} />}
```

**+/- 显示逻辑：**

```typescript
// 优先用 API 返回的 lines_added / lines_removed
// fallback: 解析 diff_content 数 '+'/'-' 行（不含 '+++'/'---'）
function formatStats(v: FileVersion) {
  return `+${v.lines_added} −${v.lines_removed}`;
}
```

---

### 5.3 功能 B 组件 — 版本历史

| 文件 | 职责 |
|------|------|
| `file-history-panel.tsx` | 版本时间线（git log UI） |
| `file-version-picker.tsx` | from / to 下拉 |
| `changed-files-list.tsx` | Session 内变更文件列表（侧栏或 Sheet） |

**交互：**

- 点击版本 → 打开 `FileContentViewer` 展示该版 `content`
- 选两个版本 → `getFileVersionDiff` → 复用 `CodeDiffView`
- 「查看历史」入口：`FileChangeSummaryRow` 上的链接

---

### 5.4 功能 C 组件 — 对话式局部修改

| 文件 | 职责 |
|------|------|
| `file-content-viewer.tsx` | **只读**代码视图：行号、gutter、`user-select: text`、 monospace |
| `use-code-selection.ts` | `mouseup` → 计算 startLine/endLine/selectedText |
| `selected-code-badge.tsx` | Chat Input 上方引用卡片 |

**Store（`packages/core/chat/store.ts`）：**

```typescript
selectedCodeBySession: Record<string, SelectedCodeContext | null>;
setSelectedCodeContext: (sessionId, ctx) => void;
```

**`chat-window.tsx` → `handleSend`：**

```typescript
function buildMessageWithSelection(content: string, ctx: SelectedCodeContext | null) {
  if (!ctx) return content;
  const meta = JSON.stringify({
    file: ctx.filePath,
    lines: `${ctx.startLine}-${ctx.endLine}`,
    version: ctx.versionNumber,
  });
  const ext = ctx.filePath.split(".").pop() ?? "";
  return [
    `<!-- code-selection:${meta} -->`,
    `以下是需要局部修改的代码（${ctx.filePath}，第 ${ctx.startLine}-${ctx.endLine} 行）：`,
    "```" + ext,
    ctx.selectedText,
    "```",
    "",
    content,
  ].join("\n");
}
```

**`chat-input.tsx`：** `topSlot` 渲染 `SelectedCodeBadge`；有选中时 placeholder 可提示「描述要如何修改选中代码…」。

**打开文件视图的入口：**

1. Diff 卡片 → 「查看文件」  
2. 版本历史 → 点击某版本  
3. Session「已变更文件」列表  

---

### 5.5 依赖

`packages/views/package.json`：

```json
"diff": "^7.0.0"
```

可选：`react-syntax-highlighter` 或轻量自绘行列表（与 Cursor 类似不必上 Monaco）。

---

### 5.6 实时同步

`packages/core/realtime/use-realtime-sync.ts`：

- 监听 `file_version:created`
- 更新 `fileVersions(taskId)` cache → **A** 实时出现新文件行
- 更新 `fileVersions(filePath)` cache → **B** 时间线追加

---

## 6. 分阶段实施顺序

按 **三件功能可独立验收** 的方式排期：

| 阶段 | 内容 | 验收（对应功能） |
|------|------|------------------|
| **P0** | 迁移 + sqlc + diff 包（含 +/- 统计） | 能写入带 lines_added/removed 的行 |
| **P1** | API + 追踪 MVP + WS | 后端数据就绪 |
| **P2** | **A** FileChangesPanel + CodeDiffView + 嵌入消息列表 | 回复下方看到 git 式 diff 和 +/− |
| **P3** | **B** FileHistoryPanel + changed-files + 版本全文 | 能 log / show / diff 任意两版 |
| **P4** | **C** FileContentViewer + 选中 + Badge + send 注入 | 选中代码后在聊天描述修改 |
| **P5** | i18n + 测试 + Daemon 完整追踪（可选） | 全链路稳定 |

```mermaid
gantt
  title 实施顺序
  dateFormat YYYY-MM-DD
  section 基础
  P0 数据层           :p0, 2026-05-27, 2d
  P1 后端 API         :p1, after p0, 3d
  section 三件功能
  P2 A Diff视图       :p2, after p1, 4d
  P3 B 版本历史       :p3, after p2, 3d
  P4 C 对话式修改     :p4, after p3, 3d
  section 收尾
  P5 测试 i18n        :p5, after p4, 2d
```

---

## 7. i18n 键建议

**`packages/views/locales/zh-Hans/chat.json`**（en 同步）：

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

## 8. 测试与验收清单

### 功能 A — Diff 视图

- [ ] 一次 Agent 回复改 3 个文件 → 列表显示 3 行，各有 **+N −M**
- [ ] 展开后 unified diff 红绿正确
- [ ] Created 文件：只有绿色新增行；Deleted：只有红色删除行
- [ ] 进行中 task：WS 推送后无需刷新即出现新文件行

### 功能 B — 版本历史

- [ ] 同一文件多次修改 → v1、v2、v3 时间线正确
- [ ] 点击 v2 → 看到 v2 完整源码（不是 diff）
- [ ] 选 v1 vs v3 → diff 与 A 同款渲染
- [ ] 仅当前 Chat Session 内有历史；换 Session 为空

### 功能 C — 对话式局部修改

- [ ] 在 FileContentViewer 选中 12–18 行 → Input 出现引用卡片
- [ ] 发送后 message content 含 `code-selection` 注释 + 代码块
- [ ] 清除卡片后发送不再带选中上下文
- [ ] Agent 下一轮能针对选中片段修改（依赖 prompt 质量，可人工看 task prompt）

---

## 9. 文件清单（速查）

### 新建

```
server/migrations/109_file_versions.{up,down}.sql
server/pkg/db/queries/file_version.sql
server/pkg/diff/diff.go
server/pkg/diff/diff_test.go
server/internal/handler/file_version.go
server/internal/handler/file_version_test.go
server/internal/handler/file_version_tracker.go

packages/views/chat/components/code-diff-view.tsx              # A
packages/views/chat/components/file-change-summary-row.tsx     # A
packages/views/chat/components/file-changes-panel.tsx          # A
packages/views/chat/components/file-history-panel.tsx          # B
packages/views/chat/components/file-version-picker.tsx         # B
packages/views/chat/components/changed-files-list.tsx          # B
packages/views/chat/components/file-content-viewer.tsx         # C
packages/views/chat/components/selected-code-badge.tsx         # C
packages/views/chat/hooks/use-code-selection.ts                # C
```

### 修改

```
server/go.mod
server/cmd/server/router.go
server/pkg/protocol/events.go
server/pkg/protocol/messages.go
server/internal/handler/daemon.go

packages/core/types/chat.ts
packages/core/types/events.ts
packages/core/api/client.ts
packages/core/chat/queries.ts
packages/core/chat/store.ts
packages/core/realtime/use-realtime-sync.ts

packages/views/chat/components/chat-message-list.tsx   # 挂 A
packages/views/chat/components/chat-window.tsx         # C send 注入
packages/views/chat/components/chat-input.tsx          # C badge
packages/views/locales/en/chat.json
packages/views/locales/zh-Hans/chat.json
packages/views/package.json
```

---

## 10. 常见问题

**Q: 三件事能否只做其中一件？**  
A: 可以。P2/P3/P4 各自独立验收；但 B/C 依赖 `file_version` 表中有 `content` 字段。

**Q: +/− 行数与 Git 不一致？**  
A: 统一在后端 `CountLineChanges(unifiedDiff)` 计算并入库，前端只展示 API 字段。

**Q: C 为什么不用 Monaco？**  
A: MVP 用只读 `<pre>` + 行号即可；后续若要语法高亮再加 `react-syntax-highlighter`。

**Q: 版本历史能否跨 Session？**  
A: 当前设计 **否**；若要做全局历史，需另表并关联 workspace/project，超出本指南范围。

---

*文档版本：2026-05-27 v2 · 三件功能分离：Diff（git diff）/ 历史（git log）/ 对话式选中（Cursor Add to Chat）*
