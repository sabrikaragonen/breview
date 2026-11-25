import { describe, expect, it } from "vitest";
import type { AssetNode, Edge } from "../types";
import type { ColumnView } from "../types/columns";
import { cardHeight, type CardState } from "./columns";
import { heightOf, layoutGraph, NODE_H, NODE_W } from "./layout";
import { layoutCanvas } from "./fileLayout";

const col = (name: string): ColumnView => ({ name, type: "", description: "", primaryKey: false, checks: [], status: "unchanged", declared: true });
const mk = (id: string, pipelineId: string, ncols = 0): AssetNode => ({
  id, name: id, pipelineId, type: "bq.sql", status: "modified", impacted: false, external: false, files: [],
  ...(ncols ? { columns: Array.from({ length: ncols }, (_, i) => col(`c${i}`)) } : {}),
});
const edge = (s: string, t: string): Edge => ({ id: `${s}->${t}`, source: s, target: t, status: "unchanged" });

const nodes = [mk("a", "p", 12), mk("b", "p", 3), mk("c", "p"), mk("d", "q", 8)];
const edges = [edge("a", "c"), edge("b", "c"), edge("c", "d")];
const state = (global: boolean, override: [string, boolean][] = []): CardState => ({ global, override: new Map(override), showAll: new Set() });
const laid = (s: CardState, group = true) => layoutGraph(nodes, edges, group, (n) => cardHeight(n, s, NODE_H));

describe("layout with variable card heights", () => {
  it("is identical to the fixed-height layout when every card is collapsed", () => {
    for (const group of [false, true]) {
      expect(laid(state(false), group)).toEqual(layoutGraph(nodes, edges, group));
    }
  });

  it("leaves collapsed sizes alone when only one card is expanded", () => {
    const l = laid(state(false, [["a", true]]));
    expect(heightOf(l.nodes.find((n) => n.id === "a")!)).toBeGreaterThan(NODE_H);
    for (const id of ["b", "c", "d"]) expect(heightOf(l.nodes.find((n) => n.id === id)!)).toBe(NODE_H);
  });

  it("never overlaps cards, whatever their height", () => {
    for (const group of [false, true]) {
      const l = laid(state(true), group);
      for (const x of l.nodes) {
        for (const y of l.nodes) {
          if (x.id >= y.id) continue;
          const apart = x.x + NODE_W <= y.x || y.x + NODE_W <= x.x || x.y + heightOf(x) <= y.y || y.y + heightOf(y) <= x.y;
          expect(apart, `${x.id} overlaps ${y.id}`).toBe(true);
        }
      }
    }
  });

  it("keeps expanded cards inside their pipeline box, also after the file layout pass", () => {
    const l = laid(state(true));
    const canvas = layoutCanvas(l, [], null);
    for (const g of canvas.groups) {
      for (const n of canvas.nodes.filter((m) => nodes.find((x) => x.id === m.id)?.pipelineId === g.id)) {
        expect(n.y).toBeGreaterThanOrEqual(g.y);
        expect(n.y + heightOf(n)).toBeLessThanOrEqual(g.y + g.height + 0.5);
      }
    }
    expect(canvas.bounds?.height).toBeGreaterThan(0);
  });

  it("is deterministic", () => {
    expect(laid(state(true))).toEqual(laid(state(true)));
  });
});
