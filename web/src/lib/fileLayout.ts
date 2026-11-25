import { collapseFiles, laneKey, pipeKey, type ChangedFile, type Classified } from "./files";
import { GROUP_HEADER, GROUP_PAD, NODE_W, heightOf, type LaidGroup, type LaidNode, type Layout } from "./layout";
import type { Rect } from "./viewport";

/** File cards have a size of their own; the asset node and lineage layout constants are untouched. */
export const FILE_W = 220;
export const FILE_H = 66;
export const FILE_GAP = 10;

export const ROW_HEADER = 22;
export const ROW_TOP_GAP = 14;
/** a group that hosts a pipeline.yml chip in its header must be at least this wide */
export const DEF_MIN_GROUP_W = 380;
/** a box that only exists for its files (no asset on the canvas) also carries the "no asset changes" note and maybe a parse-error badge */
export const ORPHAN_DEF_MIN_W = 580;
export const GROUP_MIN_W = NODE_W + GROUP_PAD * 2;

export const LANE_PAD = 16;
export const LANE_HEADER = 38;
export const SECTION_HEADER = 30;
export const SECTION_GAP = 14;
export const LANE_GAP = 64;
export const MIN_LANE_COLS = 6;
const ORPHAN_GAP = 40;
const ORPHAN_ROW_GAP = 24;

export const LANE_FOCUS_ID = "lane::";

export interface GroupFiles {
  pipelineId: string;
  /** a pipeline.yml chip sits in the group header */
  hasDefinition: boolean;
  /** card ids of the files inside the pipeline directory, in display order */
  ids: readonly string[];
  expanded: boolean;
}

export interface LaneGroupSpec {
  key: string;
  label: string;
  root: boolean;
  ids: readonly string[];
  expanded: boolean;
}

export interface LaneSpec {
  collapsed: boolean;
  groups: readonly LaneGroupSpec[];
}

export interface CanvasGroup extends LaidGroup {
  /** the pipeline has no asset on the canvas: its box only holds files */
  orphan: boolean;
  hasDefinition: boolean;
  /** the "Files in this pipeline" row inside the box, or null */
  row: { x: number; y: number; width: number; total: number; hidden: number; expanded: boolean } | null;
}

export type LaidFileItem =
  | { kind: "file"; id: string; x: number; y: number; parent: string }
  | { kind: "more"; key: string; count: number; x: number; y: number; parent: string };

export interface LaidSection {
  key: string;
  label: string;
  root: boolean;
  count: number;
  hidden: number;
  expanded: boolean;
  /** relative to the lane */
  x: number;
  y: number;
  width: number;
}

export interface LaidLane {
  x: number;
  y: number;
  width: number;
  height: number;
  collapsed: boolean;
  total: number;
  sections: LaidSection[];
}

export interface CanvasLayout {
  nodes: LaidNode[];
  groups: CanvasGroup[];
  items: LaidFileItem[];
  lane: LaidLane | null;
  bounds: Rect | null;
}

export const groupParent = (pipelineId: string): string => `pipeline:${pipelineId}`;
export const LANE_PARENT = "lane";

export const columnsFor = (innerWidth: number): number => Math.max(1, Math.floor((innerWidth + FILE_GAP) / (FILE_W + FILE_GAP)));
const gridHeight = (slots: number, cols: number): number => {
  const rows = Math.ceil(slots / cols);
  return rows === 0 ? 0 : rows * FILE_H + (rows - 1) * FILE_GAP;
};

interface Unit {
  x: number;
  y: number;
  w: number;
  h: number;
  members: LaidNode[];
  group: CanvasGroup | null;
}

interface Need {
  spec: GroupFiles;
  cols: number;
  slots: number;
  hidden: number;
}

function slotsOf(spec: GroupFiles): { slots: number; hidden: number } {
  const { shown, hidden } = collapseFiles(spec.ids, spec.expanded);
  return { slots: shown.length + (hidden > 0 ? 1 : 0), hidden };
}

