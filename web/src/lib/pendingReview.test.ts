import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Conversation, Thread } from "../types";
import type { PendingComment } from "../types/review";
import { buildDiffIndex, buildSubmit, findAnchor, fileLines, loadPending, pendingKey, pendingReducer, pendingStatus, savePending, submitProblem, withStatus, type DiffIndex } from "./pendingReview";
import { groupByFile, pendingByCard, pendingCounts } from "./pendingGroups";
import { applyReview, viewerReviewLabel } from "./reviewEdit";

const PATCH = ["@@ -1,4 +1,5 @@", " select", "-  a,", "+  a2,", "+  b,", " from t", " where x"].join("\n");

const pc = (id: string, over: Partial<PendingComment> = {}): PendingComment => ({
  id,
  path: "a.sql",
  line: 2,
  side: "RIGHT",
  body: `body ${id}`,
  anchor: "  a2,",
  headSha: "h1",
  createdAt: "2026-01-01T00:00:00Z",
  ...over,
});
const idx = (patch = PATCH, path = "a.sql"): DiffIndex => new Map([[path, fileLines(patch)]]);

describe("fileLines / buildDiffIndex", () => {
  it("maps both sides; context lines exist on both", () => {
    const f = fileLines(PATCH);
    expect([...f.left]).toEqual([[1, "select"], [2, "  a,"], [3, "from t"], [4, "where x"]]);
    expect([...f.right]).toEqual([[1, "select"], [2, "  a2,"], [3, "  b,"], [4, "from t"], [5, "where x"]]);
  });
  it("indexes asset files, other files and pipeline definitions; skips binary and empty patches", () => {
    const f = (path: string, patch = PATCH, binary = false) => ({ path, patch, binary, status: "modified", additions: 0, deletions: 0 });
    const index = buildDiffIndex({
      nodes: [{ files: [f("n.sql"), f("bin.png", "", true)] }] as never,
      otherFiles: [f("README.md")] as never,
      pipelines: [{ definitionFile: f("p/pipeline.yml") }, {}] as never,
    });
    expect([...index.keys()].sort()).toEqual(["README.md", "n.sql", "p/pipeline.yml"]);
  });
});

describe("pendingReducer", () => {
  it("adds, ignores a duplicate id, edits and deletes without mutating", () => {
    const s0: readonly PendingComment[] = [];
    const s1 = pendingReducer(s0, { type: "add", comment: pc("a") });
    const s2 = pendingReducer(s1, { type: "add", comment: pc("b", { line: 3 }) });
    expect(pendingReducer(s2, { type: "add", comment: pc("a") })).toBe(s2);
    expect(s0).toEqual([]);
    const s3 = pendingReducer(s2, { type: "edit", id: "a", body: "new" });
    expect(s3.map((c) => c.body)).toEqual(["new", "body b"]);
    expect(s2[0]?.body).toBe("body a");
    expect(pendingReducer(s3, { type: "delete", id: "a" }).map((c) => c.id)).toEqual(["b"]);
    expect(pendingReducer(s3, { type: "remove", ids: ["a", "b"] })).toEqual([]);
    expect(pendingReducer(s3, { type: "delete", id: "zz" })).toHaveLength(2);
  });
  it("moves a comment to a new line and drops a stale range", () => {
    const s = pendingReducer([pc("a", { startLine: 1 })], { type: "move", id: "a", line: 4, anchor: "from t", headSha: "h2" });
    expect(s[0]).toMatchObject({ line: 4, anchor: "from t", headSha: "h2" });
    expect(s[0]).not.toHaveProperty("startLine");
  });
});

