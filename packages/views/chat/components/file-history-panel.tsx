"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  X,
  GitCompare,
  Loader2,
  Clock,
  FilePlus2,
  ChevronRight,
} from "lucide-react";
import { cn } from "@multica/ui/lib/utils";
import { Button } from "@multica/ui/components/ui/button";
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@multica/ui/components/ui/tooltip";
import {
  fileHistoryOptions,
  fileSnapshotOptions,
  fileDiffOptions,
} from "@multica/core/chat/queries";
import { CodeDiffView } from "./code-diff-view";
import { FileContentViewer } from "./file-content-viewer";
import type { FileSnapshot } from "@multica/core/types";

// ---------------------------------------------------------------------------
// Props
// ---------------------------------------------------------------------------

export interface FileHistoryPanelProps {
  sessionId: string;
  filePath: string;
  onClose: () => void;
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
  if (parts.length <= 4) return p;
  return "…/" + parts.slice(-3).join("/");
}

// ---------------------------------------------------------------------------
// VersionTimeline — left sidebar listing all snapshot versions
// ---------------------------------------------------------------------------

interface VersionTimelineProps {
  snapshots: FileSnapshot[];
  selectedId: string | null;
  compareFrom: string | null;
  compareTo: string | null;
  onSelect: (id: string) => void;
  onToggleCompare: (id: string) => void;
}

