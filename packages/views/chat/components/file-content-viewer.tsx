"use client";

import { useRef, useState } from "react";
import { Copy, Check } from "lucide-react";
import { cn } from "@multica/ui/lib/utils";
import { Button } from "@multica/ui/components/ui/button";
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@multica/ui/components/ui/tooltip";
import type { FileSnapshot } from "@multica/core/types";
import { useCodeSelection } from "../hooks/use-code-selection";

// ---------------------------------------------------------------------------
// Props
// ---------------------------------------------------------------------------

export interface FileContentViewerProps {
  snapshot: FileSnapshot;
  /** Required when enableSelection is true — scopes selection to this session. */
  sessionId?: string;
  /** When true, text selection is captured for conversational partial edits. */
  enableSelection?: boolean;
  className?: string;
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

export function FileContentViewer({
  snapshot,
  sessionId,
  enableSelection = false,
  className,
}: FileContentViewerProps) {
  const [copied, setCopied] = useState(false);
  const contentRef = useRef<HTMLDivElement>(null);

  const selectionEnabled =
    enableSelection && !!sessionId && !snapshot.is_binary && !snapshot.is_truncated;

  useCodeSelection({
    containerRef: contentRef,
    sessionId: sessionId ?? "",
    filePath: snapshot.file_path,
    snapshotId: snapshot.id,
    versionNumber: snapshot.version_number,
    enabled: selectionEnabled,
  });

  if (snapshot.is_binary) {
    return (
      <div className={cn("rounded-md bg-muted/30 border px-3 py-2 text-xs text-muted-foreground", className)}>
        二进制文件，无法预览内容。
      </div>
    );
  }

  const content = snapshot.content ?? "";
  const lines = content.split("\n");

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(content);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // ignore
    }
  };

  return (
    <div className={cn("rounded-md border overflow-hidden text-xs font-mono", className)}>
      {/* Toolbar */}
      <div className="flex items-center justify-between bg-muted/30 px-3 py-1.5 border-b">
        <span className="text-[11px] text-muted-foreground/70">
          v{snapshot.version_number} · {lines.length} 行
          {selectionEnabled && (
            <span className="ml-2 text-muted-foreground/50">· 选中代码后可描述修改要求</span>
          )}
        </span>
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="ghost"
                size="icon-xs"
                className="text-muted-foreground/60 hover:text-foreground"
                onClick={handleCopy}
              />
            }
          >
            {copied ? (
              <Check className="size-3.5 text-green-500" />
            ) : (
              <Copy className="size-3.5" />
            )}
          </TooltipTrigger>
          <TooltipContent side="top">{copied ? "已复制" : "复制代码"}</TooltipContent>
        </Tooltip>
      </div>

      {/* Code lines — user-select:text enables drag selection for task 3 */}
      <div
        ref={contentRef}
        className="overflow-x-auto max-h-[420px] overflow-y-auto bg-background select-text"
      >
        <table className="w-full border-collapse">
          <tbody>
            {lines.map((line, index) => (
              <tr
                key={index}
                data-line-number={index + 1}
                className="group hover:bg-accent/20"
              >
                <td className="w-10 min-w-[2.5rem] select-none py-px pl-2 pr-2 text-right text-[10px] text-muted-foreground/40 border-r border-border/40">
                  {index + 1}
                </td>
                <td className="py-px pl-3 pr-4 whitespace-pre-wrap break-all text-foreground/90">
                  {line}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {snapshot.is_truncated && (
        <div className="border-t bg-yellow-50 dark:bg-yellow-950/20 px-3 py-1.5 text-xs text-yellow-700 dark:text-yellow-400">
          ⚠ 文件内容已截断（超出大小限制）
        </div>
      )}
    </div>
  );
}
