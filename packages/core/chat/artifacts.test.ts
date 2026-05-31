import { describe, expect, it } from "vitest";
import { extractArtifactTaskId, parseArtifactSummary } from "./artifacts";

describe("extractArtifactTaskId", () => {
  it("returns task_id from metadata", () => {
    expect(
      extractArtifactTaskId({
        version: 1,
        total_changed_files: 1,
        changed_files: [],
        task_id: "abc-123",
      }),
    ).toBe("abc-123");
  });

  it("returns null when task_id missing or invalid", () => {
    expect(extractArtifactTaskId(null)).toBeNull();
    expect(extractArtifactTaskId({})).toBeNull();
    expect(extractArtifactTaskId({ task_id: "" })).toBeNull();
  });
});

describe("parseArtifactSummary", () => {
  it("ignores extra task_id field", () => {
    const { valid } = parseArtifactSummary({
      version: 1,
      total_changed_files: 1,
      changed_files: [{ path: "a.ts", change_type: "modified", size_bytes: 1 }],
      diff_stat: { added: 0, modified: 1 },
      task_id: "abc-123",
    });
    expect(valid).toBe(true);
  });
});
