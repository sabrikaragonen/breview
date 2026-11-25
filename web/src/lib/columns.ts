import type { AssetNode } from "../types";
import type { ColumnImpact, ColumnView, DocIssue, ImpactLevel } from "../types/columns";

/** Rows of a column list inside an asset card (changed columns first). */
export const COL_ROW_H = 18;
/** Without the "show all" expander this many rows are listed. */
export const COL_LIMIT = 6;
/** Even "show all" stops here; the detail panel has the full table. */
export const COL_HARD_LIMIT = 40;
const COL_PAD = 8;
const COL_MORE_H = 20;
/** the card's bottom padding grows from 8 to 12 when expanded (badges straddle the bottom edge) */
const COL_BOTTOM = 4;

export const colKey = (nodeId: string, column: string): string => `${nodeId}\0${column.toLowerCase()}`;

const RANK: Record<string, number> = { removed: 0, added: 1, modified: 2, unchanged: 3 };

/** Changed columns first (removed, added, modified), then the rest in their original order. */
export function orderColumns(cols: readonly ColumnView[]): ColumnView[] {
  return cols
    .map((c, i) => ({ c, i }))
    .sort((a, b) => (RANK[a.c.status] ?? 3) - (RANK[b.c.status] ?? 3) || a.i - b.i)
    .map((x) => x.c);
}

export interface CardColumns {
  rows: ColumnView[];
  /** columns that are not listed */
  hidden: number;
  /** a "show all N" / "show fewer" row is drawn */
  hasToggle: boolean;
}

/** What an expanded card lists; the same function feeds the layout so rendering and height never disagree. */
export function cardColumns(cols: readonly ColumnView[], showAll: boolean): CardColumns {
  const ordered = orderColumns(cols);
  const limit = showAll ? COL_HARD_LIMIT : COL_LIMIT;
  const rows = ordered.slice(0, limit);
  const hidden = ordered.length - rows.length;
  return { rows, hidden, hasToggle: hidden > 0 || (showAll && ordered.length > COL_LIMIT) };
}

/** Extra height an expanded card needs below the regular 72px body. */
export function columnsExtraHeight(cols: readonly ColumnView[], showAll: boolean): number {
  if (cols.length === 0) return 0;
  const { rows, hasToggle } = cardColumns(cols, showAll);
  return COL_PAD + COL_BOTTOM + rows.length * COL_ROW_H + (hasToggle ? COL_MORE_H : 0);
}

export interface CardState {
  /** the global "Columns" toggle */
  global: boolean;
  /** per-card overrides from the chevron */
  override: ReadonlyMap<string, boolean>;
  showAll: ReadonlySet<string>;
}

export function isCardExpanded(n: AssetNode, s: CardState): boolean {
  if (!n.columns || n.columns.length === 0) return false;
  return s.override.get(n.id) ?? s.global;
}

/** Height of a card for the layout; exactly `fallback` when it is collapsed, so toggling off restores the old layout. */
export function cardHeight(n: AssetNode, s: CardState, fallback: number): number {
  if (!isCardExpanded(n, s) || !n.columns) return fallback;
  return fallback + columnsExtraHeight(n.columns, s.showAll.has(n.id));
}

// ---- impact index ----

export interface ColumnIndex {
  /** impacts by the changed node */
  impactsByNode: Map<string, ColumnImpact[]>;
  /** impacts that hit a node, with the affected entry */
  hitsByNode: Map<string, { impact: ColumnImpact; columns: string[]; direct: boolean }[]>;
  /** lower-cased column names that are breaking, per node */
  breakingColumns: Map<string, Set<string>>;
  /** every node involved in a breaking change (source or affected) */
  breakingNodes: Set<string>;
}

/** Impacts that actually reach another asset count as breaking; others are plain column changes. */
export const isBreaking = (i: ColumnImpact): boolean => i.affected.length > 0;

export function buildColumnIndex(impacts: readonly ColumnImpact[]): ColumnIndex {
  const idx: ColumnIndex = { impactsByNode: new Map(), hitsByNode: new Map(), breakingColumns: new Map(), breakingNodes: new Set() };
  const addCol = (node: string, col: string) => {
    const s = idx.breakingColumns.get(node) ?? new Set<string>();
    s.add(col.toLowerCase());
    idx.breakingColumns.set(node, s);
  };
  for (const i of impacts) {
    idx.impactsByNode.set(i.nodeId, [...(idx.impactsByNode.get(i.nodeId) ?? []), i]);
    if (!isBreaking(i)) continue;
    idx.breakingNodes.add(i.nodeId);
    addCol(i.nodeId, i.column);
    for (const a of i.affected) {
      idx.breakingNodes.add(a.nodeId);
      idx.hitsByNode.set(a.nodeId, [...(idx.hitsByNode.get(a.nodeId) ?? []), { impact: i, columns: a.columns, direct: a.direct }]);
      for (const c of a.columns) addCol(a.nodeId, c);
    }
  }
  return idx;
}

