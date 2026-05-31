import type { SelectedCodeContext } from "@multica/core/types";

function languageTagForPath(filePath: string): string {
  const base = filePath.split("/").pop() ?? filePath;
  const dot = base.lastIndexOf(".");
  if (dot <= 0) return "";
  return base.slice(dot + 1);
}

/**
 * When the user selected a code region in FileContentViewer, prepend structured
 * context so the agent knows file, version, line range, and the snippet itself.
 */
export function buildMessageWithSelection(
  userMessage: string,
  selectedCode: SelectedCodeContext | null,
): string {
  if (!selectedCode) return userMessage;

  const meta = JSON.stringify(
    {
      file: selectedCode.filePath,
      snapshot_id: selectedCode.snapshotId,
      version: selectedCode.versionNumber,
      lines: `${selectedCode.startLine}-${selectedCode.endLine}`,
    },
    null,
    2,
  );

  const lang = languageTagForPath(selectedCode.filePath);
  const fence = lang ? `\`\`\`${lang}` : "```";

  return `<!-- code-selection:
${meta}
-->

用户选中了以下代码片段，希望你围绕该片段进行局部修改。

文件：${selectedCode.filePath}
版本：v${selectedCode.versionNumber}
行号：L${selectedCode.startLine}-L${selectedCode.endLine}

${fence}
${selectedCode.selectedText}
\`\`\`

用户要求：
${userMessage}`;
}
