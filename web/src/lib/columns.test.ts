import { describe, expect, it } from "vitest";
import type { AssetNode } from "../types";
import type { ColumnImpact, ColumnView, DocIssue } from "../types/columns";
import { buildColumnIndex, cardColumns, cardHeight, COL_LIMIT, COL_ROW_H, columnsExtraHeight, docYaml, isCardExpanded, orderColumns, relatedColumns, suggestedName, type CardState } from "./columns";

const col = (name: string, over: Partial<ColumnView> = {}): ColumnView => ({ name, type: "", description: "", primaryKey: false, checks: [], status: "unchanged", declared: true, ...over });
const node = (id: string, columns?: ColumnView[]): AssetNode => ({ id, name: id, pipelineId: "p", type: "bq.sql", status: "unchanged", impacted: false, external: false, files: [], ...(columns ? { columns } : {}) });
const state = (over: Partial<CardState> = {}): CardState => ({ global: false, override: new Map(), showAll: new Set(), ...over });

describe("orderColumns", () => {
  it("puts changed columns first: removed, added, modified, then the rest in order", () => {
    const out = orderColumns([col("a"), col("b", { status: "modified" }), col("c", { status: "added" }), col("d"), col("e", { status: "removed" })]);
    expect(out.map((c) => c.name)).toEqual(["e", "c", "b", "a", "d"]);
  });
});

describe("card height", () => {
  const many = Array.from({ length: 10 }, (_, i) => col(`c${i}`));
  it("is the fallback when collapsed, so toggling off restores the old layout", () => {
    expect(cardHeight(node("n", many), state(), 72)).toBe(72);
    expect(cardHeight(node("n", many), state({ global: false, override: new Map([["n", false]]) }), 72)).toBe(72);
  });
  it("is the fallback for nodes without columns, expanded or not", () => {
    expect(cardHeight(node("n"), state({ global: true }), 72)).toBe(72);
    expect(cardHeight(node("n", []), state({ global: true }), 72)).toBe(72);
  });
  it("grows by the listed rows plus the expander, and show-all grows it further", () => {
    const collapsedList = cardHeight(node("n", many), state({ global: true }), 72);
    expect(collapsedList).toBe(72 + 12 + COL_LIMIT * COL_ROW_H + 20);
    const all = cardHeight(node("n", many), state({ global: true, showAll: new Set(["n"]) }), 72);
    expect(all).toBe(72 + 12 + 10 * COL_ROW_H + 20);
    expect(all).toBeGreaterThan(collapsedList);
  });
  it("has no expander row for a short list", () => {
    expect(columnsExtraHeight([col("a"), col("b")], false)).toBe(12 + 2 * COL_ROW_H);
  });
  it("per-card override wins over the global toggle in both directions", () => {
    const n = node("n", many);
    expect(isCardExpanded(n, state({ global: true, override: new Map([["n", false]]) }))).toBe(false);
    expect(isCardExpanded(n, state({ global: false, override: new Map([["n", true]]) }))).toBe(true);
  });
  it("cardColumns reports hidden columns", () => {
    expect(cardColumns(many, false)).toMatchObject({ hidden: 4, hasToggle: true });
    expect(cardColumns(many, true)).toMatchObject({ hidden: 0, hasToggle: true });
    expect(cardColumns(many.slice(0, 3), false)).toMatchObject({ hidden: 0, hasToggle: false });
  });
});

const impact = (over: Partial<ColumnImpact>): ColumnImpact => ({ nodeId: "src", column: "amount", change: "removed", affected: [], ...over });

describe("buildColumnIndex", () => {
  it("only impacts that reach other assets are breaking", () => {
    const idx = buildColumnIndex([
      impact({ affected: [{ nodeId: "mart", columns: ["revenue"], direct: true }] }),
      impact({ column: "unused", affected: [] }),
    ]);
    expect([...idx.breakingNodes].sort()).toEqual(["mart", "src"]);
    expect([...(idx.breakingColumns.get("src") ?? [])]).toEqual(["amount"]);
    expect([...(idx.breakingColumns.get("mart") ?? [])]).toEqual(["revenue"]);
    expect(idx.impactsByNode.get("src")).toHaveLength(2);
    expect(idx.hitsByNode.get("mart")?.[0]).toMatchObject({ direct: true, columns: ["revenue"] });
  });
});