const neededWidth = (current: number, spec: GroupFiles): number => {
  let w = Math.max(current, GROUP_MIN_W);
  if (spec.hasDefinition) w = Math.max(w, DEF_MIN_GROUP_W);
  if (spec.ids.length > 0) {
    const c = Math.min(spec.ids.length, 2);
    w = Math.max(w, c * FILE_W + (c - 1) * FILE_GAP + GROUP_PAD * 2);
  }
  return w;
};

const rowBlock = (slots: number, cols: number): number => (slots === 0 ? 0 : ROW_HEADER + gridHeight(slots, cols));

/**
 * Places everything that is not lineage, on top of an existing lineage layout (which is never altered except for being pushed
 * apart where a group had to grow): the "Files in this pipeline" rows inside the pipeline boxes, boxes for pipelines that have no
 * asset on the canvas, and the "Other changed files" lane below all of it. Pure and deterministic.
 */
export function layoutCanvas(lineage: Layout, groupFiles: readonly GroupFiles[], lane: LaneSpec | null): CanvasLayout {
  const specByPipe = new Map(groupFiles.map((g) => [g.pipelineId, g]));
  const groups: CanvasGroup[] = lineage.groups.map((g) => ({ ...g, orphan: false, hasDefinition: specByPipe.get(g.id)?.hasDefinition ?? false, row: null }));
  const nodes: LaidNode[] = lineage.nodes.map((n) => ({ ...n }));

  const inside = (n: LaidNode, g: LaidGroup) => n.x >= g.x - 0.5 && n.y >= g.y - 0.5 && n.x + NODE_W <= g.x + g.width + 0.5 && n.y + heightOf(n) <= g.y + g.height + 0.5;
  const claimed = new Set<string>();
  const units: Unit[] = groups.map((g) => {
    const members = nodes.filter((n) => !claimed.has(n.id) && inside(n, g));
    for (const m of members) claimed.add(m.id);
    return { x: g.x, y: g.y, w: g.width, h: g.height, members, group: g };
  });
  for (const n of nodes) if (!claimed.has(n.id)) units.push({ x: n.x, y: n.y, w: NODE_W, h: heightOf(n), members: [n], group: null });

  const shiftUnit = (u: Unit, dx: number, dy: number) => {
    u.x += dx;
    u.y += dy;
    for (const m of u.members) {
      m.x += dx;
      m.y += dy;
    }
    if (u.group) {
      u.group.x += dx;
      u.group.y += dy;
    }
  };
  const sync = (u: Unit) => {
    if (u.group) {
      u.group.width = u.w;
      u.group.height = u.h;
    }
  };

  // grow the boxes that host files, pushing everything to their right/below out of the way
  const needs = new Map<string, Need>();
  const hosts = units.filter((u) => u.group && (specByPipe.get(u.group.id)?.hasDefinition || (specByPipe.get(u.group.id)?.ids.length ?? 0) > 0)).sort((a, b) => a.y - b.y || a.x - b.x);
  for (const u of hosts) {
    const g = u.group;
    const spec = g ? specByPipe.get(g.id) : undefined;
    if (!g || !spec) continue;
    const w = neededWidth(u.w, spec);
    if (w > u.w) {
      const oldRight = u.x + u.w;
      const dw = w - u.w;
      u.w = w;
      for (const o of units) if (o !== u && o.x >= oldRight - 0.5) shiftUnit(o, dw, 0);
      sync(u);
    }
    const cols = columnsFor(u.w - GROUP_PAD * 2);
    const { slots, hidden } = slotsOf(spec);
    needs.set(g.id, { spec, cols, slots, hidden });
    if (slots > 0) {
      const extra = ROW_TOP_GAP + rowBlock(slots, cols);
      const oldBottom = u.y + u.h;
      u.h += extra;
      for (const o of units) if (o !== u && o.y >= oldBottom - 0.5) shiftUnit(o, 0, extra);
      sync(u);
    }
  }

  // boxes of pipelines without an asset on the canvas, in a strip under the lineage
  const orphanSpecs = groupFiles.filter((s) => !lineage.groups.some((g) => g.id === s.pipelineId) && (s.hasDefinition || s.ids.length > 0));
  const extent = (): Rect | null => {
    let minX = Infinity;
    let minY = Infinity;
    let maxX = -Infinity;
    let maxY = -Infinity;
    for (const n of nodes) {
      minX = Math.min(minX, n.x);
      minY = Math.min(minY, n.y);
      maxX = Math.max(maxX, n.x + NODE_W);
      maxY = Math.max(maxY, n.y + heightOf(n));
    }
    for (const g of groups) {
      minX = Math.min(minX, g.x);
      minY = Math.min(minY, g.y);
      maxX = Math.max(maxX, g.x + g.width);
      maxY = Math.max(maxY, g.y + g.height);
    }
    return Number.isFinite(minX) ? { x: minX, y: minY, width: maxX - minX, height: maxY - minY } : null;
  };
  if (orphanSpecs.length > 0) {
    const base = extent();
    const startX = base ? base.x : 0;
    let y = base ? base.y + base.height + ORPHAN_GAP : 0;
    const limit = Math.max(base?.width ?? 0, 2 * (FILE_W + FILE_GAP) + 3 * GROUP_PAD + DEF_MIN_GROUP_W);
    let x = startX;
    let rowH = 0;
    for (const spec of orphanSpecs) {
      const w = Math.max(neededWidth(GROUP_MIN_W, spec), spec.hasDefinition ? ORPHAN_DEF_MIN_W : 0);
      const cols = columnsFor(w - GROUP_PAD * 2);
      const { slots, hidden } = slotsOf(spec);
      const h = slots > 0 ? GROUP_HEADER + 6 + rowBlock(slots, cols) + GROUP_PAD : GROUP_HEADER + 12;
      if (x > startX && x + w - startX > limit) {
        x = startX;
        y += rowH + ORPHAN_ROW_GAP;
        rowH = 0;
      }
      groups.push({ id: spec.pipelineId, x, y, width: w, height: h, orphan: true, hasDefinition: spec.hasDefinition, row: null });
      needs.set(spec.pipelineId, { spec, cols, slots, hidden });
      x += w + ORPHAN_ROW_GAP;
      rowH = Math.max(rowH, h);
    }
  }

  // rows inside the boxes, from the final box geometry
  const items: LaidFileItem[] = [];
  for (const g of groups) {
    const need = needs.get(g.id);
    if (!need || need.slots === 0) continue;
    const top = g.y + g.height - GROUP_PAD - rowBlock(need.slots, need.cols);
    g.row = { x: g.x + GROUP_PAD, y: top, width: g.width - GROUP_PAD * 2, total: need.spec.ids.length, hidden: need.hidden, expanded: need.spec.expanded };
    const { shown } = collapseFiles(need.spec.ids, need.spec.expanded);
    const parent = groupParent(g.id);
    const gridTop = top + ROW_HEADER;
    shown.forEach((id, i) => {
      items.push({ kind: "file", id, x: g.x + GROUP_PAD + (i % need.cols) * (FILE_W + FILE_GAP), y: gridTop + Math.floor(i / need.cols) * (FILE_H + FILE_GAP), parent });
    });
    if (need.hidden > 0) {
      const i = shown.length;
      items.push({ kind: "more", key: `pipe:${g.id}`, count: need.hidden, x: g.x + GROUP_PAD + (i % need.cols) * (FILE_W + FILE_GAP), y: gridTop + Math.floor(i / need.cols) * (FILE_H + FILE_GAP), parent });
    }
  }

  let laid: LaidLane | null = null;
  const laneFiles = lane ? lane.groups.reduce((n, g) => n + g.ids.length, 0) : 0;
  if (lane && laneFiles > 0) {
    const base = extent();
    const minWidth = MIN_LANE_COLS * FILE_W + (MIN_LANE_COLS - 1) * FILE_GAP + LANE_PAD * 2;
    const width = Math.max(base?.width ?? 0, minWidth);
    const x = base ? base.x : 0;
    const y = base ? base.y + base.height + LANE_GAP : 0;
    const cols = columnsFor(width - LANE_PAD * 2);
    const sections: LaidSection[] = [];
    const innerW = width - LANE_PAD * 2;
    // sub-groups are packed left to right in the order given, wrapping onto a new shelf when the next one does not fit
    let sx = 0;
    let shelfY = LANE_HEADER + LANE_PAD;
    let shelfH = 0;
    if (!lane.collapsed) {
      for (const g of lane.groups) {
        if (g.ids.length === 0) continue;
        const { shown, hidden } = collapseFiles(g.ids, g.expanded);
        const slots = shown.length + (hidden > 0 ? 1 : 0);
        const gridCols = Math.min(cols, slots);
        const secW = gridCols * FILE_W + (gridCols - 1) * FILE_GAP;
        const secH = SECTION_HEADER + gridHeight(slots, gridCols);
        if (sx > 0 && sx + secW > innerW + 0.5) {
          shelfY += shelfH + SECTION_GAP;
          sx = 0;
          shelfH = 0;
        }
        sections.push({ key: g.key, label: g.label, root: g.root, count: g.ids.length, hidden, expanded: g.expanded, x: LANE_PAD + sx, y: shelfY, width: secW });
        const gridTop = y + shelfY + SECTION_HEADER;
        const at = (i: number) => ({ x: x + LANE_PAD + sx + (i % gridCols) * (FILE_W + FILE_GAP), y: gridTop + Math.floor(i / gridCols) * (FILE_H + FILE_GAP) });
        shown.forEach((id, i) => items.push({ kind: "file", id, ...at(i), parent: LANE_PARENT }));
        if (hidden > 0) items.push({ kind: "more", key: `lane:${g.key}`, count: hidden, ...at(shown.length), parent: LANE_PARENT });
        sx += secW + FILE_GAP; // sub-groups stay on the card grid's columns
        shelfH = Math.max(shelfH, secH);
      }
    }
    const height = lane.collapsed ? LANE_HEADER : shelfY + shelfH + LANE_PAD;
    laid = { x, y, width, height, collapsed: lane.collapsed, total: laneFiles, sections };
  }

  let bounds = extent();
  if (laid) {
    const r: Rect = { x: laid.x, y: laid.y, width: laid.width, height: laid.height };
    bounds = bounds
      ? { x: Math.min(bounds.x, r.x), y: Math.min(bounds.y, r.y), width: Math.max(bounds.x + bounds.width, r.x + r.width) - Math.min(bounds.x, r.x), height: Math.max(bounds.y + bounds.height, r.y + r.height) - Math.min(bounds.y, r.y) }
      : r;
  }
  return { nodes, groups, items, lane: laid, bounds };
}

