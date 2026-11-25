import { describe, expect, it } from "vitest";
import {
  classify,
  classifyAll,
  fingerprintOr,
  idsInState,
  legacyViewedKey,
  migrateLegacy,
  parseViewed,
  progressOf,
  serializeViewed,
  toggled,
  viewedKeyV2,
  viewedReducer,
} from "./viewedState";
import type { ViewedMap } from "../types/since";

const e = (fingerprint: string, headSha = "aaa", viewedAt = 1): ViewedMap[string] => ({ fingerprint, headSha, viewedAt });

describe("keys", () => {
  it("v2 has no head sha, v1 does", () => {
    expect(viewedKeyV2("o/r", 7)).toBe("breview:viewed2:o/r#7");
    expect(legacyViewedKey("o/r", 7, "abc")).toBe("breview:viewed:o/r#7@abc");
  });
});

describe("parse / serialize", () => {
  it("round-trips", () => {
    const m: ViewedMap = { a: e("f1", "h1", 5), b: e("f2") };
    expect(parseViewed(serializeViewed(m))).toEqual(m);
  });
  it("ignores garbage and malformed entries", () => {
    expect(parseViewed(null)).toEqual({});
    expect(parseViewed("not json")).toEqual({});
    expect(parseViewed("[1,2]")).toEqual({});
    expect(parseViewed(JSON.stringify({ v: 2, items: { ok: e("f"), bad: { fingerprint: 1 }, worse: "x" } }))).toEqual({ ok: e("f") });
  });
});

describe("reducer", () => {
  it("marks with fingerprint, head and time", () => {
    expect(viewedReducer({}, { type: "mark", id: "a", fingerprint: "f", headSha: "h", now: 9 })).toEqual({ a: { fingerprint: "f", headSha: "h", viewedAt: 9 } });
  });
  it("re-marking replaces the entry", () => {
    const next = viewedReducer({ a: e("old", "h0", 1) }, { type: "mark", id: "a", fingerprint: "new", headSha: "h1", now: 2 });
    expect(next.a).toEqual({ fingerprint: "new", headSha: "h1", viewedAt: 2 });
  });
  it("unmark removes, and is a no-op (same object) for an unknown id", () => {
    const s = { a: e("f"), b: e("g") };
    expect(viewedReducer(s, { type: "unmark", id: "a" })).toEqual({ b: e("g") });
    expect(viewedReducer(s, { type: "unmark", id: "zzz" })).toBe(s);
  });
  it("merge never overwrites existing entries", () => {
    const s = { a: e("mine") };
    expect(viewedReducer(s, { type: "merge", entries: { a: e("theirs"), b: e("x") } })).toEqual({ a: e("mine"), b: e("x") });
    expect(viewedReducer(s, { type: "merge", entries: { a: e("theirs") } })).toBe(s);
  });
  it("does not mutate its input", () => {
    const s = Object.freeze({ a: e("f") });
    viewedReducer(s, { type: "unmark", id: "a" });
    viewedReducer(s, { type: "mark", id: "b", fingerprint: "x", headSha: "h", now: 1 });
    expect(s).toEqual({ a: e("f") });
  });
});

describe("three-state classification", () => {
  it("new / viewed / updated", () => {
    expect(classify(undefined, "f")).toBe("new");
    expect(classify(e("f"), "f")).toBe("viewed");
    expect(classify(e("f"), "g")).toBe("updated");
  });
  it("a different head sha alone does not matter", () => {
    expect(classify(e("f", "old-head"), "f")).toBe("viewed");
  });
  it("classifies a whole review", () => {
    const fps = new Map([["a", "1"], ["b", "2"], ["c", "3"]]);
    const states = classifyAll(fps, { a: e("1"), b: e("old") });
    expect([...states]).toEqual([["a", "viewed"], ["b", "updated"], ["c", "new"]]);
    expect([...idsInState(states, "updated")]).toEqual(["b"]);
  });
  it("ticking an updated item marks it viewed at the new fingerprint, ticking a viewed one clears it", () => {
    const s = { a: e("old", "h0") };
    const marked = toggled(s, "a", "new", "h1", 7);
    expect(marked.a).toEqual({ fingerprint: "new", headSha: "h1", viewedAt: 7 });
    expect(toggled(marked, "a", "new", "h1", 8)).toEqual({});
    expect(toggled({}, "z", "f", "h", 1).z?.fingerprint).toBe("f");
  });
});

describe("progress counts only viewed", () => {
  it("excludes updated and new", () => {
    const fps = new Map([["a", "1"], ["b", "2"], ["c", "3"], ["d", "4"]]);
    const states = classifyAll(fps, { a: e("1"), b: e("old"), c: e("3") });
    expect(progressOf(["a", "b", "c", "d"], states)).toEqual({ reviewed: 2, total: 4 });
    expect(progressOf([], states)).toEqual({ reviewed: 0, total: 0 });
  });
});

describe("legacy migration", () => {
  const fps = new Map([["a", "fa"], ["file::x", "fx"]]);
  it("turns the viewed list of the current head into entries at current fingerprints", () => {
    const m = migrateLegacy(JSON.stringify(["a", "file::x", "gone"]), fps, "head1", 42);
    expect(m).toEqual({ a: { fingerprint: "fa", headSha: "head1", viewedAt: 42 }, "file::x": { fingerprint: "fx", headSha: "head1", viewedAt: 42 } });
  });
  it("tolerates missing, corrupt and non-array data", () => {
    expect(migrateLegacy(null, fps, "h", 1)).toEqual({});
    expect(migrateLegacy("{", fps, "h", 1)).toEqual({});
    expect(migrateLegacy('{"a":1}', fps, "h", 1)).toEqual({});
    expect(migrateLegacy(JSON.stringify([1, null, "a"]), fps, "h", 1)).toEqual({ a: { fingerprint: "fa", headSha: "h", viewedAt: 1 } });
  });
});

describe("fingerprintOr", () => {
  it("falls back to a head-bound value for reviews without fingerprints", () => {
    expect(fingerprintOr("abc", "h")).toBe("abc");
    expect(fingerprintOr(undefined, "h")).toBe("head:h");
    expect(fingerprintOr("", "h")).toBe("head:h");
  });
});