export const EMPTY_INDEX: ColumnIndex = buildColumnIndex([]);

export function impactLabel(level: ImpactLevel): string {
  switch (level) {
    case "column":
      return "uses changed columns";
    case "none-detected":
      return "no column use detected";
    case "unknown":
      return "column use unknown";
  }
}

export function changeVerb(i: ColumnImpact): string {
  if (i.change === "renamed") return `renamed${i.probable ? " (probably)" : ""} to ${i.after ?? "?"}`;
  if (i.change === "type-changed") return `type ${i.before || "?"} → ${i.after || "?"}`;
  return "removed";
}

// ---- column highlighting ----

export interface Related {
  up: Set<string>;
  down: Set<string>;
  /** nodes that hold a related column, or use the column without producing one */
  nodes: Set<string>;
}

export interface ActiveColumn {
  nodeId: string;
  column: string;
}

/**
 * The columns a column derives from (upstream) and feeds (downstream), across assets. Downstream uses the
 * sources recorded on every column plus the impact analysis, which also knows consumers whose own lineage
 * broke because the column vanished. Unknown lineage simply contributes nothing: this never invents links.
 */
export function relatedColumns(nodes: readonly AssetNode[], impacts: readonly ColumnImpact[], active: ActiveColumn): Related {
  const down = new Map<string, Set<string>>();
  const link = (from: string, to: string) => {
    const s = down.get(from) ?? new Set<string>();
    s.add(to);
    down.set(from, s);
  };
  const byKey = new Map<string, ColumnView>();
  const usingOnly = new Map<string, Set<string>>();
  for (const n of nodes) {
    for (const c of n.columns ?? []) {
      const k = colKey(n.id, c.name);
      byKey.set(k, c);
      for (const s of c.sources ?? []) if (s.nodeId) link(colKey(s.nodeId, s.column), k);
    }
  }
  for (const i of impacts) {
    const from = colKey(i.nodeId, i.column);
    for (const a of i.affected) {
      for (const c of a.columns) link(from, colKey(a.nodeId, c));
      if (a.columns.length === 0) usingOnly.set(from, (usingOnly.get(from) ?? new Set()).add(a.nodeId));
    }
  }
  const start = colKey(active.nodeId, active.column);
  const walk = (next: (k: string) => Iterable<string>): Set<string> => {
    const seen = new Set<string>();
    const stack = [...next(start)];
    while (stack.length) {
      const k = stack.pop();
      if (k === undefined || seen.has(k) || k === start) continue;
      seen.add(k);
      for (const n of next(k)) if (!seen.has(n)) stack.push(n);
    }
    return seen;
  };
  const upOf = (k: string): string[] => (byKey.get(k)?.sources ?? []).flatMap((s) => (s.nodeId ? [colKey(s.nodeId, s.column)] : []));
  const downSet = walk((k) => down.get(k) ?? []);
  const upSet = walk(upOf);
  const out = new Set<string>([active.nodeId]);
  for (const k of [...downSet, ...upSet]) out.add(k.slice(0, k.indexOf("\0")));
  for (const k of [start, ...downSet]) for (const n of usingOnly.get(k) ?? []) out.add(n);
  return { up: upSet, down: downSet, nodes: out };
}

// ---- documentation YAML ----

const yamlStr = (s: string): string => JSON.stringify(s);

/** `ACTIVE_STORES` from Snowflake lineage becomes `active_stores` when the asset's declared columns are lower case. */
export function suggestedName(name: string, declared: readonly ColumnView[]): string {
  const hasLowerDeclared = declared.some((c) => c.declared && c.name !== c.name.toUpperCase());
  return name === name.toUpperCase() && name !== name.toLowerCase() && hasLowerDeclared ? name.toLowerCase() : name;
}

/** A `columns:` snippet for the columns with documentation findings; null when there is nothing to write. */
export function docYaml(issues: readonly DocIssue[], cols: readonly ColumnView[]): string | null {
  const byName = new Map(cols.map((c) => [c.name.toLowerCase(), c]));
  const seen = new Set<string>();
  const lines: string[] = [];
  for (const i of issues) {
    const key = i.column.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    const col = byName.get(key);
    const type = col?.type || i.suggestedType || col?.inferredType || "";
    const description = col?.description || issues.find((x) => x.column.toLowerCase() === key && x.suggestion)?.suggestion || "";
    lines.push(`  - name: ${suggestedName(i.column, cols)}`);
    if (type) lines.push(`    type: ${type.toLowerCase()}`);
    lines.push(`    description: ${yamlStr(description || "TODO: describe this column")}`);
  }
  return lines.length ? `columns:\n${lines.join("\n")}\n` : null;
}
