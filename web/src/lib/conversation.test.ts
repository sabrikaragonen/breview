import { describe, expect, it } from "vitest";
import type { AssetNode, Comment, Conversation, FileDiff, Thread } from "../types";
import { buildPathIndex, conversationBadge, groupByPath, hunkTail, isBareReview, lineLabel, matchesFilter, reviewSentence, sortThreads, threadMatches, threadsByNode } from "./conversation";

const file = (path: string, oldPath?: string): FileDiff => ({ path, ...(oldPath ? { oldPath } : {}), status: "modified", patch: "", binary: false, additions: 0, deletions: 0 });
const node = (id: string, over: Partial<AssetNode> = {}): AssetNode => ({ id, name: id, pipelineId: "p", type: "sql", status: "modified", impacted: false, external: false, files: [], ...over });
const comment = (over: Partial<Comment> = {}): Comment => ({ id: "c", kind: "inline", author: "a", isBot: false, avatarUrl: "", createdAt: "2026-01-01T00:00:00Z", url: "", html: "<p>x</p>", ...over });
const thread = (id: string, path: string, over: Partial<Thread> = {}): Thread => ({ id, path, line: 1, startLine: null, side: "RIGHT", isResolved: false, isOutdated: false, diffHunk: "", comments: [comment()], ...over });

describe("thread to node mapping", () => {
  const nodes = [
    node("a", { files: [file("x/a.sql")], path: "x/a.sql" }),
    node("b", { files: [file("x/b_new.sql", "x/b_old.sql")] }),
    node("c", { path: "x/c.yml" }), // unchanged neighbour: only has a path
  ];
  it("matches path, oldPath and node.path", () => {
    const m = threadsByNode(nodes, [thread("1", "x/a.sql"), thread("2", "x/b_old.sql"), thread("3", "x/b_new.sql"), thread("4", "x/c.yml")]);
    expect(m.get("a")?.map((t) => t.id)).toEqual(["1"]);
    expect(m.get("b")?.map((t) => t.id)).toEqual(["2", "3"]);
    expect(m.get("c")?.map((t) => t.id)).toEqual(["4"]);
  });
  it("omits threads on files outside any asset", () => {
    const m = threadsByNode(nodes, [thread("1", "README.md")]);
    expect(m.size).toBe(0);
  });
  it("lets the first node win a shared path", () => {
    const idx = buildPathIndex([node("a", { path: "p" }), node("b", { path: "p" })]);
    expect(idx.get("p")).toBe("a");
  });
});

describe("badge and ordering", () => {
  const conv: Conversation = {
    description: { html: "", author: "a", createdAt: "" },
    comments: [comment({ kind: "comment" }), comment({ kind: "review" })],
    threads: [thread("1", "a", { isResolved: true }), thread("2", "a"), thread("3", "b")],
    truncated: false,
  };
  it("counts timeline comments plus unresolved threads", () => expect(conversationBadge(conv)).toBe(4));
  it("sorts unresolved first and keeps order otherwise", () => {
    expect(sortThreads(conv.threads).map((t) => t.id)).toEqual(["2", "3", "1"]);
  });
  it("groups by path in first-seen order", () => {
    expect(groupByPath(conv.threads).map((g) => [g.path, g.threads.length])).toEqual([["a", 2], ["b", 1]]);
  });
});

describe("lineLabel", () => {
  it("formats single, ranged and missing lines", () => {
    expect(lineLabel({ line: 42, startLine: null })).toBe("L42");
    expect(lineLabel({ line: 42, startLine: 42 })).toBe("L42");
    expect(lineLabel({ line: 42, startLine: 40 })).toBe("L40–42");
    expect(lineLabel({ line: null, startLine: null })).toBe("");
    expect(lineLabel({ line: null, startLine: 7 })).toBe("L7");
  });
});

describe("hunkTail", () => {
  const hunk = ["@@ -1,9 +1,9 @@", " a", " b", "-c", "+C", " d", " e", " f", "+g"].join("\n");
  it("keeps the last lines and classifies them", () => {
    const t = hunkTail(hunk, 6);
    expect(t).toHaveLength(6);
    expect(t.map((l) => l.kind)).toEqual(["del", "add", "ctx", "ctx", "ctx", "add"]);
    expect(t[t.length - 1]).toEqual({ kind: "add", text: "+g" });
  });
  it("keeps the header only when it is all there is", () => {
    expect(hunkTail("@@ -1 +1 @@")).toEqual([{ kind: "hdr", text: "@@ -1 +1 @@" }]);
    expect(hunkTail("")).toEqual([{ kind: "ctx", text: "" }]);
  });
});

describe("filters and review sentences", () => {
  it("filters humans and bots; a thread matches when any comment does", () => {
    expect(matchesFilter({ isBot: true }, "humans")).toBe(false);
    expect(matchesFilter({ isBot: true }, "bots")).toBe(true);
    expect(matchesFilter({ isBot: false }, "all")).toBe(true);
    const mixed = thread("m", "a", { comments: [comment({ isBot: true }), comment({ isBot: false })] });
    expect(threadMatches(mixed, "humans")).toBe(true);
    expect(threadMatches(mixed, "bots")).toBe(true);
  });
  it("describes bare reviews", () => {
    expect(isBareReview(comment({ kind: "review", html: "  " }))).toBe(true);
    expect(isBareReview(comment({ kind: "review", html: "<p>x</p>" }))).toBe(false);
    expect(reviewSentence({ author: "jo", reviewState: "APPROVED" })).toBe("jo approved");
    expect(reviewSentence({ author: "jo", reviewState: "CHANGES_REQUESTED" })).toBe("jo requested changes");
    expect(reviewSentence({ author: "jo" })).toBe("jo reviewed");
  });
});