function VersionTimeline({
  snapshots,
  selectedId,
  compareFrom,
  compareTo,
  onSelect,
  onToggleCompare,
}: VersionTimelineProps) {
  return (
    <div className="flex flex-col gap-0.5">
      {[...snapshots].reverse().map((snap, idx) => {
        const isLatest = idx === 0;
        const isSelected = snap.id === selectedId;
        const isFrom = snap.id === compareFrom;
        const isTo = snap.id === compareTo;
        const inCompare = isFrom || isTo;

        return (
          <div
            key={snap.id}
            className={cn(
              "group relative flex items-start gap-2 rounded-md px-2 py-1.5 cursor-pointer transition-colors",
              isSelected
                ? "bg-accent text-accent-foreground"
                : "hover:bg-accent/50",
            )}
            onClick={() => onSelect(snap.id)}
          >
            {/* Timeline dot */}
            <div className="mt-0.5 flex flex-col items-center shrink-0">
              <div
                className={cn(
                  "size-2 rounded-full border-2 shrink-0",
                  isLatest
                    ? "border-primary bg-primary"
                    : "border-muted-foreground/40 bg-background",
                )}
              />
              {idx < snapshots.length - 1 && (
                <div className="w-px flex-1 bg-border/50 mt-0.5 min-h-[12px]" />
              )}
            </div>

            {/* Content */}
            <div className="flex-1 min-w-0">
              <div className="flex items-center gap-1.5">
                <span
                  className={cn(
                    "text-xs font-semibold",
                    isLatest ? "text-primary" : "text-foreground/80",
                  )}
                >
                  v{snap.version_number}
                </span>
                {isLatest && (
                  <span className="rounded-sm bg-primary/10 px-1 py-px text-[10px] font-medium text-primary">
                    最新
                  </span>
                )}
                {snap.version_number === 1 && (
                  <span className="text-[10px] text-muted-foreground/60 flex items-center gap-0.5">
                    <FilePlus2 className="size-2.5" />新建
                  </span>
                )}
              </div>
              <div className="flex items-center gap-1 mt-0.5 text-[10px] text-muted-foreground/60">
                <Clock className="size-2.5" />
                {formatRelativeTime(snap.created_at)}
              </div>
            </div>

            {/* Compare toggle */}
            <Tooltip>
              <TooltipTrigger
                render={
                  <button
                    type="button"
                    className={cn(
                      "shrink-0 rounded p-0.5 text-[10px] font-medium transition-colors",
                      inCompare
                        ? "bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300"
                        : "opacity-0 group-hover:opacity-100 text-muted-foreground/60 hover:text-foreground hover:bg-accent",
                    )}
                    onClick={(e) => {
                      e.stopPropagation();
                      onToggleCompare(snap.id);
                    }}
                  />
                }
              >
                {isFrom ? "From" : isTo ? "To" : "对比"}
              </TooltipTrigger>
              <TooltipContent side="right">
                {isFrom
                  ? "取消 From"
                  : isTo
                    ? "取消 To"
                    : "选为对比版本"}
              </TooltipContent>
            </Tooltip>
          </div>
        );
      })}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Main panel
// ---------------------------------------------------------------------------

type ViewMode = "content" | "diff";

export function FileHistoryPanel({
  sessionId,
  filePath,
  onClose,
}: FileHistoryPanelProps) {
  const [selectedSnapshotId, setSelectedSnapshotId] = useState<string | null>(null);
  const [compareFrom, setCompareFrom] = useState<string | null>(null);
  const [compareTo, setCompareTo] = useState<string | null>(null);
  const [viewMode, setViewMode] = useState<ViewMode>("content");

  // Fetch all versions of this file in the session.
  const { data: snapshots = [], isLoading: historyLoading } = useQuery(
    fileHistoryOptions(sessionId, filePath),
  );

  // Auto-select the latest snapshot when list first loads.
  const latestSnapshotId = snapshots[snapshots.length - 1]?.id ?? null;
  const effectiveSelectedId = selectedSnapshotId ?? latestSnapshotId;

  // Fetch the selected snapshot content.
  const { data: selectedSnapshot, isLoading: snapshotLoading } = useQuery(
    fileSnapshotOptions(sessionId, effectiveSelectedId ?? ""),
  );

  // Fetch diff between compareFrom and compareTo when both are set and mode is diff.
  const diffReady = viewMode === "diff" && !!compareFrom && !!compareTo && compareFrom !== compareTo;
  const { data: diffResult, isLoading: diffLoading } = useQuery({
    ...fileDiffOptions(sessionId, compareFrom ?? "", compareTo ?? ""),
    enabled: diffReady,
  });

  // Handle compare toggle: cycle through From → To → clear.
  const handleToggleCompare = (snapshotId: string) => {
    if (compareFrom === snapshotId) {
      setCompareFrom(null);
      if (viewMode === "diff") setViewMode("content");
    } else if (compareTo === snapshotId) {
      setCompareTo(null);
      if (viewMode === "diff") setViewMode("content");
    } else if (!compareFrom) {
      setCompareFrom(snapshotId);
    } else if (!compareTo) {
      setCompareTo(snapshotId);
    } else {
      // Both slots full: replace "from" slot.
      setCompareFrom(snapshotId);
      if (viewMode === "diff") setViewMode("content");
    }
  };

  const canDiff =
    !!compareFrom &&
    !!compareTo &&
    compareFrom !== compareTo;

  return (
    <div className="flex flex-col h-full min-h-0">
      {/* Header */}
      <div className="flex items-center gap-2 border-b px-3 py-2 shrink-0">
        <div className="flex-1 min-w-0">
          <div className="text-xs font-semibold truncate text-foreground">
            {shortenPath(filePath)}
          </div>
          <div className="text-[10px] text-muted-foreground/60">版本历史</div>
        </div>
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="ghost"
                size="icon-xs"
                className="shrink-0 text-muted-foreground/60 hover:text-foreground"
                onClick={onClose}
              />
            }
          >
            <X className="size-3.5" />
          </TooltipTrigger>
          <TooltipContent side="left">关闭</TooltipContent>
        </Tooltip>
      </div>

      {/* Body: sidebar + content */}
      <div className="flex flex-1 min-h-0 overflow-hidden">
        {/* Version list sidebar */}
        <div className="w-32 shrink-0 border-r overflow-y-auto p-2">
          {historyLoading ? (
            <div className="flex items-center justify-center py-4">
              <Loader2 className="size-4 animate-spin text-muted-foreground/60" />
            </div>
          ) : snapshots.length === 0 ? (
            <p className="text-[11px] text-muted-foreground/60 px-1 py-2">
              暂无历史
            </p>
          ) : (
            <VersionTimeline
              snapshots={snapshots}
              selectedId={effectiveSelectedId}
              compareFrom={compareFrom}
              compareTo={compareTo}
              onSelect={(id) => {
                setSelectedSnapshotId(id);
                setViewMode("content");
              }}
              onToggleCompare={handleToggleCompare}
            />
          )}
        </div>

        {/* Right panel */}
        <div className="flex flex-col flex-1 min-w-0 min-h-0">
          {/* Compare bar */}
          {(compareFrom || compareTo) && (
            <div className="flex items-center gap-2 border-b bg-muted/20 px-3 py-1.5 shrink-0">
              <GitCompare className="size-3.5 text-muted-foreground/60 shrink-0" />
              <span className="text-[11px] text-muted-foreground">
                从{" "}
                <VersionLabel snapshotId={compareFrom} snapshots={snapshots} />
                {" "}对比至{" "}
                <VersionLabel snapshotId={compareTo} snapshots={snapshots} />
              </span>
              {canDiff && (
                <Button
                  variant="secondary"
                  size="xs"
                  className="ml-auto shrink-0 h-5 text-[11px]"
                  onClick={() => setViewMode(viewMode === "diff" ? "content" : "diff")}
                >
                  {viewMode === "diff" ? "关闭 Diff" : "查看 Diff"}
                  <ChevronRight className="size-3 ml-0.5" />
                </Button>
              )}
              <Button
                variant="ghost"
                size="xs"
                className="h-5 text-[11px] text-muted-foreground/60 hover:text-foreground shrink-0"
                onClick={() => {
                  setCompareFrom(null);
                  setCompareTo(null);
                  setViewMode("content");
                }}
              >
                清除
              </Button>
            </div>
          )}

          {/* Content area */}
          <div className="flex-1 overflow-auto p-3">
            {viewMode === "diff" && diffReady ? (
              diffLoading ? (
                <div className="flex items-center gap-2 text-xs text-muted-foreground py-4 justify-center">
                  <Loader2 className="size-4 animate-spin" />
                  加载 Diff…
                </div>
              ) : diffResult ? (
                <CodeDiffView
                  diffContent={diffResult.diff_content ?? ""}
                  isBinary={diffResult.is_binary ?? false}
                />
              ) : null
            ) : snapshotLoading ? (
              <div className="flex items-center gap-2 text-xs text-muted-foreground py-4 justify-center">
                <Loader2 className="size-4 animate-spin" />
                加载快照…
              </div>
            ) : selectedSnapshot ? (
              <FileContentViewer
                snapshot={selectedSnapshot}
                sessionId={sessionId}
                enableSelection
              />
            ) : null}
          </div>
        </div>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// VersionLabel helper
// ---------------------------------------------------------------------------

function VersionLabel({
  snapshotId,
  snapshots,
}: {
  snapshotId: string | null;
  snapshots: FileSnapshot[];
}) {
  if (!snapshotId) return <span className="text-muted-foreground/40">未选择</span>;
  const snap = snapshots.find((s) => s.id === snapshotId);
  if (!snap) return <span className="text-muted-foreground/40">—</span>;
  return (
    <span className="font-medium text-foreground">v{snap.version_number}</span>
  );
}
