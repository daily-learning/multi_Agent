"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronRight, ChevronDown, Code, Loader2 } from "lucide-react";
import { cn } from "@multica/ui/lib/utils";
import {
  changeSetsOptions,
  fileChangesOptions,
} from "@multica/core/chat/queries";
import { useChatStore } from "@multica/core/chat";
import { FileChangeSummaryRow } from "./file-change-summary-row";

// ---------------------------------------------------------------------------
// Props
// ---------------------------------------------------------------------------

export interface FileChangesPanelProps {
  sessionId: string;
  taskId: string;
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

export function FileChangesPanel({ sessionId, taskId }: FileChangesPanelProps) {
  const [panelOpen, setPanelOpen] = useState(false);

  // 1. Fetch the change set(s) for this task.
  const { data: changeSets, isLoading: csLoading } = useQuery(
    changeSetsOptions(sessionId, taskId),
  );

  // Use the first (and normally only) change set for this task.
  const changeSet = changeSets?.[0];

  // 2. Fetch all file changes once the panel is open and we have a changeSetId.
  const { data: fileChanges, isLoading: fcLoading } = useQuery({
    ...fileChangesOptions(sessionId, changeSet?.id ?? ""),
    enabled: panelOpen && !!changeSet?.id,
  });

  // 3. Store integration: open file history panel on demand.
  const setActiveFileHistory = useChatStore((s) => s.setActiveFileHistory);

  // Loading states
  const isLoading = csLoading || (panelOpen && fcLoading && !!changeSet?.id);

  // Nothing to show if no change set (task made no changes or data not yet arrived).
  if (!csLoading && !changeSet) return null;

  // Skeleton while initial change-set query is in flight.
  if (csLoading) {
    return (
      <div className="mt-1.5 flex items-center gap-1.5 text-xs text-muted-foreground/60">
        <Loader2 className="size-3 animate-spin" />
        <span>加载变更摘要…</span>
      </div>
    );
  }

  if (!changeSet) return null;

  const { total_files_changed, total_lines_added, total_lines_removed } = changeSet;

  return (
    <div className="mt-1.5 rounded-md border overflow-hidden text-xs">
      {/* Header row — click to toggle file list */}
      <button
        type="button"
        onClick={() => setPanelOpen((v) => !v)}
        className="flex w-full items-center gap-1.5 px-3 py-2 bg-muted/30 hover:bg-muted/50 transition-colors"
      >
        <Code className="size-3.5 shrink-0 text-muted-foreground/70" />

        {panelOpen ? (
          <ChevronDown className="size-3 shrink-0 text-muted-foreground/70" />
        ) : (
          <ChevronRight className="size-3 shrink-0 text-muted-foreground/70" />
        )}

        <span className="flex-1 text-left font-medium text-muted-foreground">
          文件变更
        </span>

        {/* Stats summary */}
        <SummaryStats
          files={total_files_changed}
          added={total_lines_added}
          removed={total_lines_removed}
        />

        {isLoading && (
          <Loader2 className="ml-1 size-3 animate-spin text-muted-foreground/60" />
        )}
      </button>

      {/* File list */}
      {panelOpen && (
        <div className={cn("divide-y-0 bg-background")}>
          {!fileChanges || fileChanges.length === 0 ? (
            <div className="px-4 py-3 text-muted-foreground/60">
              {fcLoading ? "加载文件列表…" : "暂无文件变更记录"}
            </div>
          ) : (
            fileChanges.map((fc) => (
              <FileChangeSummaryRow
                key={fc.id}
                sessionId={sessionId}
                changeSetId={changeSet.id}
                fileChange={fc}
                onOpenHistory={(filePath) =>
                  setActiveFileHistory(sessionId, { filePath })
                }
              />
            ))
          )}
        </div>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------
// SummaryStats
// ---------------------------------------------------------------------------

function SummaryStats({
  files,
  added,
  removed,
}: {
  files: number;
  added: number;
  removed: number;
}) {
  return (
    <div className="flex items-center gap-2 text-[11px] tabular-nums shrink-0">
      <span className="text-muted-foreground/70">
        {files} 个文件
      </span>
      {added > 0 && (
        <span className="text-green-600 dark:text-green-400 font-mono">
          +{added}
        </span>
      )}
      {removed > 0 && (
        <span className="text-red-500 dark:text-red-400 font-mono">
          −{removed}
        </span>
      )}
    </div>
  );
}
