import { describe, expect, it } from "vitest";
import type { AssetNode, Edge } from "../types";
import { ancestors, buildAdjacency, changedAncestors, changedOrder, computeScope, descendants, hiddenNeighbourCounts, topoOrder } from "./graph";

const node = (id: string, o: Partial<AssetNode> = {}): AssetNode => ({
  id, name: id, pipelineId: "p", type: "bq.sql", status: "unchanged", impacted: false, external: false, files: [], ...o,
});
const edge = (source: string, target: string): Edge => ({ id: `${source}->${target}`, source, target, status: "unchanged" });

// x -> a(mod) -> b(impacted) -> c(impacted);  y -> b ;  a -> d(unchanged, hidden branch) ; z isolated
const nodes = [
  node("x"), node("a", { status: "modified" }), node("b", { impacted: true }), node("c", { impacted: true }),
  node("y"), node("d"), node("z"),
];
const edges = [edge("x", "a"), edge("a", "b"), edge("b", "c"), edge("y", "b"), edge("a", "d")];
const adj = buildAdjacency(nodes, edges);
const none = new Set<string>();

describe("ancestors / descendants", () => {
  it("walks transitively", () => {
    expect([...ancestors("c", adj)].sort()).toEqual(["a", "b", "x", "y"]);
    expect([...descendants("a", adj)].sort()).toEqual(["b", "c", "d"]);
    expect(descendants("z", adj).size).toBe(0);
  });
  it("survives cycles", () => {
    const cyc = buildAdjacency([node("p"), node("q")], [edge("p", "q"), edge("q", "p")]);
    expect([...descendants("p", cyc)]).toEqual(["q"]);
  });
});

describe("computeScope", () => {
  it("changed only", () => {
    expect([...computeScope(nodes, adj, { mode: "changed", expanded: none, pipelineId: null })]).toEqual(["a"]);
  });
  it("changed + neighbours includes direct upstreams and impacted downstream", () => {
    const s = computeScope(nodes, adj, { mode: "neighbours", expanded: none, pipelineId: null });
    expect([...s].sort()).toEqual(["a", "b", "c", "x"]);
  });
  it("full lineage shows everything", () => {
    expect(computeScope(nodes, adj, { mode: "full", expanded: none, pipelineId: null }).size).toBe(nodes.length);
  });
  it("expanding a node reveals its hidden neighbours", () => {
    const s = computeScope(nodes, adj, { mode: "neighbours", expanded: new Set(["b"]), pipelineId: null });
    expect(s.has("y")).toBe(true);
    expect(s.has("d")).toBe(false);
  });
  it("pipeline filter keeps cross-pipeline neighbours", () => {
    const ns = [node("u", { pipelineId: "q" }), node("m", { status: "modified" }), node("o", { pipelineId: "q", status: "modified" })];
    const a = buildAdjacency(ns, [edge("u", "m")]);
    const s = computeScope(ns, a, { mode: "neighbours", expanded: none, pipelineId: "p" });
    expect([...s].sort()).toEqual(["m", "u"]);
  });
});

describe("hiddenNeighbourCounts", () => {
  it("counts neighbours outside the visible set", () => {
    const counts = hiddenNeighbourCounts(new Set(["a", "b", "c", "x"]), adj);
    expect(counts.get("a")).toBe(1); // d
    expect(counts.get("b")).toBe(1); // y
    expect(counts.has("c")).toBe(false);
  });
});

describe("topoOrder / changedOrder", () => {
  it("orders upstream before downstream deterministically", () => {
    const o = topoOrder(["c", "b", "a", "x", "y"], edges);
    expect(o.indexOf("x")).toBeLessThan(o.indexOf("a"));
    expect(o.indexOf("a")).toBeLessThan(o.indexOf("b"));
    expect(o.indexOf("b")).toBeLessThan(o.indexOf("c"));
    expect(topoOrder(["c", "b", "a", "x", "y"], edges)).toEqual(o);
  });
  it("appends cycle members instead of dropping them", () => {
    expect(topoOrder(["p", "q"], [edge("p", "q"), edge("q", "p")]).sort()).toEqual(["p", "q"]);
  });
  it("respects lineage through unchanged intermediates", () => {
    const ns = [node("zz", { status: "modified" }), node("mid"), node("aa", { status: "added" })];
    // zz -> mid -> aa ; names would sort aa before zz otherwise
    expect(changedOrder(ns, [edge("zz", "mid"), edge("mid", "aa")])).toEqual(["zz", "aa"]);
  });
});

describe("changedAncestors", () => {
  it("lists changed ancestors of an impacted node", () => {
    expect(changedAncestors("c", nodes, edges, adj)).toEqual(["a"]);
  });
});
