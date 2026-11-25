import { describe, expect, it } from "vitest";
import { collapseFiles } from "./files";
import { columnsFor, FILE_GAP, FILE_H, FILE_W, LANE_HEADER, LANE_PAD, layoutCanvas, MIN_LANE_COLS, type GroupFiles, type LaneSpec } from "./fileLayout";
import { GROUP_HEADER, GROUP_PAD, NODE_H, NODE_W, type Layout } from "./layout";

const ids = (n: number, p = "f") => Array.from({ length: n }, (_, i) => `file::${p}${i}`);
const lane = (counts: Record<string, number>, o: Partial<LaneSpec> = {}): LaneSpec => ({
  collapsed: false,
  groups: Object.entries(counts).map(([label, n]) => ({ key: label === "(root)" ? "root" : `dir:${label}`, label, root: label === "(root)", ids: ids(n, `${label}/`), expanded: false })),
  ...o,
});
const overlap = (a: { x: number; y: number; w: number; h: number }, b: { x: number; y: number; w: number; h: number }) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

// two pipelines stacked vertically, one node each
const group = (id: string, x: number, y: number): Layout["groups"][number] => ({ id, x, y, width: NODE_W + GROUP_PAD * 2, height: NODE_H + GROUP_PAD * 2 + GROUP_HEADER });
const lineage = (): Layout => ({
  nodes: [{ id: "a", x: 24, y: 58 }, { id: "b", x: 24, y: 58 + 200 }],
  groups: [group("pa", 0, 0), group("pb", 0, 200)],
});

