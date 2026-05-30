-- =============================================================
-- Diff 视图验证用测试数据注入脚本
-- 执行方式：
--   docker exec -i multica-postgres-1 psql -U multica -d multica < scripts/seed-diff-view-test.sql
-- =============================================================

BEGIN;

-- ---------------------------------------------------------------
-- 0. 确认目标 workspace 和 user
-- ---------------------------------------------------------------
DO $$
DECLARE
  v_ws_id   UUID;
  v_user_id UUID;
BEGIN
  SELECT id INTO v_ws_id   FROM workspace LIMIT 1;
  SELECT id INTO v_user_id FROM "user"    LIMIT 1;
  IF v_ws_id IS NULL OR v_user_id IS NULL THEN
    RAISE EXCEPTION '未找到 workspace 或 user，请先在 UI 中注册并创建工作区';
  END IF;
  RAISE NOTICE '使用 workspace_id=%, user_id=%', v_ws_id, v_user_id;
END$$;

-- ---------------------------------------------------------------
-- 1. 创建测试用 agent_runtime
-- ---------------------------------------------------------------
INSERT INTO agent_runtime (id, workspace_id, name, runtime_mode, provider, status)
VALUES (
  '11111111-0000-0000-0000-000000000001',
  (SELECT id FROM workspace LIMIT 1),
  'Test Runtime (Diff View)',
  'local',
  'local',
  'offline'
) ON CONFLICT (id) DO NOTHING;

-- ---------------------------------------------------------------
-- 2. 创建测试用 agent
-- ---------------------------------------------------------------
INSERT INTO agent (id, workspace_id, name, status, visibility, runtime_mode, runtime_id, owner_id)
VALUES (
  '22222222-0000-0000-0000-000000000002',
  (SELECT id FROM workspace LIMIT 1),
  'Test Agent (Diff View)',
  'idle',
  'workspace',
  'local',
  '11111111-0000-0000-0000-000000000001',
  (SELECT id FROM "user" LIMIT 1)
) ON CONFLICT (id) DO NOTHING;

-- ---------------------------------------------------------------
-- 3. 创建 chat_session
-- ---------------------------------------------------------------
INSERT INTO chat_session (id, workspace_id, agent_id, creator_id, title, status)
VALUES (
  '33333333-0000-0000-0000-000000000003',
  (SELECT id FROM workspace LIMIT 1),
  '22222222-0000-0000-0000-000000000002',
  (SELECT id FROM "user" LIMIT 1),
  'Diff 视图测试会话',
  'active'
) ON CONFLICT (id) DO NOTHING;

-- ---------------------------------------------------------------
-- 4. 创建 agent_task_queue（模拟一个已完成的任务）
-- ---------------------------------------------------------------
INSERT INTO agent_task_queue (id, agent_id, runtime_id, chat_session_id, status, completed_at)
VALUES (
  '44444444-0000-0000-0000-000000000004',
  '22222222-0000-0000-0000-000000000002',
  '11111111-0000-0000-0000-000000000001',
  '33333333-0000-0000-0000-000000000003',
  'completed',
  now()
) ON CONFLICT (id) DO NOTHING;

-- ---------------------------------------------------------------
-- 5. 创建用户消息
-- ---------------------------------------------------------------
INSERT INTO chat_message (id, chat_session_id, role, content)
VALUES (
  '55555555-0000-0000-0000-000000000005',
  '33333333-0000-0000-0000-000000000003',
  'user',
  '请帮我重构 auth 模块，拆分登录逻辑并删除旧的 legacy 文件。'
) ON CONFLICT (id) DO NOTHING;

-- ---------------------------------------------------------------
-- 6. 创建 assistant 消息（带 task_id — Diff 面板的触发关键）
-- ---------------------------------------------------------------
INSERT INTO chat_message (id, chat_session_id, role, content, task_id, elapsed_ms)
VALUES (
  '66666666-0000-0000-0000-000000000006',
  '33333333-0000-0000-0000-000000000003',
  'assistant',
  '好的，我已完成 auth 模块重构：拆分了登录逻辑、新增类型定义、删除了旧的 legacy 文件。',
  '44444444-0000-0000-0000-000000000004',
  12345
) ON CONFLICT (id) DO NOTHING;

-- ---------------------------------------------------------------
-- 7. 创建 change_set（汇总：3 个文件，+17 -51 行）
-- ---------------------------------------------------------------
INSERT INTO change_set (id, chat_session_id, task_id, repo_url, base_sha, head_sha,
                        status, total_files_changed, total_lines_added, total_lines_removed)
VALUES (
  '77777777-0000-0000-0000-000000000007',
  '33333333-0000-0000-0000-000000000003',
  '44444444-0000-0000-0000-000000000004',
  'https://github.com/example/myproject',
  'abc123def456',
  'fedcba654321',
  'ready',
  3,
  17,
  51
) ON CONFLICT (id) DO NOTHING;