describe("relatedColumns", () => {
  const nodes = [
    node("raw", [col("amount")]),
    node("stg", [col("amount", { sources: [{ nodeId: "raw", asset: "raw", column: "amount" }] }), col("other")]),
    node("mart", [col("revenue", { sources: [{ nodeId: "stg", asset: "stg", column: "AMOUNT" }] }), col("n", { sources: [{ nodeId: null, asset: "ext", column: "x" }] })]),
    node("cyc", [col("a", { sources: [{ nodeId: "cyc", asset: "cyc", column: "a" }] })]),
  ];
  it("walks upstream and downstream across assets, case-insensitively", () => {
    const r = relatedColumns(nodes, [], { nodeId: "stg", column: "amount" });
    expect([...r.up]).toEqual([colKeyOf("raw", "amount")]);
    expect([...r.down]).toEqual([colKeyOf("mart", "revenue")]);
    expect([...r.nodes].sort()).toEqual(["mart", "raw", "stg"]);
  });
  it("does not relate unrelated columns", () => {
    const r = relatedColumns(nodes, [], { nodeId: "stg", column: "other" });
    expect(r.up.size + r.down.size).toBe(0);
    expect([...r.nodes]).toEqual(["stg"]);
  });
  it("ignores sources outside the graph and survives self cycles", () => {
    expect(relatedColumns(nodes, [], { nodeId: "mart", column: "n" }).up.size).toBe(0);
    expect(relatedColumns(nodes, [], { nodeId: "cyc", column: "a" }).down.size).toBe(0);
  });
  it("uses the impact analysis for consumers whose own lineage broke, and keeps use-only consumers", () => {
    const r = relatedColumns([node("raw", [col("gone", { status: "removed" })]), node("m", [col("v")]), node("w")], [impact({ nodeId: "raw", column: "gone", affected: [{ nodeId: "m", columns: ["v"], direct: true }, { nodeId: "w", columns: [], direct: true }] })], { nodeId: "raw", column: "gone" });
    expect([...r.down]).toEqual([colKeyOf("m", "v")]);
    expect([...r.nodes].sort()).toEqual(["m", "raw", "w"]);
  });
});

function colKeyOf(n: string, c: string): string {
  return `${n}\0${c.toLowerCase()}`;
}

describe("docYaml", () => {
  const cols = [col("amount", { type: "double", description: "" }), col("ACTIVE", { declared: false, inferredType: "BIGINT" }), col("order_id", { declared: true })];
  const issue = (column: string, over: Partial<DocIssue> = {}): DocIssue => ({ column, kind: "missing-description", severity: "warning", reason: "r", ...over });
  it("writes name, type and a TODO description", () => {
    expect(docYaml([issue("amount")], cols)).toBe('columns:\n  - name: amount\n    type: double\n    description: "TODO: describe this column"\n');
  });
  it("uses the suggested description and the inferred type, lower-casing upper-case lineage names", () => {
    const out = docYaml([issue("ACTIVE", { kind: "undeclared", suggestion: 'Stores "open" today' })], cols);
    expect(out).toBe('columns:\n  - name: active\n    type: bigint\n    description: "Stores \\"open\\" today"\n');
  });
  it("lists a column once and returns null when there is nothing", () => {
    expect(docYaml([issue("amount"), issue("amount", { kind: "missing-type" })], cols)?.match(/- name/g)).toHaveLength(1);
    expect(docYaml([], cols)).toBeNull();
  });
  it("keeps the name as is when no declared column is lower case", () => {
    expect(suggestedName("ABC", [col("X")])).toBe("ABC");
    expect(suggestedName("ABC", [col("x")])).toBe("abc");
  });
});