describe("layoutCanvas", () => {
  it("is the identity on an empty file set", () => {
    const l = lineage();
    const out = layoutCanvas(l, [], null);
    expect(out.nodes).toEqual(l.nodes);
    expect(out.groups.map(({ id, x, y, width, height }) => ({ id, x, y, width, height }))).toEqual(l.groups);
    expect(out.items).toEqual([]);
    expect(out.lane).toBeNull();
    expect(out.bounds).toEqual({ x: 0, y: 0, width: l.groups[0]!.width, height: 200 + l.groups[1]!.height });
  });

  it("is deterministic", () => {
    const gf: GroupFiles[] = [{ pipelineId: "pa", hasDefinition: true, ids: ids(5, "p"), expanded: false }];
    expect(layoutCanvas(lineage(), gf, lane({ docs: 14, "(root)": 2 }))).toEqual(layoutCanvas(lineage(), gf, lane({ docs: 14, "(root)": 2 })));
  });

  it("grows a pipeline box downward for its file row and pushes the box below, without overlap", () => {
    const gf: GroupFiles[] = [{ pipelineId: "pa", hasDefinition: false, ids: ids(3, "p"), expanded: false }];
    const out = layoutCanvas(lineage(), gf, null);
    const pa = out.groups.find((g) => g.id === "pa")!;
    const pb = out.groups.find((g) => g.id === "pb")!;
    expect(pa.height).toBeGreaterThan(group("pa", 0, 0).height);
    expect(pb.y).toBeGreaterThanOrEqual(pa.y + pa.height);
    const moved = out.nodes.find((n) => n.id === "b")!;
    expect(moved.y - pb.y).toBe(58 - 0); // asset keeps its place inside its box
    expect(pa.row).not.toBeNull();
    // every card sits inside the box, below the asset
    for (const it of out.items) {
      expect(it.x).toBeGreaterThanOrEqual(pa.x);
      expect(it.x + FILE_W).toBeLessThanOrEqual(pa.x + pa.width);
      expect(it.y).toBeGreaterThanOrEqual(pa.y + GROUP_HEADER + NODE_H);
      expect(it.y + FILE_H).toBeLessThanOrEqual(pa.y + pa.height);
    }
  });

  it("widens a box that hosts a pipeline.yml chip and pushes its right neighbour", () => {
    const l: Layout = { nodes: [{ id: "a", x: 24, y: 58 }, { id: "c", x: 400, y: 58 }], groups: [group("pa", 0, 0), group("pc", 376, 0)] };
    const out = layoutCanvas(l, [{ pipelineId: "pa", hasDefinition: true, ids: [], expanded: false }], null);
    const pa = out.groups.find((g) => g.id === "pa")!;
    const pc = out.groups.find((g) => g.id === "pc")!;
    expect(pa.width).toBeGreaterThan(group("pa", 0, 0).width);
    expect(pc.x).toBeGreaterThanOrEqual(pa.x + pa.width);
    expect(pa.row).toBeNull();
    expect(pa.height).toBe(group("pa", 0, 0).height);
  });

  it("draws a box for a pipeline with files but no asset, below the lineage and above the lane", () => {
    const out = layoutCanvas(lineage(), [{ pipelineId: "ghost", hasDefinition: true, ids: ids(2), expanded: false }], lane({ docs: 2 }));
    const ghost = out.groups.find((g) => g.id === "ghost")!;
    expect(ghost.orphan).toBe(true);
    expect(ghost.y).toBeGreaterThan(200 + group("pb", 0, 0).height);
    expect(out.lane!.y).toBeGreaterThanOrEqual(ghost.y + ghost.height);
    expect(out.items.filter((i) => i.parent === "pipeline:ghost")).toHaveLength(2);
  });

  it("lays out the lane under everything, spanning the graph width, grouped in order", () => {
    const out = layoutCanvas(lineage(), [], lane({ docs: 3, ".github": 1 }));
    const l = out.lane!;
    const lineageBottom = 200 + group("pb", 0, 0).height;
    expect(l.y).toBeGreaterThanOrEqual(lineageBottom);
    expect(l.sections.map((s) => s.label)).toEqual(["docs", ".github"]);
    expect(l.sections[0]!.y).toBe(LANE_HEADER + LANE_PAD);
    // the second sub-group is packed to the right of the first on the same shelf (the lane is 6 columns wide)
    expect(l.sections[1]!.y).toBe(l.sections[0]!.y);
    expect(l.sections[1]!.x).toBeGreaterThan(l.sections[0]!.x + l.sections[0]!.width);
    expect(out.bounds!.y + out.bounds!.height).toBeCloseTo(l.y + l.height);
    for (const it of out.items) {
      expect(it.x).toBeGreaterThanOrEqual(l.x + LANE_PAD);
      expect(it.x + FILE_W).toBeLessThanOrEqual(l.x + l.width - LANE_PAD);
      expect(it.y + FILE_H).toBeLessThanOrEqual(l.y + l.height);
    }
  });

  it("wraps sub-groups onto a new shelf when they do not fit, without overlap", () => {
    const out = layoutCanvas({ nodes: [], groups: [] }, [], lane({ a: 4, b: 4, c: 2, d: 30 }));
    const [a, b, c, d] = out.lane!.sections;
    expect(b!.y).toBeGreaterThan(a!.y); // 4 + 4 columns do not fit in 6
    expect(c!.y).toBe(b!.y); // 4 + 2 do
    expect(d!.y).toBeGreaterThan(b!.y);
    const secs = out.lane!.sections.map((x) => ({ x: x.x, y: x.y, w: x.width, h: 30 }));
    for (let i = 0; i < secs.length; i++) for (let j = i + 1; j < secs.length; j++) expect(overlap(secs[i]!, secs[j]!)).toBe(false);
    expect(out.items.filter((i) => i.y + FILE_H > out.lane!.y + out.lane!.height)).toEqual([]);
  });

  it("uses a minimum lane width when there is no lineage", () => {
    const out = layoutCanvas({ nodes: [], groups: [] }, [], lane({ a: 1 }));
    expect(out.lane!.width).toBe(MIN_LANE_COLS * FILE_W + (MIN_LANE_COLS - 1) * FILE_GAP + LANE_PAD * 2);
    expect(out.lane!.x).toBe(0);
    expect(out.lane!.y).toBe(0);
    expect(columnsFor(out.lane!.width - LANE_PAD * 2)).toBe(MIN_LANE_COLS);
  });

  it("collapses a sub-group over 12 to 11 cards plus a +N more card, and expands it in place", () => {
    const collapsed = layoutCanvas({ nodes: [], groups: [] }, [], lane({ docs: 30 }));
    const cards = collapsed.items.filter((i) => i.kind === "file");
    const more = collapsed.items.filter((i) => i.kind === "more");
    expect(cards).toHaveLength(11);
    expect(more).toEqual([expect.objectContaining({ key: "lane:dir:docs", count: 19 })]);
    expect(collapsed.lane!.sections[0]).toMatchObject({ hidden: 19, count: 30, expanded: false });

    const spec = lane({ docs: 30 });
    spec.groups[0]!.expanded = true;
    const open = layoutCanvas({ nodes: [], groups: [] }, [], spec);
    expect(open.items.filter((i) => i.kind === "file")).toHaveLength(30);
    expect(open.items.some((i) => i.kind === "more")).toBe(false);
    expect(open.lane!.height).toBeGreaterThan(collapsed.lane!.height);
  });

  it("keeps exactly 12 files uncollapsed", () => {
    const out = layoutCanvas({ nodes: [], groups: [] }, [], lane({ docs: 12 }));
    expect(out.items).toHaveLength(12);
    expect(out.items.some((i) => i.kind === "more")).toBe(false);
  });

  it("never overlaps two cards, and a collapsed lane is only its title bar", () => {
    const out = layoutCanvas(lineage(), [{ pipelineId: "pa", hasDefinition: true, ids: ids(20, "p"), expanded: true }], lane({ a: 40, b: 13, "(root)": 5 }));
    const rects = out.items.map((i) => ({ x: i.x, y: i.y, w: FILE_W, h: FILE_H }));
    for (let i = 0; i < rects.length; i++) for (let j = i + 1; j < rects.length; j++) expect(overlap(rects[i]!, rects[j]!)).toBe(false);
    const closed = layoutCanvas(lineage(), [], lane({ a: 40 }, { collapsed: true }));
    expect(closed.lane).toMatchObject({ collapsed: true, height: LANE_HEADER, total: 40, sections: [] });
    expect(closed.items).toEqual([]);
  });

  it("scales to 300 files with a bounded number of cards", () => {
    const out = layoutCanvas({ nodes: [], groups: [] }, [], lane({ a: 120, b: 80, c: 50, d: 30, e: 15, "(root)": 5 }));
    // a, b, c, d collapse to 11 cards each; e (15) too; the root bucket (5) is whole
    expect(out.items.filter((i) => i.kind === "file")).toHaveLength(5 * 11 + 5);
    expect(out.items.filter((i) => i.kind === "more")).toHaveLength(5);
    expect(collapseFiles(ids(120), false).shown).toHaveLength(11);
  });
});

