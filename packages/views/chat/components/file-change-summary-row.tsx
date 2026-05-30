"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  FilePlus2,
  FileMinus2,
  FilePenLine,
  FileSymlink,
  Copy,
  ChevronRight,
  ChevronDown,
  History,
} from "lucide-react";
import { cn } from "@multica/ui/lib/utils";
import { Button } from "@multica/ui/components/ui/button";
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@multica/ui/components/ui/tooltip";
import type { FileChangeDetail } from "@multica/core/types";
import { fileChangeDiffOptions } from "@multica/core/chat/queries";
import { CodeDiffView } from "./code-diff-view";
import { FileChangeReviewActions } from "./file-change-review-actions";

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

type ChangeType = FileChangeDetail["change_type"];

function ChangeTypeIcon({ type, className }: { type: ChangeType; className?: string }) {
  const cls = cn("size-3.5 shrink-0", className);
  switch (type) {
    case "create":
      return <FilePlus2 className={cn(cls, "text-green-600 dark:text-green-400")} />;
    case "delete":
      return <FileMinus2 className={cn(cls, "text-red-500 dark:text-red-400")} />;
    case "rename":
      return <FileSymlink className={cn(cls, "text-blue-500 dark:text-blue-400")} />;
    case "copy":
      return <Copy className={cn(cls, "text-purple-500 dark:text-purple-400")} />;
    default:
      return <FilePenLine className={cn(cls, "text-amber-500 dark:text-amber-400")} />;
  }
}

const changeTypeLabel: Record<ChangeType, string> = {
  create: "新建",
  modify: "修改",
  delete: "删除",
  rename: "重命名",
  copy: "复制",
};

function shortenPath(p: string): string {
  const parts = p.split("/");
  if (parts.length <= 3) return p;
  const file = parts[parts.length - 1];
  return parts.slice(-3, -1).join("/") + "/" + file;
}

function StatBadge({ n, sign }: { n: number; sign: "+" | "−" }) {
  if (n === 0) return null;
  const cls =
    sign === "+"
      ? "text-green-600 dark:text-green-400"
      : "text-red-500 dark:text-red-400";
  return (
    <span className={cn("font-mono text-[11px] tabular-nums", cls)}>
      {sign}{n}
    </span>
  );
}

function DiffSection({
  title,
  diffContent,
  isBinary,
  isTruncated,
  loading,
}: {
  title: string;
  diffContent: string;
  isBinary: boolean;
  isTruncated: boolean;
  loading?: boolean;
}) {
  return (
    <section className="space-y-1.5">
      <h4 className="text-[11px] font-medium text-muted-foreground">{title}</h4>
      {loading ? (
        <p className="text-[11px] text-muted-foreground/70">加载中…</p>
      ) : (
        <CodeDiffView
          diffContent={diffContent}
          isBinary={isBinary}
          isTruncated={isTruncated}
        />
      )}
    </section>
  );
}

// ---------------------------------------------------------------------------
// Props
// ---------------------------------------------------------------------------

export interface FileChangeSummaryRowProps {
  sessionId: string;
  changeSetId: string;
  /** Full detail record (includes diff_content for lazy expand). */
  fileChange: FileChangeDetail;
  /** Callback to open the file-history panel for this file. */
  onOpenHistory?: (filePath: string) => void;
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

export function FileChangeSummaryRow({
  sessionId,
  changeSetId,
  fileChange,
  onOpenHistory,
}: FileChangeSummaryRowProps) {
  const [expanded, setExpanded] = useState(false);

  const originalDiffQuery = useQuery(
    fileChangeDiffOptions(sessionId, fileChange.id, "original", expanded),
  );

  const displayPath =
    fileChange.change_type === "rename" && fileChange.old_path
      ? `${fileChange.old_path} → ${fileChange.file_path}`
      : fileChange.file_path;

  const reviewBadgeCls = cn(
    "ml-1 rounded px-1 py-px text-[10px] font-medium shrink-0",
    fileChange.review_status === "accepted" &&
      "bg-green-100 text-green-700 dark:bg-green-950/40 dark:text-green-400",
    fileChange.review_status === "rejected" &&
      "bg-red-100 text-red-600 dark:bg-red-950/40 dark:text-red-400",
  );

  return (
    <div className="border-b last:border-b-0">
      {/* Summary row — actions live OUTSIDE the expand button (nested buttons break clicks). */}
      <div className="flex w-full items-center gap-0.5">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="flex min-w-0 flex-1 items-center gap-1.5 px-3 py-1.5 text-left hover:bg-accent/30 transition-colors"
        >
          {expanded ? (
            <ChevronDown className="size-3 shrink-0 text-muted-foreground/70" />
          ) : (
            <ChevronRight className="size-3 shrink-0 text-muted-foreground/70" />
          )}

          <ChangeTypeIcon type={fileChange.change_type} />

          <Tooltip>
            <TooltipTrigger
              render={
                <span className="min-w-0 flex-1 truncate text-xs font-medium cursor-default" />
              }
            >
              {shortenPath(displayPath)}
            </TooltipTrigger>
            <TooltipContent side="top" className="max-w-xs break-all">
              {displayPath}
            </TooltipContent>
          </Tooltip>

          <div className="flex items-center gap-1 shrink-0">
            <StatBadge n={fileChange.lines_added} sign="+" />
            <StatBadge n={fileChange.lines_removed} sign="−" />
          </div>

          <span className="shrink-0 text-muted-foreground/60 text-[11px]">
            {changeTypeLabel[fileChange.change_type]}
          </span>

          {fileChange.is_binary && (
            <span className="shrink-0 text-muted-foreground/50 text-[11px]">
              二进制
            </span>
          )}

          {fileChange.review_status !== "pending" && (
            <span className={reviewBadgeCls}>
              {fileChange.review_status === "accepted" ? "已接受" : "已拒绝"}
            </span>
          )}
        </button>

        <div className="flex shrink-0 items-center gap-0.5 pr-2">
          <FileChangeReviewActions
            sessionId={sessionId}
            changeSetId={changeSetId}
            fileChange={fileChange}
          />

          {onOpenHistory && (
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    className="shrink-0 text-muted-foreground/60 hover:text-foreground"
                    onClick={() => onOpenHistory(fileChange.file_path)}
                  />
                }
              >
                <History className="size-3.5" />
              </TooltipTrigger>
              <TooltipContent side="top">查看历史</TooltipContent>
            </Tooltip>
          )}
        </div>
      </div>

      {expanded && (
        <div className="space-y-3 border-t bg-muted/10 px-3 py-2.5">
          <DiffSection
            title="相对上一次的更改"
            diffContent={fileChange.diff_content}
            isBinary={fileChange.is_binary}
            isTruncated={fileChange.is_truncated}
          />
          <DiffSection
            title="相对最初文件的更改"
            diffContent={originalDiffQuery.data?.diff_content ?? ""}
            isBinary={originalDiffQuery.data?.is_binary ?? fileChange.is_binary}
            isTruncated={
              originalDiffQuery.data?.is_truncated ?? fileChange.is_truncated
            }
            loading={originalDiffQuery.isLoading}
          />
        </div>
      )}
    </div>
  );
}