-- ---------------------------------------------------------------
-- 8. 创建 file_change 记录（3 个文件，含真实 diff 内容）
-- ---------------------------------------------------------------

-- 文件1：修改 src/auth/login.ts（modify）
INSERT INTO file_change (id, change_set_id, chat_session_id, task_id,
                         file_path, change_type, lines_added, lines_removed,
                         diff_content, is_binary, is_truncated, review_status)
VALUES (
  '88888888-0000-0000-0000-000000000001',
  '77777777-0000-0000-0000-000000000007',
  '33333333-0000-0000-0000-000000000003',
  '44444444-0000-0000-0000-000000000004',
  'src/auth/login.ts',
  'modify',
  12,
  3,
  E'--- a/src/auth/login.ts\n+++ b/src/auth/login.ts\n@@ -1,10 +1,19 @@\n import { Request, Response } from ''express'';\n-import { db } from ''../db'';\n+import { db } from ''../db/client'';\n+import type { LoginCredentials } from ''./types'';\n \n-export async function login(req: Request, res: Response) {\n-  const { email, password } = req.body;\n-  const user = await db.query(''SELECT * FROM user WHERE email=$1'', [email]);\n-  if (!user) return res.status(401).json({ error: ''unauthorized'' });\n-  res.json({ token: generateToken(user) });\n+export async function login(\n+  req: Request,\n+  res: Response,\n+): Promise<void> {\n+  const credentials = req.body as LoginCredentials;\n+  if (!credentials.email || !credentials.password) {\n+    res.status(400).json({ error: ''email and password are required'' });\n+    return;\n+  }\n+  const user = await db.findUserByEmail(credentials.email);\n+  if (!user || !verifyPassword(credentials.password, user.password_hash)) {\n+    res.status(401).json({ error: ''invalid credentials'' });\n+    return;\n+  }\n+  res.json({ token: generateToken(user), expires_in: 3600 });\n }',
  false,
  false,
  'pending'
) ON CONFLICT (id) DO NOTHING;

-- 文件2：新增 src/auth/types.ts（create）
INSERT INTO file_change (id, change_set_id, chat_session_id, task_id,
                         file_path, change_type, lines_added, lines_removed,
                         diff_content, is_binary, is_truncated, review_status)
VALUES (
  '88888888-0000-0000-0000-000000000002',
  '77777777-0000-0000-0000-000000000007',
  '33333333-0000-0000-0000-000000000003',
  '44444444-0000-0000-0000-000000000004',
  'src/auth/types.ts',
  'create',
  5,
  0,
  E'--- /dev/null\n+++ b/src/auth/types.ts\n@@ -0,0 +1,5 @@\n+export interface LoginCredentials {\n+  email: string;\n+  password: string;\n+  remember_me?: boolean;\n+}',
  false,
  false,
  'pending'
) ON CONFLICT (id) DO NOTHING;

-- 文件3：删除 src/auth/legacy.ts（delete）
INSERT INTO file_change (id, change_set_id, chat_session_id, task_id,
                         file_path, change_type, lines_added, lines_removed,
                         diff_content, is_binary, is_truncated, review_status)
VALUES (
  '88888888-0000-0000-0000-000000000003',
  '77777777-0000-0000-0000-000000000007',
  '33333333-0000-0000-0000-000000000003',
  '44444444-0000-0000-0000-000000000004',
  'src/auth/legacy.ts',
  'delete',
  0,
  48,
  E'--- a/src/auth/legacy.ts\n+++ /dev/null\n@@ -1,48 +0,0 @@\n-// DEPRECATED: use login.ts instead\n-import { db } from ''../db'';\n-\n-export function legacyLogin(email: string, password: string) {\n-  return db.query(''SELECT * FROM users WHERE email = $1 AND password = $2'', [email, password]);\n-}\n-\n-export function legacyLogout(token: string) {\n-  return db.query(''DELETE FROM sessions WHERE token = $1'', [token]);\n-}\n-\n-// ... 40 more lines of legacy code ...',
  false,
  false,
  'pending'
) ON CONFLICT (id) DO NOTHING;

COMMIT;

-- ---------------------------------------------------------------
-- 9. 确认写入结果
-- ---------------------------------------------------------------
SELECT 'chat_session' AS tbl, id, title FROM chat_session
  WHERE id = '33333333-0000-0000-0000-000000000003';

SELECT 'chat_message' AS tbl, id, role, LEFT(content, 40) AS content_preview, task_id
  FROM chat_message
  WHERE chat_session_id = '33333333-0000-0000-0000-000000000003'
  ORDER BY created_at;

SELECT 'change_set' AS tbl, id, status, total_files_changed, total_lines_added, total_lines_removed
  FROM change_set WHERE id = '77777777-0000-0000-0000-000000000007';

SELECT 'file_change' AS tbl, file_path, change_type, lines_added, lines_removed, review_status
  FROM file_change WHERE change_set_id = '77777777-0000-0000-0000-000000000007'
  ORDER BY created_at;
