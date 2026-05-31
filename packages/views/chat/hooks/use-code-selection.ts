"use client";

import { useCallback, useEffect, type RefObject } from "react";
import { useChatStore } from "@multica/core/chat";
import type { SelectedCodeContext } from "@multica/core/types";

/** Walk DOM from a selection endpoint to the nearest line row inside container. */
export function lineNumberFromSelectionNode(
  node: Node | null,
  container: HTMLElement,
): number | null {
  let current: Node | null = node;
  while (current && current !== container) {
    if (current instanceof Element) {
      const row = current.closest("[data-line-number]");
      if (row instanceof HTMLElement && container.contains(row)) {
        const num = Number(row.dataset.lineNumber);
        if (!Number.isNaN(num)) return num;
      }
    }
    current = current.parentNode;
  }
  return null;
}

export interface UseCodeSelectionOptions {
  containerRef: RefObject<HTMLElement | null>;
  sessionId: string;
  filePath: string;
  snapshotId: string;
  versionNumber: number;
  enabled?: boolean;
}

/**
 * On mouseup, if the user selected text inside FileContentViewer, persist
 * the selection as SelectedCodeContext for the active chat session.
 */
export function useCodeSelection({
  containerRef,
  sessionId,
  filePath,
  snapshotId,
  versionNumber,
  enabled = true,
}: UseCodeSelectionOptions) {
  const setSelectedCodeContext = useChatStore((s) => s.setSelectedCodeContext);

  const handleMouseUp = useCallback(() => {
    if (!enabled) return;
    const container = containerRef.current;
    if (!container) return;

    const selection = window.getSelection();
    if (!selection || selection.isCollapsed || selection.rangeCount === 0) return;

    const selectedText = selection.toString();
    if (!selectedText.trim()) return;

    const range = selection.getRangeAt(0);
    if (!container.contains(range.commonAncestorContainer)) return;

    const anchorLine = lineNumberFromSelectionNode(selection.anchorNode, container);
    const focusLine = lineNumberFromSelectionNode(selection.focusNode, container);
    if (anchorLine == null || focusLine == null) return;

    const context: SelectedCodeContext = {
      filePath,
      snapshotId,
      versionNumber,
      startLine: Math.min(anchorLine, focusLine),
      endLine: Math.max(anchorLine, focusLine),
      selectedText,
    };

    setSelectedCodeContext(sessionId, context);
  }, [
    enabled,
    containerRef,
    sessionId,
    filePath,
    snapshotId,
    versionNumber,
    setSelectedCodeContext,
  ]);

  useEffect(() => {
    if (!enabled) return;
    document.addEventListener("mouseup", handleMouseUp);
    return () => document.removeEventListener("mouseup", handleMouseUp);
  }, [enabled, handleMouseUp]);
}
