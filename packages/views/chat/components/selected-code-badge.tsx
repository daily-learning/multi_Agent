"use client";

import { useState } from "react";
import { ChevronDown, ChevronUp, Paperclip, X } from "lucide-react";
import { cn } from "@multica/ui/lib/utils";
import { Button } from "@multica/ui/components/ui/button";
import type { SelectedCodeContext } from "@multica/core/types";
import { useT } from "../../i18n";

export interface SelectedCodeBadgeProps {
  context: SelectedCodeContext;
  onClear: () => void;
}

function shortenPath(p: string): string {
  const parts = p.split("/");
  if (parts.length <= 3) return p;
  return "…/" + parts.slice(-2).join("/");
}

export function SelectedCodeBadge({ context, onClear }: SelectedCodeBadgeProps) {
  const { t } = useT("chat");
  const [expanded, setExpanded] = useState(false);

  const lineLabel =
    context.startLine === context.endLine
      ? `L${context.startLine}`
      : `L${context.startLine}-L${context.endLine}`;

  return (
    <div className="mx-2 mt-2 rounded-md border border-border/60 bg-muted/30 text-xs">
      <div className="flex items-center gap-1.5 px-2 py-1.5">
        <Paperclip className="size-3.5 shrink-0 text-muted-foreground" />
        <button
          type="button"
          className="flex min-w-0 flex-1 items-center gap-1 text-left hover:text-foreground"
          onClick={() => setExpanded((v) => !v)}
        >
          <span className="truncate font-medium text-foreground/90">
            {shortenPath(context.filePath)}
          </span>
          <span className="shrink-0 text-muted-foreground">· {lineLabel}</span>
          <span className="shrink-0 text-muted-foreground/60">· v{context.versionNumber}</span>
          {expanded ? (
            <ChevronUp className="size-3 shrink-0 text-muted-foreground" />
          ) : (
            <ChevronDown className="size-3 shrink-0 text-muted-foreground" />
          )}
        </button>
        <Button
          variant="ghost"
          size="icon-xs"
          className="shrink-0 text-muted-foreground hover:text-foreground"
          onClick={onClear}
          aria-label={t(($) => $.code_selection.clear_aria)}
        >
          <X className="size-3.5" />
        </Button>
      </div>
      {expanded && (
        <pre
          className={cn(
            "max-h-32 overflow-auto border-t border-border/40 px-2 py-1.5",
            "font-mono text-[10px] leading-relaxed text-foreground/80 whitespace-pre-wrap",
          )}
        >
          {context.selectedText}
        </pre>
      )}
    </div>
  );
}
