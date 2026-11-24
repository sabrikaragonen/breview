// @vitest-environment jsdom
import { html } from "diff2html";
import { describe, expect, it } from "vitest";
import { commentTarget, lineRows, rowHasThread, rowInfo } from "./diffRows";

const PATCH = `diff --git a/a.sql b/a.sql
--- a/a.sql
+++ b/a.sql
@@ -3,6 +3,7 @@ foo
 ctx one
-old line
+new line
+added line
 ctx two
 ctx three
@@ -20,3 +21,3 @@ bar
 x
-gone
 y
`;

function render(format: "line-by-line" | "side-by-side"): HTMLElement {
  const host = document.createElement("div");
  host.innerHTML = html(PATCH, { drawFileList: false, outputFormat: format, matching: "lines", diffStyle: "word" });
  return host;
}

const rowOf = (root: HTMLElement, text: string, nth = 0): HTMLTableRowElement => {
  const hits = Array.from(root.querySelectorAll<HTMLTableRowElement>("tr")).filter((tr) => tr.querySelector(".d2h-code-line-ctn")?.textContent === text);
  const tr = hits[nth];
  if (!tr) throw new Error(`no row "${text}"`);
  return tr;
};

describe("unified diff2html output", () => {
  const root = render("line-by-line");
  it("context lines are RIGHT with the new number", () => {
    expect(commentTarget(rowOf(root, "ctx one"))).toEqual({ line: 3, side: "RIGHT" });
    expect(commentTarget(rowOf(root, "x"))).toEqual({ line: 21, side: "RIGHT" });
    expect(rowInfo(rowOf(root, "y"))).toMatchObject({ kind: "ctx", oldLine: 22, newLine: 22, column: "unified" });
  });
  it("added lines are RIGHT with the new number", () => {
    expect(commentTarget(rowOf(root, "added line"))).toEqual({ line: 5, side: "RIGHT" });
    const row = Array.from(root.querySelectorAll<HTMLTableRowElement>("tr")).find((tr) => tr.querySelector("ins"));
    expect(row && commentTarget(row)).toEqual({ line: 4, side: "RIGHT" });
  });
  it("deleted lines are LEFT with the old number", () => {
    expect(commentTarget(rowOf(root, "gone"))).toEqual({ line: 21, side: "LEFT" });
    const row = Array.from(root.querySelectorAll<HTMLTableRowElement>("tr")).find((tr) => tr.querySelector("del"));
    expect(row && commentTarget(row)).toEqual({ line: 4, side: "LEFT" });
  });
  it("hunk headers are not commentable", () => {
    const hdr = Array.from(root.querySelectorAll<HTMLTableRowElement>("tr")).filter((tr) => tr.textContent?.includes("@@"));
    expect(hdr).toHaveLength(2);
    for (const tr of hdr) {
      expect(rowInfo(tr)).toBeNull();
      expect(commentTarget(tr)).toBeNull();
    }
  });
  it("lineRows lists every numbered row", () => {
    expect(lineRows(root)).toHaveLength(9);
  });
});

describe("side-by-side diff2html output", () => {
  const root = render("side-by-side");
  const [left, right] = Array.from(root.querySelectorAll<HTMLElement>(".d2h-file-side-diff"));
  if (!left || !right) throw new Error("expected two tables");
  it("deleted lines live in the left table: LEFT with the old number", () => {
    expect(rowInfo(rowOf(left, "gone"))).toMatchObject({ kind: "del", oldLine: 21, column: "left" });
    expect(commentTarget(rowOf(left, "gone"))).toEqual({ line: 21, side: "LEFT" });
  });
  it("added lines live in the right table: RIGHT with the new number", () => {
    expect(commentTarget(rowOf(right, "added line"))).toEqual({ line: 5, side: "RIGHT" });
  });
  it("context lines are commentable on the right only", () => {
    expect(commentTarget(rowOf(right, "ctx two"))).toEqual({ line: 6, side: "RIGHT" });
    expect(commentTarget(rowOf(left, "ctx two"))).toBeNull();
    expect(rowInfo(rowOf(left, "ctx two"))).toMatchObject({ kind: "ctx", oldLine: 5, column: "left" });
  });
  it("hunk headers and empty placeholders are not commentable", () => {
    for (const side of [left, right]) {
      const info = Array.from(side.querySelectorAll<HTMLTableRowElement>("tr")).filter((tr) => tr.querySelector(".d2h-info, .d2h-emptyplaceholder"));
      expect(info.length).toBeGreaterThanOrEqual(2);
      for (const tr of info) expect(commentTarget(tr)).toBeNull();
    }
  });
});

describe("rowHasThread", () => {
  it("matches the numbering of the thread's side", () => {
    const ctx = { kind: "ctx", oldLine: 5, newLine: 6, column: "unified" } as const;
    expect(rowHasThread(ctx, { line: 6, side: "RIGHT" })).toBe(true);
    expect(rowHasThread(ctx, { line: 5, side: "LEFT" })).toBe(true);
    expect(rowHasThread(ctx, { line: 5, side: "RIGHT" })).toBe(false);
    expect(rowHasThread(ctx, { line: null, side: "RIGHT" })).toBe(false);
    expect(rowHasThread({ kind: "del", oldLine: 4, newLine: null, column: "unified" }, { line: 4, side: "RIGHT" })).toBe(false);
  });
});
