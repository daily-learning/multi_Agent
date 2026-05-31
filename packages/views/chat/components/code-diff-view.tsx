"use client";

import { cn } from "@multica/ui/lib/utils";

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

interface DiffLine {
  type: "add" | "remove" | "context" | "hunk";
  content: string;
  oldLineNo?: number;
  newLineNo?: number;
}

interface DiffHunkHeader {
  oldStart: number;
  oldCount: number;
  newStart: number;
  newCount: number;
  context: string;
}

// ---------------------------------------------------------------------------
// Parser
// ---------------------------------------------------------------------------

function parseHunkHeader(line: string): DiffHunkHeader | null {
  const m = line.match(/^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)/);
  if (!m) return null;
  return {
    oldStart: parseInt(m[1] ?? "1", 10),
    oldCount: parseInt(m[2] ?? "1", 10),
    newStart: parseInt(m[3] ?? "1", 10),
    newCount: parseInt(m[4] ?? "1", 10),
    context: m[5]?.trim() ?? "",
  };
}

function parseDiff(diffContent: string): DiffLine[] {
  const lines = diffContent.split("\n");
  const result: DiffLine[] = [];
  let oldLineNo = 1;
  let newLineNo = 1;

  for (const raw of lines) {
    if (raw.startsWith("--- ") || raw.startsWith("+++ ")) continue;

    if (raw.startsWith("@@ ")) {
      const hdr = parseHunkHeader(raw);
      if (hdr) {
        oldLineNo = hdr.oldStart;
        newLineNo = hdr.newStart;
      }
      result.push({ type: "hunk", content: raw });
      continue;
    }

    if (raw.startsWith("+")) {
      result.push({ type: "add", content: raw.slice(1), newLineNo: newLineNo++ });
    } else if (raw.startsWith("-")) {
      result.push({ type: "remove", content: raw.slice(1), oldLineNo: oldLineNo++ });
    } else {
      // context line (leading space or empty)
      const content = raw.startsWith(" ") ? raw.slice(1) : raw;
      result.push({ type: "context", content, oldLineNo: oldLineNo++, newLineNo: newLineNo++ });
    }
  }

  return result;
}

// ---------------------------------------------------------------------------
// Props
// ---------------------------------------------------------------------------

export interface CodeDiffViewProps {
  diffContent: string;
  isBinary?: boolean;
  isTruncated?: boolean;
  className?: string;
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

export function CodeDiffView({
  diffContent,
  isBinary = false,
  isTruncated = false,
  className,
}: CodeDiffViewProps) {
  if (isBinary) {
    return (
      <div className={cn("rounded-md bg-muted/30 border px-3 py-2 text-xs text-muted-foreground", className)}>
        二进制文件，无法预览 Diff。
      </div>
    );
  }

  if (!diffContent.trim()) {
    return (
      <div className={cn("rounded-md bg-muted/30 border px-3 py-2 text-xs text-muted-foreground", className)}>
        无内容差异。
      </div>
    );
  }

  const lines = parseDiff(diffContent);

  return (
    <div className={cn("rounded-md border overflow-hidden text-xs font-mono", className)}>
      <div className="overflow-x-auto max-h-[420px] overflow-y-auto">
        <table className="w-full border-collapse">
          <tbody>
            {lines.map((line, idx) => (
              <DiffLineRow key={idx} line={line} />
            ))}
          </tbody>
        </table>
      </div>
      {isTruncated && (
        <div className="border-t bg-yellow-50 dark:bg-yellow-950/20 px-3 py-1.5 text-xs text-yellow-700 dark:text-yellow-400">
          ⚠ Diff 内容已截断（超出大小限制）
        </div>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Row
// ---------------------------------------------------------------------------

function DiffLineRow({ line }: { line: DiffLine }) {
  if (line.type === "hunk") {
    return (
      <tr className="bg-blue-50/60 dark:bg-blue-950/20">
        <td className="w-8 select-none py-0.5 pl-2 pr-1 text-right text-muted-foreground/50" />
        <td className="w-8 select-none py-0.5 pl-1 pr-2 text-right text-muted-foreground/50" />
        <td className="py-0.5 pl-3 pr-2 text-blue-600/80 dark:text-blue-400/80 whitespace-pre">
          {line.content}
        </td>
      </tr>
    );
  }

  const rowCls = cn(
    "group",
    line.type === "add" && "bg-green-50/70 dark:bg-green-950/20",
    line.type === "remove" && "bg-red-50/70 dark:bg-red-950/20",
  );

  const marker =
    line.type === "add" ? "+" : line.type === "remove" ? "−" : " ";

  const markerCls = cn(
    "select-none pr-1 font-semibold",
    line.type === "add" && "text-green-600 dark:text-green-400",
    line.type === "remove" && "text-red-500 dark:text-red-400",
  );

  return (
    <tr className={rowCls}>
      {/* old line number */}
      <td className="w-10 min-w-[2.5rem] select-none py-px pl-2 pr-1 text-right text-[10px] text-muted-foreground/50 border-r border-border/40">
        {line.type !== "add" ? line.oldLineNo : ""}
      </td>
      {/* new line number */}
      <td className="w-10 min-w-[2.5rem] select-none py-px pl-1 pr-2 text-right text-[10px] text-muted-foreground/50 border-r border-border/40">
        {line.type !== "remove" ? line.newLineNo : ""}
      </td>
      {/* diff marker + content */}
      <td className="py-px pl-2 pr-3 whitespace-pre-wrap break-all">
        <span className={markerCls}>{marker}</span>
        <span>{line.content}</span>
      </td>
    </tr>
  );
}
