import type { AssetNode, Edge, Pipeline, ScopeMode } from "../types";

export interface Adjacency {
  up: Map<string, string[]>;
  down: Map<string, string[]>;
}

/** Changed assets: added, removed or modified, plus unchanged files whose rendered query changed ("rendered only"). */
export const isChanged = (n: AssetNode): boolean => n.status !== "unchanged" || n.renderedOnly === true;

export function buildAdjacency(nodes: AssetNode[], edges: Edge[]): Adjacency {
  const up = new Map<string, string[]>();
  const down = new Map<string, string[]>();
  for (const n of nodes) {
    up.set(n.id, []);
    down.set(n.id, []);
  }
  for (const e of edges) {
    if (!up.has(e.target) || !down.has(e.source)) continue;
    up.get(e.target)?.push(e.source);
    down.get(e.source)?.push(e.target);
  }
  return { up, down };
}

function walk(start: string, next: Map<string, string[]>): Set<string> {
  const seen = new Set<string>();
  const stack = [...(next.get(start) ?? [])];
  while (stack.length) {
    const id = stack.pop();
    if (id === undefined || seen.has(id)) continue;
    seen.add(id);
    for (const n of next.get(id) ?? []) if (!seen.has(n)) stack.push(n);
  }
  seen.delete(start);
  return seen;
}

export const ancestors = (id: string, adj: Adjacency): Set<string> => walk(id, adj.up);
export const descendants = (id: string, adj: Adjacency): Set<string> => walk(id, adj.down);

export interface ScopeOptions {
  mode: ScopeMode;
  /** nodes whose hidden neighbours the user expanded */
  expanded: ReadonlySet<string>;
  /** pipeline id, or null for "All" */
  pipelineId: string | null;
}

/** Computes the set of node ids that should be visible. */
export function computeScope(nodes: AssetNode[], adj: Adjacency, opts: ScopeOptions): Set<string> {
  const visible = new Set<string>();
  if (opts.mode === "full") {
    for (const n of nodes) visible.add(n.id);
  } else {
    for (const n of nodes) {
      if (isChanged(n)) {
        visible.add(n.id);
        if (opts.mode === "neighbours") for (const u of adj.up.get(n.id) ?? []) visible.add(u);
      }
      if (opts.mode === "neighbours" && n.impacted) visible.add(n.id);
    }
  }
  for (const id of opts.expanded) {
    if (!adj.up.has(id)) continue;
    visible.add(id);
    for (const u of adj.up.get(id) ?? []) visible.add(u);
    for (const d of adj.down.get(id) ?? []) visible.add(d);
  }
  if (opts.pipelineId === null) return visible;

  const inPipe = new Set<string>();
  for (const n of nodes) if (n.pipelineId === opts.pipelineId && visible.has(n.id)) inPipe.add(n.id);
  const result = new Set(inPipe);
  // keep direct cross-pipeline neighbours of the selected pipeline for context
  for (const id of inPipe) {
    for (const u of adj.up.get(id) ?? []) if (visible.has(u)) result.add(u);
    for (const d of adj.down.get(id) ?? []) if (visible.has(d)) result.add(d);
  }
  return result;
}

/** Number of hidden neighbours (up + down) for each visible node. */
export function hiddenNeighbourCounts(visible: ReadonlySet<string>, adj: Adjacency): Map<string, number> {
  const out = new Map<string, number>();
  for (const id of visible) {
    let c = 0;
    for (const n of adj.up.get(id) ?? []) if (!visible.has(n)) c++;
    for (const n of adj.down.get(id) ?? []) if (!visible.has(n)) c++;
    if (c > 0) out.set(id, c);
  }
  return out;
}

/**
 * Kahn topological order over `ids` (edges outside the subset are ignored).
 * Ties are broken by name so the order is deterministic; nodes on a cycle are appended last.
 */
export function topoOrder(ids: string[], edges: Edge[], nameOf: (id: string) => string = (x) => x): string[] {
  const set = new Set(ids);
  const indeg = new Map<string, number>();
  const out = new Map<string, string[]>();
  for (const id of ids) {
    indeg.set(id, 0);
    out.set(id, []);
  }
  const seenEdge = new Set<string>();
  for (const e of edges) {
    if (!set.has(e.source) || !set.has(e.target) || e.source === e.target) continue;
    const k = `${e.source}\0${e.target}`;
    if (seenEdge.has(k)) continue;
    seenEdge.add(k);
    out.get(e.source)?.push(e.target);
    indeg.set(e.target, (indeg.get(e.target) ?? 0) + 1);
  }
  const cmp = (a: string, b: string) => nameOf(a).localeCompare(nameOf(b));
  const ready = ids.filter((id) => indeg.get(id) === 0).sort(cmp);
  const order: string[] = [];
  while (ready.length) {
    const id = ready.shift();
    if (id === undefined) break;
    order.push(id);
    for (const t of out.get(id) ?? []) {
      const d = (indeg.get(t) ?? 0) - 1;
      indeg.set(t, d);
      if (d === 0) {
        ready.push(t);
        ready.sort(cmp);
      }
    }
  }
  if (order.length < ids.length) {
    const done = new Set(order);
    order.push(...ids.filter((id) => !done.has(id)).sort(cmp));
  }
  return order;
}

/** Changed nodes (added/removed/modified) in upstream-to-downstream order. */
export function changedOrder(nodes: AssetNode[], edges: Edge[]): string[] {
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const changed = nodes.filter(isChanged).map((n) => n.id);
  return topoOrder(changed, closureEdges(nodes, edges), (id) => byId.get(id)?.name ?? id);
}

/**
 * Edges among the changed nodes, including transitive ones through unchanged nodes,
 * so the topological order respects lineage even when intermediate assets did not change.
 */
function closureEdges(nodes: AssetNode[], edges: Edge[]): Edge[] {
  const adj = buildAdjacency(nodes, edges);
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const out: Edge[] = [];
  for (const n of nodes) {
    if (!isChanged(n)) continue;
    for (const d of descendants(n.id, adj)) {
      const dn = byId.get(d);
      if (dn && isChanged(dn)) out.push({ id: `${n.id}=>${d}`, source: n.id, target: d, status: "unchanged" });
    }
  }
  return out;
}

/** Changed ancestors of a node (why an impacted node is shown), in topological order. */
export function changedAncestors(id: string, nodes: AssetNode[], edges: Edge[], adj: Adjacency): string[] {
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const anc = ancestors(id, adj);
  const ids = [...anc].filter((a) => {
    const n = byId.get(a);
    return n !== undefined && isChanged(n);
  });
  return topoOrder(ids, edges, (x) => byId.get(x)?.name ?? x);
}

export interface PipelineStat {
  id: string;
  name: string;
  changed: number;
  impacted: number;
  hasChanges: boolean;
}

export function pipelineStats(pipelines: Pipeline[], nodes: AssetNode[]): PipelineStat[] {
  return pipelines.map((p) => {
    const mine = nodes.filter((n) => n.pipelineId === p.id);
    const changed = mine.filter(isChanged).length;
    return {
      id: p.id,
      name: p.name,
      changed,
      impacted: mine.filter((n) => n.impacted).length,
      hasChanges: changed > 0 || p.status !== "unchanged" || p.definitionFile !== undefined,
    };
  });
}