export interface FileView {
  /** the toolbar "Files" toggle */
  show: boolean;
  /** the pipeline tab: only that pipeline's files are shown, and the lane is not */
  pipelineId: string | null;
  /** expansion keys ("pipe:<id>" / "lane:<group>") the user opened */
  expanded: ReadonlySet<string>;
  laneCollapsed: boolean;
}

export interface FileSpecs {
  groups: GroupFiles[];
  lane: LaneSpec | null;
  /** the files that have a card on the canvas (or a chip in a pipeline header), in stepping order */
  visible: ChangedFile[];
}

/** Which of the classified files are drawn, and in what shape the layout wants them. */
export function fileSpecs(c: Classified, v: FileView): FileSpecs {
  if (!v.show) return { groups: [], lane: null, visible: [] };
  const order: string[] = [];
  for (const f of c.all) if (f.placement.kind !== "lane" && !order.includes(f.placement.pipelineId)) order.push(f.placement.pipelineId);
  const groups: GroupFiles[] = [];
  const visible: ChangedFile[] = [];
  for (const id of order) {
    if (v.pipelineId !== null && id !== v.pipelineId) continue;
    const def = c.definitions.get(id);
    const files = c.inPipeline.get(id) ?? [];
    groups.push({ pipelineId: id, hasDefinition: def !== undefined, ids: files.map((f) => f.id), expanded: v.expanded.has(pipeKey(id)) });
    if (def) visible.push(def);
    visible.push(...files);
  }
  let lane: LaneSpec | null = null;
  if (v.pipelineId === null && c.lane.length > 0) {
    lane = { collapsed: v.laneCollapsed, groups: c.lane.map((g) => ({ key: g.key, label: g.label, root: g.root, ids: g.files.map((f) => f.id), expanded: v.expanded.has(laneKey(g.key)) })) };
    if (!v.laneCollapsed) for (const g of c.lane) visible.push(...g.files);
  }
  return { groups, lane, visible };
}
