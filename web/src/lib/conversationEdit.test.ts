import { describe, expect, it } from "vitest";
import type { Comment, Conversation, Thread } from "../types";
import { addComment, addReply, addThread, rollbackResolved, setResolved } from "./conversationEdit";

const comment = (id: string, over: Partial<Comment> = {}): Comment => ({ id, kind: "comment", author: "me", isBot: false, avatarUrl: "", createdAt: "2026-01-01T00:00:00Z", url: "", html: "<p>x</p>", ...over });
const thread = (id: string, path: string, line: number | null, over: Partial<Thread> = {}): Thread => ({
  id,
  path,
  line,
  startLine: null,
  side: "RIGHT",
  isResolved: false,
  isOutdated: false,
  diffHunk: "",
  comments: [comment(`${id}-c`, { kind: "inline" })],
  ...over,
});
const conv = (threads: Thread[] = [], comments: Comment[] = []): Conversation => ({ description: { html: "", author: "a", createdAt: "" }, comments, threads, truncated: false });
const ids = (c: Conversation) => c.threads.map((t) => t.id);

describe("addComment", () => {
  it("appends and does not mutate", () => {
    const c = conv([], [comment("a")]);
    const next = addComment(c, comment("b"));
    expect(next.comments.map((x) => x.id)).toEqual(["a", "b"]);
    expect(c.comments).toHaveLength(1);
  });
  it("ignores a comment that is already there", () => {
    const c = conv([], [comment("a")]);
    expect(addComment(c, comment("a"))).toBe(c);
  });
});

describe("addThread", () => {
  it("goes after the last thread at or before its line, in the same file", () => {
    const c = conv([thread("a", "f", 5), thread("b", "f", 20), thread("g", "g", 1)]);
    expect(ids(addThread(c, thread("n", "f", 10)))).toEqual(["a", "n", "b", "g"]);
    expect(ids(addThread(c, thread("n", "f", 5)))).toEqual(["a", "n", "b", "g"]);
    expect(ids(addThread(c, thread("n", "f", 30)))).toEqual(["a", "b", "n", "g"]);
  });
  it("goes first among its file when it is before all of them", () => {
    const c = conv([thread("g", "g", 1), thread("a", "f", 5), thread("b", "f", 20)]);
    expect(ids(addThread(c, thread("n", "f", 2)))).toEqual(["g", "n", "a", "b"]);
  });
  it("a file without threads yet goes last", () => {
    expect(ids(addThread(conv([thread("a", "f", 5)]), thread("n", "z", 1)))).toEqual(["a", "n"]);
    expect(ids(addThread(conv(), thread("n", "z", 1)))).toEqual(["n"]);
  });
  it("ignores threads that lost their line when ordering", () => {
    const c = conv([thread("a", "f", 5), thread("o", "f", null), thread("b", "f", 9)]);
    expect(ids(addThread(c, thread("n", "f", 7)))).toEqual(["a", "n", "o", "b"]);
  });
  it("is idempotent", () => {
    const c = addThread(conv(), thread("n", "f", 1));
    expect(addThread(c, thread("n", "f", 1))).toBe(c);
  });
});

describe("addReply", () => {
  it("appends to the right thread only", () => {
    const c = conv([thread("a", "f", 1), thread("b", "f", 2)]);
    const next = addReply(c, "b", comment("r", { kind: "inline" }));
    expect(next.threads[1]?.comments.map((x) => x.id)).toEqual(["b-c", "r"]);
    expect(next.threads[0]).toBe(c.threads[0]);
    expect(c.threads[1]?.comments).toHaveLength(1);
  });
  it("ignores unknown threads and duplicates", () => {
    const c = conv([thread("a", "f", 1)]);
    expect(addReply(c, "zz", comment("r"))).toBe(c);
    expect(addReply(c, "a", comment("a-c"))).toBe(c);
  });
});

describe("setResolved / rollbackResolved", () => {
  it("flips one thread", () => {
    const c = conv([thread("a", "f", 1), thread("b", "f", 2)]);
    const next = setResolved(c, "a", true);
    expect(next.threads.map((t) => t.isResolved)).toEqual([true, false]);
    expect(setResolved(next, "a", true)).toBe(next);
    expect(setResolved(c, "nope", true)).toBe(c);
  });
  it("rolls back an optimistic change", () => {
    const c = conv([thread("a", "f", 1)]);
    const optimistic = setResolved(c, "a", true);
    expect(rollbackResolved(optimistic, "a", true, false).threads[0]?.isResolved).toBe(false);
  });
  it("does not overwrite a value that changed since", () => {
    const refetched = conv([thread("a", "f", 1, { isResolved: false })]);
    expect(rollbackResolved(refetched, "a", true, false)).toBe(refetched);
  });
});
