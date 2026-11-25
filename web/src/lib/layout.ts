import dagre from "@dagrejs/dagre";
import type { AssetNode, Edge } from "../types";

export const NODE_W = 236;
export const NODE_H = 72;
export const GROUP_PAD = 24;
export const GROUP_HEADER = 34;

export interface LaidNode {
  id: string;
  x: number;
  y: number;
  /** only set when the card is taller than NODE_H (expanded column list) */
  h?: number;
}

/** Height of a laid-out node: NODE_H unless the card is expanded. */
export const heightOf = (n: LaidNode): number => n.h ?? NODE_H;
export interface LaidGroup {
  id: string; // pipeline id
  x: number;
  y: number;
  width: number;
  height: number;
}
export interface Layout {
  nodes: LaidNode[];
  groups: LaidGroup[];
}

/** Left-to-right dagre layout. Pure: depends only on the visible nodes/edges. */
export function layoutGraph(nodes: AssetNode[], edges: Edge[], groupByPipeline: boolean, heightFor?: (n: AssetNode) => number): Layout {
  const hOf = (n: AssetNode): number => heightFor?.(n) ?? NODE_H;
  const g = new dagre.graphlib.Graph({ compound: groupByPipeline });
  g.setGraph({ rankdir: "LR", nodesep: groupByPipeline ? 36 : 28, ranksep: groupByPipeline ? 90 : 70, marginx: 20, marginy: 20, ranker: "network-simplex" });
  g.setDefaultEdgeLabel(() => ({}));
  const ids = new Set(nodes.map((n) => n.id));
  for (const n of nodes) g.setNode(n.id, { width: NODE_W, height: hOf(n) });
  if (groupByPipeline) {
    const pipes = new Set<string>();
    for (const n of nodes) if (n.pipelineId) pipes.add(n.pipelineId);
    for (const p of pipes) g.setNode(`pipeline:${p}`, {});
    for (const n of nodes) if (n.pipelineId) g.setParent(n.id, `pipeline:${n.pipelineId}`);
  }
  for (const e of edges) if (ids.has(e.source) && ids.has(e.target) && e.source !== e.target) g.setEdge(e.source, e.target);
  dagre.layout(g);

  const laid = nodes.map((n): LaidNode => {
    const p = g.node(n.id);
    const h = hOf(n);
    return { id: n.id, x: p.x - NODE_W / 2, y: p.y - h / 2, ...(h !== NODE_H ? { h } : {}) };
  });
  const groups: LaidGroup[] = [];
  if (groupByPipeline) {
    const laidById = new Map(laid.map((l) => [l.id, l]));
    const byPipe = new Map<string, LaidNode[]>();
    for (const n of nodes) {
      if (!n.pipelineId) continue;
      const l = laidById.get(n.id);
      if (l) byPipe.set(n.pipelineId, [...(byPipe.get(n.pipelineId) ?? []), l]);
    }
    for (const [id, members] of byPipe) {
      const minX = Math.min(...members.map((m) => m.x));
      const minY = Math.min(...members.map((m) => m.y));
      const maxX = Math.max(...members.map((m) => m.x + NODE_W));
      const maxY = Math.max(...members.map((m) => m.y + heightOf(m)));
      groups.push({
        id,
        x: minX - GROUP_PAD,
        y: minY - GROUP_PAD - GROUP_HEADER,
        width: maxX - minX + GROUP_PAD * 2,
        height: maxY - minY + GROUP_PAD * 2 + GROUP_HEADER,
      });
    }
  }
  return { nodes: laid, groups };
}
