import type { AssetNode } from "../types";
import { buildPathIndex } from "./conversation";
import type { ChangedFile } from "./files";
import type { PendingItem } from "./pendingReview";

/** Pending comments per graph card (asset or file card), the same way review threads are grouped. */
export function pendingByCard(items: readonly PendingItem[], nodes: readonly AssetNode[], files: readonly ChangedFile[]): Map<string, PendingItem[]> {
  const idx = buildPathIndex(nodes);
  for (const f of files) {
    if (!idx.has(f.path)) idx.set(f.path, f.id);
    if (f.file.oldPath && !idx.has(f.file.oldPath)) idx.set(f.file.oldPath, f.id);
  }
  const out = new Map<string, PendingItem[]>();
  for (const it of items) {
    const id = idx.get(it.comment.path);
    if (!id) continue;
    const list = out.get(id);
    if (list) list.push(it);
    else out.set(id, [it]);
  }
  return out;
}

export interface PendingCount {
  total: number;
  outdated: number;
}

export function pendingCounts(groups: ReadonlyMap<string, readonly PendingItem[]>): Map<string, PendingCount> {
  const out = new Map<string, PendingCount>();
  for (const [id, list] of groups) out.set(id, { total: list.length, outdated: list.filter((i) => i.status.outdated).length });
  return out;
}

/** Items grouped by file path, in file order of first appearance and by line within a file. */
export function groupByFile(items: readonly PendingItem[]): { path: string; items: PendingItem[] }[] {
  const by = new Map<string, PendingItem[]>();
  for (const it of items) {
    const list = by.get(it.comment.path);
    if (list) list.push(it);
    else by.set(it.comment.path, [it]);
  }
  return [...by].map(([path, list]) => ({ path, items: [...list].sort((a, b) => a.comment.line - b.comment.line) }));
}
