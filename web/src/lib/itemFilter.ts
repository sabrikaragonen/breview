import type { Adjacency } from "./graph";
import type { Classified } from "./files";

/**
 * Narrows the visible assets to those that pass the filter (`keep`), plus their direct neighbours that were visible,
 * so a card never floats without its lineage context. `context` are the neighbours that did not pass: draw them dimmed.
 * Without a filter (`keep` null) or when nothing passes, the scope is returned as is.
 */
export function restrictScope(visible: ReadonlySet<string>, keep: ReadonlySet<string> | null, adj: Adjacency): { visible: ReadonlySet<string>; context: ReadonlySet<string> } {
  if (keep === null) return { visible, context: new Set() };
  const hits = [...visible].filter((id) => keep.has(id));
  if (hits.length === 0 && ![...keep].some((id) => adj.up.has(id))) return { visible, context: new Set() };
  const out = new Set(hits);
  const context = new Set<string>();
  for (const id of hits) {
    for (const n of [...(adj.up.get(id) ?? []), ...(adj.down.get(id) ?? [])]) {
      if (visible.has(n) && !keep.has(n)) {
        out.add(n);
        context.add(n);
      }
    }
  }
  return { visible: out, context };
}

/** A copy of the file classification holding only the files that pass the filter (null = all). */
export function restrictClassified(c: Classified, keep: ReadonlySet<string> | null): Classified {
  if (keep === null) return c;
  const definitions = new Map([...c.definitions].filter(([, f]) => keep.has(f.id)));
  const inPipeline = new Map<string, typeof c.all>();
  for (const [pid, list] of c.inPipeline) {
    const kept = list.filter((f) => keep.has(f.id));
    if (kept.length > 0) inPipeline.set(pid, kept);
  }
  const lane = c.lane.map((g) => ({ ...g, files: g.files.filter((f) => keep.has(f.id)) })).filter((g) => g.files.length > 0);
  const all = c.all.filter((f) => keep.has(f.id));
  return { definitions, inPipeline, lane, all, byId: new Map(all.map((f) => [f.id, f])) };
}
