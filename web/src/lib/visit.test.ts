import { describe, expect, it } from "vitest";
import type { ItemState } from "../types/since";
import { changedSinceVisit, filterIds, makeVisit, parseVisit, stepIds, visitChanged, visitQualifies, visitSummary, VISIT_MIN_VISIBLE_MS } from "./visit";

const fps = (o: Record<string, string>) => new Map(Object.entries(o));

describe("visit rule", () => {
  it("a visit needs 5 s of visible time", () => {
    expect(VISIT_MIN_VISIBLE_MS).toBe(5000);
    expect(visitQualifies(0)).toBe(false);
    expect(visitQualifies(4999)).toBe(false);
    expect(visitQualifies(5000)).toBe(true);
    expect(visitQualifies(60_000)).toBe(true);
  });
});

describe("visit record", () => {
  it("round-trips through JSON", () => {
    const v = makeVisit("h1", fps({ a: "1", b: "2" }), 99);
    expect(parseVisit(JSON.stringify(v))).toEqual(v);
  });
  it("rejects malformed records", () => {
    expect(parseVisit(null)).toBeNull();
    expect(parseVisit("{")).toBeNull();
    expect(parseVisit('{"headSha":1}')).toBeNull();
    expect(parseVisit('{"headSha":"h","at":1}')).toEqual({ headSha: "h", at: 1, fingerprints: {} });
  });
  it("visitChanged detects head and fingerprint differences only", () => {
    const v = makeVisit("h1", fps({ a: "1" }), 1);
    expect(visitChanged(null, v)).toBe(true);
    expect(visitChanged(v, makeVisit("h1", fps({ a: "1" }), 2))).toBe(false);
    expect(visitChanged(v, makeVisit("h2", fps({ a: "1" }), 2))).toBe(true);
    expect(visitChanged(v, makeVisit("h1", fps({ a: "2" }), 2))).toBe(true);
    expect(visitChanged(v, makeVisit("h1", fps({ a: "1", b: "1" }), 2))).toBe(true);
  });
});

describe("changed since the last visit", () => {
  const last = makeVisit("old", fps({ a: "1", b: "2", c: "3" }), 1);
  it("lists changed and new items, not unchanged or removed ones", () => {
    expect([...changedSinceVisit(fps({ a: "1", b: "X", d: "4" }), last)].sort()).toEqual(["b", "d"]);
  });
  it("is empty without a visit", () => {
    expect(changedSinceVisit(fps({ a: "1" }), null).size).toBe(0);
  });
  it("summary only appears when the head moved", () => {
    const changed = new Set(["b", "d"]);
    expect(visitSummary(last, "new", changed)).toEqual({ from: "old", to: "new", changed: 2 });
    expect(visitSummary(last, "old", changed)).toBeNull();
    expect(visitSummary(null, "new", changed)).toBeNull();
  });
});

describe("filters", () => {
  const states = new Map<string, ItemState>([["a", "viewed"], ["b", "updated"], ["c", "new"], ["d", "viewed"]]);
  const input = { ids: ["a", "b", "c", "d"], states, changed: new Set(["b", "d", "ghost"]) };
  it("all = no filtering", () => {
    expect(filterIds("all", input)).toBeNull();
  });
  it("unreviewed = new + updated", () => {
    expect([...(filterIds("unreviewed", input) ?? [])]).toEqual(["b", "c"]);
  });
  it("updated = changed since the last visit, within the items", () => {
    expect([...(filterIds("updated", input) ?? [])]).toEqual(["b", "d"]);
  });
  it("stepping walks only the filtered ids, in order, until cleared", () => {
    const order = ["d", "c", "b", "a"];
    expect(stepIds(order, new Set(["b", "d"]))).toEqual(["d", "b"]);
    expect(stepIds(order, null)).toEqual(order);
    expect(stepIds(order, new Set())).toEqual([]);
  });
});
