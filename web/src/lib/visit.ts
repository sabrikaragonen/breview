import type { ItemFilter, ItemState, VisitRecord } from "../types/since";

export const visitKey = (repo: string, number: number): string => `breview:visit:${repo}#${number}`;
export const filterKey = (repo: string, number: number): string => `breview:filter:${repo}#${number}`;

/** A visit counts once the review has been open and visible for this long, so a prefetch or a glance does not record one. */
export const VISIT_MIN_VISIBLE_MS = 5000;

export const visitQualifies = (visibleMs: number): boolean => visibleMs >= VISIT_MIN_VISIBLE_MS;

export function parseVisit(raw: string | null): VisitRecord | null {
  if (!raw) return null;
  try {
    const v: unknown = JSON.parse(raw);
    if (typeof v !== "object" || v === null || !("headSha" in v) || typeof v.headSha !== "string" || !("at" in v) || typeof v.at !== "number") return null;
    const fps: Record<string, string> = {};
    if ("fingerprints" in v && typeof v.fingerprints === "object" && v.fingerprints !== null) {
      for (const [id, fp] of Object.entries(v.fingerprints)) if (typeof fp === "string") fps[id] = fp;
    }
    return { headSha: v.headSha, at: v.at, fingerprints: fps };
  } catch {
    return null;
  }
}

/** The record to store for a qualifying visit at `headSha`. */
export const makeVisit = (headSha: string, fingerprints: ReadonlyMap<string, string>, now: number): VisitRecord => ({ headSha, at: now, fingerprints: Object.fromEntries(fingerprints) });

/** True when the record to write differs from what is stored (avoids rewriting storage on every render). */
export const visitChanged = (prev: VisitRecord | null, next: VisitRecord): boolean => {
  if (!prev || prev.headSha !== next.headSha) return true;
  const a = Object.entries(prev.fingerprints);
  return a.length !== Object.keys(next.fingerprints).length || a.some(([id, fp]) => next.fingerprints[id] !== fp);
};

/** Items whose fingerprint differs from the last visit, or that did not exist then. Empty without a visit. */
export function changedSinceVisit(current: ReadonlyMap<string, string>, last: VisitRecord | null): Set<string> {
  const out = new Set<string>();
  if (!last) return out;
  for (const [id, fp] of current) if (last.fingerprints[id] !== fp) out.add(id);
  return out;
}

/** What the banner says: only when the PR moved on since the last visit. */
export function visitSummary(last: VisitRecord | null, headSha: string, changed: ReadonlySet<string>): { from: string; to: string; changed: number } | null {
  if (!last || last.headSha === headSha) return null;
  return { from: last.headSha, to: headSha, changed: changed.size };
}

export interface FilterInput {
  /** ids the filter ranges over (changed assets and files) */
  ids: readonly string[];
  states: ReadonlyMap<string, ItemState>;
  changed: ReadonlySet<string>;
}

/** Ids that pass the filter; `null` means everything (no filtering). */
export function filterIds(filter: ItemFilter, { ids, states, changed }: FilterInput): Set<string> | null {
  switch (filter) {
    case "all":
      return null;
    case "unreviewed":
      return new Set(ids.filter((id) => states.get(id) !== "viewed"));
    case "updated":
      return new Set(ids.filter((id) => changed.has(id)));
  }
}

/** The ids j/k walk, in the order given; `only` restricts it (null = everything). */
export const stepIds = (order: readonly string[], only: ReadonlySet<string> | null): string[] => (only ? order.filter((id) => only.has(id)) : [...order]);
