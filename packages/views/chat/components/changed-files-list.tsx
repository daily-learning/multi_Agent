"use client";

import { useQuery } from "@tanstack/react-query";
import {
  Loader2,
  FileText,
  ChevronRight,
  History,
} from "lucide-react";
import { cn } from "@multica/ui/lib/utils";
import { Button } from "@multica/ui/components/ui/button";
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@multica/ui/components/ui/tooltip";
import { changedFilesOptions } from "@multica/core/chat/queries";
import { useChatStore } from "@multica/core/chat";
import type { ChangedFile } from "@multica/core/types";

// ---------------------------------------------------------------------------
// Props
// ---------------------------------------------------------------------------

export interface ChangedFilesListProps {
  sessionId: string;
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

function formatRelativeTime(dateStr: string): string {
  const date = new Date(dateStr);
  const now = new Date();
  const diffMs = now.getTime() - date.getTime();
  const diffMin = Math.floor(diffMs / 60_000);
  if (diffMin < 1) return "刚刚";
  if (diffMin < 60) return `${diffMin} 分钟前`;
  const diffH = Math.floor(diffMin / 60);
  if (diffH < 24) return `${diffH} 小时前`;
  const diffD = Math.floor(diffH / 24);
  return `${diffD} 天前`;
}

function shortenPath(p: string): string {
  const parts = p.split("/");
  if (parts.length <= 3) return p;
  return "…/" + parts.slice(-2).join("/");
}

// ---------------------------------------------------------------------------
// ChangedFileRow
// ---------------------------------------------------------------------------

function ChangedFileRow({
  file,
  onOpenHistory,
}: {
  file: ChangedFile;
  onOpenHistory: (filePath: string) => void;
}) {
  return (
    <div className="group flex items-center gap-2 px-3 py-2 border-b last:border-b-0 hover:bg-accent/30 transition-colors">
      <FileText className="size-3.5 shrink-0 text-muted-foreground/60" />

      {/* File path */}
      <Tooltip>
        <TooltipTrigger
          render={
            <span className="min-w-0 flex-1 truncate text-xs font-medium cursor-default" />
          }
        >
          {shortenPath(file.file_path)}
        </TooltipTrigger>
        <TooltipContent side="top" className="max-w-xs break-all">
          {file.file_path}
        </TooltipContent>
      </Tooltip>

      {/* Version badge */}
      <span className="shrink-0 rounded bg-muted px-1.5 py-px text-[10px] font-medium text-muted-foreground tabular-nums">
        v{file.latest_version_number}
      </span>

      {/* Total versions */}
      {file.total_versions > 1 && (
        <span className="shrink-0 text-[10px] text-muted-foreground/50">
          修改 {file.total_versions} 次
        </span>
      )}
      {file.total_versions === 1 && (
        <span className="shrink-0 text-[10px] text-muted-foreground/50">新建</span>
      )}

      {/* Time */}
      <span className="shrink-0 text-[10px] text-muted-foreground/40 hidden group-hover:inline">
        {formatRelativeTime(file.last_changed_at)}
      </span>

      {/* History button */}
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant="ghost"
              size="icon-xs"
              className="shrink-0 text-muted-foreground/50 hover:text-foreground opacity-0 group-hover:opacity-100 transition-opacity"
              onClick={() => onOpenHistory(file.file_path)}
            />
          }
        >
          <History className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent side="top">查看历史</TooltipContent>
      </Tooltip>

      <ChevronRight className="size-3 shrink-0 text-muted-foreground/30" />
    </div>
  );
}

// ---------------------------------------------------------------------------
// ChangedFilesList
// ---------------------------------------------------------------------------

export function ChangedFilesList({ sessionId }: ChangedFilesListProps) {
  const setActiveFileHistory = useChatStore((s) => s.setActiveFileHistory);

  const { data: files = [], isLoading } = useQuery(
    changedFilesOptions(sessionId),
  );

  const handleOpenHistory = (filePath: string) => {
    setActiveFileHistory(sessionId, { filePath });
  };

  if (isLoading) {
    return (
      <div className="flex items-center gap-1.5 px-3 py-3 text-xs text-muted-foreground/60">
        <Loader2 className="size-3 animate-spin" />
        <span>加载变更文件…</span>
      </div>
    );
  }

  if (files.length === 0) {
    return (
      <div className="px-3 py-3 text-xs text-muted-foreground/60">
        当前会话暂无文件变更记录。
      </div>
    );
  }

  return (
    <div className="flex flex-col">
      <div className="flex items-center gap-1.5 px-3 py-2 border-b bg-muted/20">
        <FileText className="size-3.5 text-muted-foreground/60" />
        <span className="text-xs font-medium text-muted-foreground">
          已变更文件
        </span>
        <span className="ml-auto text-[10px] text-muted-foreground/50 tabular-nums">
          {files.length} 个
        </span>
      </div>
      <div
        className={cn(
          "divide-y-0 overflow-y-auto",
          files.length > 8 && "max-h-64",
        )}
      >
        {files.map((file) => (
          <ChangedFileRow
            key={file.file_path}
            file={file}
            onOpenHistory={handleOpenHistory}
          />
        ))}
      </div>
    </div>
  );
}
