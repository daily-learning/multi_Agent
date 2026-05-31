import { describe, it, expect } from "vitest";
import { lineNumberFromSelectionNode } from "./use-code-selection";

describe("lineNumberFromSelectionNode", () => {
  it("finds data-line-number on ancestor tr", () => {
    const container = document.createElement("div");
    const table = document.createElement("table");
    const tr = document.createElement("tr");
    tr.dataset.lineNumber = "12";
    const td = document.createElement("td");
    const text = document.createTextNode("hello");
    td.appendChild(text);
    tr.appendChild(td);
    table.appendChild(tr);
    container.appendChild(table);

    expect(lineNumberFromSelectionNode(text, container)).toBe(12);
  });

  it("returns null when selection is outside container", () => {
    const container = document.createElement("div");
    const outside = document.createTextNode("x");
    document.body.appendChild(outside);
    expect(lineNumberFromSelectionNode(outside, container)).toBeNull();
    outside.remove();
  });
});
