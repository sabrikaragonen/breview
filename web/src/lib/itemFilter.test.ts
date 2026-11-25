import { describe, expect, it } from "vitest";
import { buildAdjacency } from "./graph";
import { classifyFiles } from "./files";
import { restrictClassified, restrictScope } from "./itemFilter";
import type { AssetNode, Edge, FileDiff, Pipeline } from "../types";

const node = (id: string): AssetNode => ({ id, name: id, pipelineId: "p", type: "sql", status: "modified", impacted: false, external: false, files: [] });
const edge = (s: string, t: string): Edge => ({ id: `${s}>${t}`, source: s, target: t, status: "unchanged" });
const fd = (path: string): FileDiff => ({ path, status: "modified", patch: "", binary: false, additions: 1, deletions: 0 });

describe("restrictScope", () => {
  const adj = buildAdjacency([node("a"), node("b"), node("c"), node("d")], [edge("a", "b"), edge("b", "c"), edge("c", "d")]);
  const all = new Set(["a", "b", "c", "d"]);
  it("passes through without a filter", () => {
    expect(restrictScope(all, null, adj).visible).toBe(all);
  });
  it("keeps matches and their visible neighbours as context", () => {
    const r = restrictScope(all, new Set(["b"]), adj);
    expect([...r.visible].sort()).toEqual(["a", "b", "c"]);
    expect([...r.context].sort()).toEqual(["a", "c"]);
  });
  it("neighbours that are matches themselves are not context", () => {
    const r = restrictScope(all, new Set(["b", "c"]), adj);
    expect([...r.visible].sort()).toEqual(["a", "b", "c", "d"]);
    expect([...r.context].sort()).toEqual(["a", "d"]);
  });
  it("only ever narrows what was visible", () => {
    const r = restrictScope(new Set(["a", "b"]), new Set(["b"]), adj);
    expect([...r.visible].sort()).toEqual(["a", "b"]);
  });
  it("an empty result leaves the scope alone", () => {
    expect(restrictScope(all, new Set(), adj).visible).toBe(all);
  });
});

describe("restrictClassified", () => {
  const pipes: Pipeline[] = [{ id: "pipes/a", name: "a", path: "pipes/a", status: "modified", definitionFile: fd("pipes/a/pipeline.yml") }];
  const c = classifyFiles(pipes, [fd("pipes/a/x.sql"), fd("pipes/a/y.sql"), fd("docs/a.md"), fd("Makefile")]);
  it("is the same object without a filter", () => {
    expect(restrictClassified(c, null)).toBe(c);
  });
  it("keeps only matching files in every structure", () => {
    const keep = new Set(c.all.filter((f) => ["pipes/a/y.sql", "Makefile", "pipes/a/pipeline.yml"].includes(f.path)).map((f) => f.id));
    const r = restrictClassified(c, keep);
    expect(r.all.map((f) => f.path).sort()).toEqual(["Makefile", "pipes/a/pipeline.yml", "pipes/a/y.sql"]);
    expect(r.definitions.size).toBe(1);
    expect(r.inPipeline.get("pipes/a")?.map((f) => f.path)).toEqual(["pipes/a/y.sql"]);
    expect(r.lane.flatMap((g) => g.files.map((f) => f.path))).toEqual(["Makefile"]);
    expect(r.byId.size).toBe(3);
  });
  it("drops emptied pipelines and lane groups", () => {
    const r = restrictClassified(c, new Set());
    expect(r.all).toEqual([]);
    expect(r.inPipeline.size).toBe(0);
    expect(r.lane).toEqual([]);
  });
});
