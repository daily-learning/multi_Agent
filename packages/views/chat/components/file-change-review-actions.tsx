"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Check, X } from "lucide-react";
import { Button } from "@multica/ui/components/ui/button";
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@multica/ui/components/ui/tooltip";
import { cn } from "@multica/ui/lib/utils";
import { api } from "@multica/core/api";
import { revertFileChangeOnLocalDaemon } from "@multica/core/daemon/revert-local";
import { codeArtifactsKeys } from "@multica/core/chat/queries";
import type { FileChangeSummary } from "@multica/core/types";

export interface FileChangeReviewActionsProps {
  sessionId: string;
  changeSetId: string;
  fileChange: FileChangeSummary;
}

export function FileChangeReviewActions({
  sessionId,
  changeSetId,
  fileChange,
}: FileChangeReviewActionsProps) {
  const qc = useQueryClient();

  const mutation = useMutation({
    mutationFn: async (status: "accepted" | "rejected") => {
      const result = await api.updateFileChangeReview(
        sessionId,
        fileChange.id,
        status,
      );
      if (status === "rejected" && result.revert) {
        await revertFileChangeOnLocalDaemon(result.revert);
      }
      return result;
    },
    onSuccess: () => {
      qc.invalidateQueries({
        queryKey: codeArtifactsKeys.fileChanges(sessionId, changeSetId),
      });
    },
  });

  const isPending = mutation.isPending;
  const current = fileChange.review_status;
  const canAccept = current !== "accepted";
  const canReject = current !== "rejected";

  return (
    <div
      className="flex items-center gap-0.5"
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => e.stopPropagation()}
    >
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              disabled={isPending || !canAccept}
              onClick={() => {
                if (canAccept) mutation.mutate("accepted");
              }}
              className={cn(
                "transition-colors",
                current === "accepted"
                  ? "text-green-600 dark:text-green-400"
                  : "text-muted-foreground/60 hover:text-green-600 dark:hover:text-green-400",
              )}
            />
          }
        >
          <Check className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent side="top">接受变更</TooltipContent>
      </Tooltip>

      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              disabled={isPending || !canReject}
              onClick={() => {
                if (canReject) mutation.mutate("rejected");
              }}
              className={cn(
                "transition-colors",
                current === "rejected"
                  ? "text-red-500 dark:text-red-400"
                  : "text-muted-foreground/60 hover:text-red-500 dark:hover:text-red-400",
              )}
            />
          }
        >
          <X className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent side="top">拒绝变更并撤回文件</TooltipContent>
      </Tooltip>
    </div>
  );
}
