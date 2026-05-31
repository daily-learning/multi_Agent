import { describe, it, expect } from "vitest";
import { buildMessageWithSelection } from "./build-message-with-selection";
import type { SelectedCodeContext } from "@multica/core/types";

const ctx: SelectedCodeContext = {
  filePath: "src/auth/login.ts",
  snapshotId: "snap-1",
  versionNumber: 3,
  startLine: 12,
  endLine: 18,
  selectedText: 'const passwordValid = user.password === input.password;\nif (!passwordValid) {\n  throw new Error("Invalid password");\n}',
};

describe("buildMessageWithSelection", () => {
  it("returns userMessage unchanged when no selection", () => {
    expect(buildMessageWithSelection("hello", null)).toBe("hello");
  });

  it("injects file path, version, lines, snippet, and user request", () => {
    const out = buildMessageWithSelection("把这里的密码校验改成 bcrypt", ctx);

    expect(out).toContain("<!-- code-selection:");
    expect(out).toContain('"file": "src/auth/login.ts"');
    expect(out).toContain('"snapshot_id": "snap-1"');
    expect(out).toContain('"version": 3');
    expect(out).toContain('"lines": "12-18"');
    expect(out).toContain("文件：src/auth/login.ts");
    expect(out).toContain("版本：v3");
    expect(out).toContain("行号：L12-L18");
    expect(out).toContain("```ts");
    expect(out).toContain(ctx.selectedText);
    expect(out).toContain("用户要求：\n把这里的密码校验改成 bcrypt");
  });
});
