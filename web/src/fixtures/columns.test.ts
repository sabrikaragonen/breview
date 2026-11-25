import { describe, expect, it } from "vitest";
import type { Review } from "../types";
import review from "./review.json";
import { withMockColumns } from "./columns";
import { buildColumnIndex } from "../lib/columns";

const r = withMockColumns(structuredClone(review) as unknown as Review);
const byId = new Map(r.nodes.map((n) => [n.id, n]));
const has = (id: string, col: string) => byId.get(id)?.columns?.some((c) => c.name.toLowerCase() === col.toLowerCase()) ?? false;

describe("mock column fixture", () => {
  it("only references nodes and columns that exist", () => {
    for (const i of r.columnImpacts ?? []) {
      expect(byId.has(i.nodeId), i.nodeId).toBe(true);
      expect(has(i.nodeId, i.column), `${i.nodeId}.${i.column}`).toBe(true);
      for (const a of i.affected) {
        expect(byId.has(a.nodeId), a.nodeId).toBe(true);
        for (const c of a.columns) expect(has(a.nodeId, c), `${a.nodeId}.${c}`).toBe(true);
      }
    }
    for (const n of r.nodes) for (const c of n.columns ?? []) for (const s of c.sources ?? []) if (byId.get(s.asset)?.columns) expect(has(s.asset, s.column), `${n.id}.${c.name} <- ${s.asset}.${s.column}`).toBe(true);
  });

  it("covers every scenario the UI has to show", () => {
    const changes = new Set((r.columnImpacts ?? []).map((i) => i.change));
    expect([...changes].sort()).toEqual(["removed", "renamed", "type-changed"]);
    const levels = new Set(r.nodes.map((n) => n.impactLevel).filter(Boolean));
    expect([...levels].sort()).toEqual(["column", "none-detected"]);
    expect(byId.get("marts.exec_dashboard")?.columnLineage).toBe("unknown");
    expect((r.columnImpacts ?? []).some((i) => (i.unverified?.length ?? 0) > 0)).toBe(true);
    expect((r.columnImpacts ?? []).some((i) => i.affected.length === 0)).toBe(true);
    const kinds = new Set(r.nodes.flatMap((n) => n.docIssues ?? []).map((d) => d.kind));
    expect([...kinds].sort()).toEqual(["missing-description", "missing-type", "undeclared"]);
    expect(r.nodes.flatMap((n) => n.docIssues ?? []).some((d) => d.suggestion)).toBe(true);
  });

  it("has a breaking chain two levels deep", () => {
    const rename = r.columnImpacts?.find((i) => i.change === "renamed");
    expect(rename?.affected.some((a) => a.direct)).toBe(true);
    expect(rename?.affected.some((a) => !a.direct)).toBe(true);
    expect(buildColumnIndex(r.columnImpacts ?? []).breakingNodes.has("marketing.roas")).toBe(true);
  });
});