describe("pendingStatus", () => {
  it("is fine on the head it was written against", () => {
    expect(pendingStatus(pc("a"), idx(), "h1")).toEqual({ outdated: false, reason: "" });
  });
  it("is outdated when the line is gone from the diff", () => {
    expect(pendingStatus(pc("a", { line: 40 }), idx(), "h1")).toEqual({ outdated: true, reason: "outdated: line changed" });
    expect(pendingStatus(pc("a", { side: "LEFT", line: 9 }), idx(), "h1").outdated).toBe(true);
  });
  it("is outdated when the file is no longer in the diff", () => {
    expect(pendingStatus(pc("a", { path: "gone.sql" }), idx(), "h1")).toEqual({ outdated: true, reason: "outdated: file is no longer changed" });
  });
  it("after a head change, the line must still be the same text", () => {
    expect(pendingStatus(pc("a"), idx(), "h2").outdated).toBe(false);
    expect(pendingStatus(pc("a", { line: 3 }), idx(), "h2")).toMatchObject({ outdated: true });
    // a comment written without an anchor is only checked for existence
    expect(pendingStatus(pc("a", { line: 3, anchor: "" }), idx(), "h2").outdated).toBe(false);
  });
  it("sees a LEFT comment on a deleted line", () => {
    expect(pendingStatus(pc("a", { side: "LEFT", line: 2, anchor: "  a," }), idx(), "h2").outdated).toBe(false);
  });
});

describe("findAnchor", () => {
  const moved = "@@ -1,3 +1,6 @@\n x\n y\n z\n+q\n+  a2,\n w";
  it("finds the same text at its new number, nearest to the old one", () => {
    expect(findAnchor(pc("a", { line: 2 }), idx(moved))).toBe(5);
  });
  it("prefers the nearest of several equal lines", () => {
    const dup = fileLines("@@ -1,0 +1,9 @@\n+  a2,\n+1\n+2\n+3\n+4\n+  a2,\n+5\n+6\n+  a2,");
    expect(findAnchor(pc("a", { line: 7 }), new Map([["a.sql", dup]]))).toBe(6);
  });
  it("is null without text to look for or without a match", () => {
    expect(findAnchor(pc("a", { anchor: "" }), idx())).toBeNull();
    expect(findAnchor(pc("a", { anchor: "nope" }), idx())).toBeNull();
    expect(findAnchor(pc("a", { path: "gone" }), idx())).toBeNull();
  });
});

describe("buildSubmit", () => {
  const items = withStatus([pc("a", { line: 2 }), pc("b", { line: 40 }), pc("c", { line: 4, startLine: 3, side: "RIGHT", anchor: "from t" }), pc("d", { line: 4, startLine: 4, anchor: "from t" })], idx(), "h1");
  it("leaves outdated comments out and keeps ranges", () => {
    expect(buildSubmit("COMMENT", " summary ", items)).toEqual({
      event: "COMMENT",
      body: "summary",
      comments: [
        { path: "a.sql", line: 2, side: "RIGHT", body: "body a" },
        { path: "a.sql", line: 4, side: "RIGHT", startLine: 3, body: "body c" },
        { path: "a.sql", line: 4, side: "RIGHT", body: "body d" },
      ],
    });
  });
  it("omits an empty summary and sends a plain approval", () => {
    expect(buildSubmit("APPROVE", "  ", [])).toEqual({ event: "APPROVE", comments: [] });
    expect(buildSubmit("REQUEST_CHANGES", "fix", [])).toEqual({ event: "REQUEST_CHANGES", body: "fix", comments: [] });
  });
});

describe("submitProblem", () => {
  it("mirrors the backend rules", () => {
    expect(submitProblem("APPROVE", "", 0, false)).toBe("");
    expect(submitProblem("COMMENT", "", 0, false)).not.toBe("");
    expect(submitProblem("COMMENT", "", 1, false)).toBe("");
    expect(submitProblem("COMMENT", "hi", 0, false)).toBe("");
    expect(submitProblem("REQUEST_CHANGES", " ", 3, false)).toMatch(/summary is required/);
    expect(submitProblem("REQUEST_CHANGES", "x", 0, false)).toBe("");
    expect(submitProblem("APPROVE", "", 0, true)).toMatch(/own pull request/);
    expect(submitProblem("COMMENT", "x", 0, true)).toBe("");
    expect(submitProblem("COMMENT", "x", 101, false)).toMatch(/at most 100/);
  });
});

