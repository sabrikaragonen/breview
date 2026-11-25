import { describe, expect, it } from "vitest";
import type { AssetNode } from "../types";
import type { Rendered } from "../types/rendered";
import { causeHint, datesNote, hasRenderedView, isRenderedOnly, patchOf, renderedBadge, statementOnly } from "./rendered";
import { changedOrder, computeScope, buildAdjacency, isChanged, pipelineStats } from "./graph";

const node = (id: string, over: Partial<AssetNode> = {}): AssetNode => ({
  id,
  name: id,
  pipelineId: "p",
  type: "bq.sql",
  status: "unchanged",
  impacted: false,
  external: false,
  files: [],
  ...over,
});
const rendered = (over: Partial<Rendered> = {}): Rendered => ({ status: "changed", sourceChanged: true, ...over });

describe("renderedBadge", () => {
  const src = { adds: 1, dels: 1 };
  it("is absent without a rendered result or for rendered-only nodes", () => {
    expect(renderedBadge(node("a", { status: "modified" }), src)).toBeNull();
    expect(renderedBadge(node("a", { renderedOnly: true, rendered: rendered({ sourceChanged: false, additions: 5 }) }), src)).toBeNull();
  });
  it("does not nag when the rendered diff is the source diff", () => {
    const n = node("a", { status: "modified", rendered: rendered({ additions: 1, deletions: 1 }) });
    expect(renderedBadge(n, src)).toBeNull();
  });
  it("does not nag when the rendered query is identical", () => {
    expect(renderedBadge(node("a", { status: "modified", rendered: rendered({ status: "same" }) }), src)).toBeNull();
    expect(renderedBadge(node("a", { status: "modified", rendered: rendered({ status: "skipped" }) }), src)).toBeNull();
  });
  it("shows the counts when the rendered diff is larger or smaller than the source diff", () => {
    const big = renderedBadge(node("a", { status: "modified", rendered: rendered({ additions: 14, deletions: 2 }) }), src);
    expect(big).toMatchObject({ text: "ƒ +14 −2", tone: "changed" });
    const small = renderedBadge(node("a", { status: "modified", rendered: rendered({ additions: 0, deletions: 1 }) }), src);
    expect(small?.text).toBe("ƒ +0 −1");
  });
  it("flags a render error on the side that failed", () => {
    const head = renderedBadge(node("a", { status: "modified", rendered: rendered({ status: "error", error: { head: "boom" } }) }), src);
    expect(head).toMatchObject({ tone: "error", title: "The query does not render on head" });
    const base = renderedBadge(node("a", { status: "modified", rendered: rendered({ status: "error", error: { base: "boom" } }) }), src);
    expect(base?.title).toBe("The query does not render on base");
  });
});

describe("rendered helpers", () => {
  it("hasRenderedView excludes skipped and missing results", () => {
    expect(hasRenderedView(undefined)).toBe(false);
    expect(hasRenderedView(rendered({ status: "skipped" }))).toBe(false);
    expect(hasRenderedView(rendered({ status: "same" }))).toBe(true);
    expect(hasRenderedView(rendered({ status: "error" }))).toBe(true);
  });
  it("patchOf picks the query or the statement", () => {
    const r = rendered({ patch: "q", additions: 1, deletions: 2, statement: { status: "changed", patch: "s", additions: 3, deletions: 4 } });
    expect(patchOf(r, "query")).toEqual({ patch: "q", additions: 1, deletions: 2 });
    expect(patchOf(r, "statement")).toEqual({ patch: "s", additions: 3, deletions: 4 });
    expect(patchOf(rendered(), "statement")).toEqual({ patch: "", additions: 0, deletions: 0 });
  });
  it("statementOnly is true when only the final statement differs", () => {
    expect(statementOnly(rendered({ statement: { status: "changed", patch: "s" } }))).toBe(true);
    expect(statementOnly(rendered({ additions: 1, statement: { status: "changed" } }))).toBe(false);
  });
  it("causeHint names the first cause and counts the rest", () => {
    expect(causeHint(node("a"))).toBeNull();
    expect(causeHint(node("a", { rendered: rendered({ causes: ["p/macros/dates.sql"] }) }))).toBe("dates.sql");
    expect(causeHint(node("a", { rendered: rendered({ causes: ["p/macros/dates.sql", "p/pipeline.yml"] }) }))).toBe("dates.sql +1");
  });
  it("datesNote needs both dates", () => {
    expect(datesNote(rendered({ startDate: "2024-01-01 00:00:00", endDate: "2024-01-01 23:59:59.999999" }))).toBe("2024-01-01 00:00:00 to 2024-01-01 23:59:59.999999");
    expect(datesNote(rendered())).toBeNull();
  });
});

describe("rendered-only nodes in the graph logic", () => {
  const nodes = [
    node("macro-user", { renderedOnly: true, rendered: rendered({ sourceChanged: false }) }),
    node("downstream", { impacted: true }),
    node("plain"),
    node("edited", { status: "modified" }),
  ];
  const edges = [
    { id: "1", source: "macro-user", target: "downstream", status: "unchanged" as const },
    { id: "2", source: "plain", target: "edited", status: "unchanged" as const },
  ];
  it("counts as changed although its status is unchanged", () => {
    expect(isRenderedOnly(nodes[0] as AssetNode)).toBe(true);
    expect(isChanged(nodes[0] as AssetNode)).toBe(true);
    expect(isChanged(nodes[2] as AssetNode)).toBe(false);
  });
  it("is in the j/k order, upstream before downstream", () => {
    expect(changedOrder(nodes, edges)).toEqual(["edited", "macro-user"]);
  });
  it("is visible in the changed scope", () => {
    const adj = buildAdjacency(nodes, edges);
    const only = computeScope(nodes, adj, { mode: "changed", expanded: new Set(), pipelineId: null });
    expect([...only].sort()).toEqual(["edited", "macro-user"]);
    const near = computeScope(nodes, adj, { mode: "neighbours", expanded: new Set(), pipelineId: null });
    expect([...near].sort()).toEqual(["downstream", "edited", "macro-user", "plain"]);
  });
  it("counts in the pipeline's changed total", () => {
    expect(pipelineStats([{ id: "p", name: "p", path: "p", status: "unchanged" }], nodes)[0]?.changed).toBe(2);
  });
});
