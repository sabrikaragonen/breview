import { describe, expect, it } from "vitest";
import { buildLineMap, parsePatch } from "./sectionLines";

// A code section as the backend emits it: real numbers on both sides (the definition above added one line).
const code = ["diff --git a/a.sql b/a.sql", "--- a/a.sql", "+++ b/a.sql", "@@ -5,3 +6,4 @@", " ", " select 1", " from t", "+where x", ""].join("\n");

describe("parsePatch", () => {
  it("numbers every row from the hunk header", () => {
    expect(parsePatch(code).map((e) => [e.kind, e.old, e.new])).toEqual([
      [" ", 5, 6],
      [" ", 6, 7],
      [" ", 7, 8],
      ["+", null, 9],
    ]);
  });
});

describe("buildLineMap", () => {
  it("keeps the section's own numbers, which are the file's real ones", () => {
    const map = buildLineMap("", code);
    expect(map?.added.get(9)).toBe(9);
    expect(map?.contextByNew.get(7)).toEqual({ old: 6, new: 7 });
    expect(map?.contextByOld.get(6)).toEqual({ old: 6, new: 7 });
  });
});