import { classifyFiles } from "./files";
import { fileSpecs } from "./fileLayout";
import type { FileDiff, Pipeline } from "../types";

describe("fileSpecs", () => {
  const f = (path: string): FileDiff => ({ path, status: "modified", patch: "", binary: false, additions: 0, deletions: 0 });
  const pa: Pipeline = { id: "pa", name: "pa", path: "pa", status: "modified", definitionFile: f("pa/pipeline.yml") };
  const pb: Pipeline = { id: "pb", name: "pb", path: "pb", status: "modified" };
  const c = classifyFiles([pa, pb], [f("pa/m.sql"), f("pb/x.txt"), f("README.md"), f("docs/a.md")]);
  const view = { show: true, pipelineId: null, expanded: new Set<string>(), laneCollapsed: false };

  it("lists pipeline files first, then the lane, in stepping order", () => {
    const s = fileSpecs(c, view);
    expect(s.visible.map((x) => x.path)).toEqual(["pa/pipeline.yml", "pa/m.sql", "pb/x.txt", "README.md", "docs/a.md"]);
    expect(s.groups.map((g) => [g.pipelineId, g.hasDefinition, g.ids.length])).toEqual([["pa", true, 1], ["pb", false, 1]]);
  });
  it("hides everything when the toggle is off", () => {
    expect(fileSpecs(c, { ...view, show: false })).toEqual({ groups: [], lane: null, visible: [] });
  });
  it("a pipeline filter keeps only that pipeline's files and drops the lane", () => {
    const s = fileSpecs(c, { ...view, pipelineId: "pb" });
    expect(s.visible.map((x) => x.path)).toEqual(["pb/x.txt"]);
    expect(s.lane).toBeNull();
  });
  it("a collapsed lane is not stepped through", () => {
    const s = fileSpecs(c, { ...view, laneCollapsed: true });
    expect(s.lane?.collapsed).toBe(true);
    expect(s.visible.map((x) => x.path)).toEqual(["pa/pipeline.yml", "pa/m.sql", "pb/x.txt"]);
  });
});
