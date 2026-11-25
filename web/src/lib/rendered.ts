import type { AssetNode } from "../types";
import type { Rendered } from "../types/rendered";

/** The asset file did not change but its rendered query did. */
export const isRenderedOnly = (n: Pick<AssetNode, "renderedOnly">): boolean => n.renderedOnly === true;

/** A rendered view exists: the query was rendered on both sides (or failed trying). Skipped assets have nothing to show. */
export const hasRenderedView = (r: Rendered | undefined): r is Rendered => r !== undefined && r.status !== "skipped";

const total = (r: { additions?: number; deletions?: number }): number => (r.additions ?? 0) + (r.deletions ?? 0);

export interface RenderedBadge {
  /** short card text */
  text: string;
  title: string;
  tone: "changed" | "error";
}

/**
 * The badge on the card of an asset whose source changed. It appears only when the rendered diff says something the
 * source diff does not: a different number of changed lines (a macro or variable expanded differently), or a render error.
 * `source` is the add/delete count of the source query diff. Rendered-only assets have their own status label instead.
 */
export function renderedBadge(n: AssetNode, source: { adds: number; dels: number }): RenderedBadge | null {
  const r = n.rendered;
  if (!r || !r.sourceChanged || n.renderedOnly) return null;
  if (r.status === "error") {
    const side = r.error?.head ? "head" : "base";
    return { text: "ƒ render error", title: `The query does not render on ${side}`, tone: "error" };
  }
  if (r.status !== "changed") return null;
  const adds = r.additions ?? 0;
  const dels = r.deletions ?? 0;
  if (adds === source.adds && dels === source.dels) return null;
  return {
    text: `ƒ +${adds} −${dels}`,
    title: `Rendered query: +${adds} −${dels} lines (source diff: +${source.adds} −${source.dels})`,
    tone: "changed",
  };
}

/** The query views of a rendered diff, in toggle order. The statement view exists only when the backend rendered it. */
export type QueryView = "query" | "statement";

export interface RenderedPatch {
  patch: string;
  additions: number;
  deletions: number;
}

/** The patch of one query view; empty when the two sides render identically. */
export function patchOf(r: Rendered, view: QueryView): RenderedPatch {
  const src = view === "statement" && r.statement ? r.statement : r;
  return { patch: src.patch ?? "", additions: src.additions ?? 0, deletions: src.deletions ?? 0 };
}

/** Whether the final statement differs although the query itself is identical (e.g. a changed connection type). */
export const statementOnly = (r: Rendered): boolean => r.status === "changed" && total(r) === 0 && r.statement?.status === "changed";

/** The file name of a path. */
export const baseName = (p: string): string => p.slice(p.lastIndexOf("/") + 1);

/** Card hint for a rendered-only asset: the first file that probably caused it. */
export function causeHint(n: AssetNode): string | null {
  const c = n.rendered?.causes;
  if (!c || c.length === 0) return null;
  return c.length === 1 ? baseName(c[0] ?? "") : `${baseName(c[0] ?? "")} +${c.length - 1}`;
}

/** "2024-01-01 00:00:00 to 2024-01-01 23:59:59.999999" for the note under the rendered diff. */
export function datesNote(r: Rendered): string | null {
  if (!r.startDate || !r.endDate) return null;
  return `${r.startDate} to ${r.endDate}`;
}