describe("persistence", () => {
  let store: Map<string, string>;
  beforeEach(() => {
    store = new Map();
    vi.stubGlobal("window", {
      localStorage: { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => void store.set(k, v), removeItem: (k: string) => void store.delete(k) },
    });
  });
  it("round-trips per PR and removes the key when empty", () => {
    savePending("o/r", 5, [pc("a"), pc("b", { startLine: 1 })]);
    expect(loadPending("o/r", 5).map((c) => c.id)).toEqual(["a", "b"]);
    expect(loadPending("o/r", 6)).toEqual([]);
    savePending("o/r", 5, []);
    expect(store.get(pendingKey("o/r", 5)) ?? null).toBeNull();
  });
  it("ignores corrupt data and malformed entries", () => {
    store.set(pendingKey("o/r", 5), "{nope");
    expect(loadPending("o/r", 5)).toEqual([]);
    store.set(pendingKey("o/r", 5), JSON.stringify([pc("a"), { id: 1 }, null, { ...pc("b"), side: "UP" }]));
    expect(loadPending("o/r", 5).map((c) => c.id)).toEqual(["a"]);
  });
});

describe("grouping", () => {
  const items = withStatus([pc("a"), pc("b", { line: 40 }), pc("c", { path: "R.md", line: 1 }), pc("d", { path: "other.txt" })], new Map([...idx(), ["R.md", fileLines("@@ -0,0 +1 @@\n+hi")]]), "h1");
  it("groups by card and counts outdated separately", () => {
    const nodes = [{ id: "n1", path: "a.sql", files: [{ path: "a.sql" }] }] as never;
    const files = [{ id: "file::R.md", path: "R.md", file: {} }] as never;
    const g = pendingByCard(items, nodes, files);
    expect([...g.keys()]).toEqual(["n1", "file::R.md"]);
    expect([...pendingCounts(g)]).toEqual([["n1", { total: 2, outdated: 1 }], ["file::R.md", { total: 1, outdated: 0 }]]);
  });
  it("groups by file and sorts by line", () => {
    const g = groupByFile(items);
    expect(g.map((x) => [x.path, x.items.map((i) => i.comment.id)])).toEqual([["a.sql", ["a", "b"]], ["R.md", ["c"]], ["other.txt", ["d"]]]);
  });
});

describe("applyReview", () => {
  const thread = (id: string, line: number): Thread => ({ id, path: "a.sql", line, startLine: null, side: "RIGHT", isResolved: false, isOutdated: false, diffHunk: "", comments: [{ id: `${id}c`, kind: "inline", author: "me", isBot: false, avatarUrl: "", createdAt: "", url: "", html: "" }] });
  const conv: Conversation = { description: { html: "", author: "x", createdAt: "" }, comments: [], threads: [thread("T0", 1)], truncated: false };
  it("splices the threads and records the viewer's review", () => {
    const next = applyReview(conv, { url: "u", state: "APPROVED", threads: [thread("T1", 5), thread("T0", 1)] }, "2026-02-02T00:00:00Z");
    expect(next.threads.map((t) => t.id)).toEqual(["T0", "T1"]);
    expect(next.viewerLatestReview).toEqual({ state: "APPROVED", submittedAt: "2026-02-02T00:00:00Z", url: "u" });
    expect(conv.viewerLatestReview).toBeUndefined();
  });
  it("labels the verdicts", () => {
    expect([viewerReviewLabel("APPROVED"), viewerReviewLabel("CHANGES_REQUESTED"), viewerReviewLabel("COMMENTED"), viewerReviewLabel("DISMISSED")]).toEqual(["You approved", "You requested changes", "You commented", null]);
  });
});
