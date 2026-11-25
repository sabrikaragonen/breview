import type { ItemFilter, ItemState, ViewedEntry, ViewedMap } from "../types/since";

/** v2 storage: one JSON document per repo#PR (no head SHA in the key, so new commits do not reset it). */
export const viewedKeyV2 = (repo: string, number: number): string => `breview:viewed2:${repo}#${number}`;
/** The v1 key: a JSON array of viewed ids, valid for one head commit only. */
export const legacyViewedKey = (repo: string, number: number, headSha: string): string => `breview:viewed:${repo}#${number}@${headSha}`;

const isEntry = (v: unknown): v is ViewedEntry =>
  typeof v === "object" && v !== null && "fingerprint" in v && typeof v.fingerprint === "string" && "viewedAt" in v && typeof v.viewedAt === "number" && "headSha" in v && typeof v.headSha === "string";

/** Parses a stored v2 document; anything malformed is dropped entry by entry. */
export function parseViewed(raw: string | null): ViewedMap {
  if (!raw) return {};
  try {
    const doc: unknown = JSON.parse(raw);
    if (typeof doc !== "object" || doc === null || !("items" in doc) || typeof doc.items !== "object" || doc.items === null) return {};
    const out: ViewedMap = {};
    for (const [id, e] of Object.entries(doc.items)) if (isEntry(e)) out[id] = { fingerprint: e.fingerprint, viewedAt: e.viewedAt, headSha: e.headSha };
    return out;
  } catch {
    return {};
  }
}

export const serializeViewed = (items: ViewedMap): string => JSON.stringify({ v: 2, items });

export type ViewedAction =
  | { type: "mark"; id: string; fingerprint: string; headSha: string; now: number }
  | { type: "unmark"; id: string }
  | { type: "merge"; entries: ViewedMap };

/** Pure reducer over the viewed map; returns the same object when nothing changes. */
export function viewedReducer(state: ViewedMap, a: ViewedAction): ViewedMap {
  switch (a.type) {
    case "mark":
      return { ...state, [a.id]: { fingerprint: a.fingerprint, viewedAt: a.now, headSha: a.headSha } };
    case "unmark": {
      if (!(a.id in state)) return state;
      const { [a.id]: _gone, ...rest } = state;
      return rest;
    }
    case "merge": {
      // existing entries win: a migration must never overwrite what the reviewer did since
      const add = Object.entries(a.entries).filter(([id]) => !(id in state));
      return add.length === 0 ? state : { ...state, ...Object.fromEntries(add) };
    }
  }
}

/** The state of one item given its current fingerprint. */
export function classify(entry: ViewedEntry | undefined, fingerprint: string): ItemState {
  if (!entry) return "new";
  return entry.fingerprint === fingerprint ? "viewed" : "updated";
}

/** What ticking the checkbox does: a viewed item is unmarked; a new or updated one is marked viewed at the current fingerprint. */
export function toggled(state: ViewedMap, id: string, fingerprint: string, headSha: string, now: number): ViewedMap {
  return classify(state[id], fingerprint) === "viewed" ? viewedReducer(state, { type: "unmark", id }) : viewedReducer(state, { type: "mark", id, fingerprint, headSha, now });
}

/** State of every item (`fingerprints`: id -> current fingerprint). */
export function classifyAll(fingerprints: ReadonlyMap<string, string>, viewed: ViewedMap): Map<string, ItemState> {
  const out = new Map<string, ItemState>();
  for (const [id, fp] of fingerprints) out.set(id, classify(viewed[id], fp));
  return out;
}

export const idsInState = (states: ReadonlyMap<string, ItemState>, s: ItemState): Set<string> => new Set([...states].filter(([, v]) => v === s).map(([id]) => id));

/** Top-bar progress: only items that are `viewed` now count. */
export function progressOf(ids: readonly string[], states: ReadonlyMap<string, ItemState>): { reviewed: number; total: number } {
  return { reviewed: ids.filter((id) => states.get(id) === "viewed").length, total: ids.length };
}

/**
 * One-time migration of the v1 viewed list stored for the current head: those ids were viewed at exactly this
 * head, so they become entries with today's fingerprints. Ids that are not items of this review are dropped.
 */
export function migrateLegacy(rawLegacy: string | null, fingerprints: ReadonlyMap<string, string>, headSha: string, now: number): ViewedMap {
  if (!rawLegacy) return {};
  let ids: unknown;
  try {
    ids = JSON.parse(rawLegacy);
  } catch {
    return {};
  }
  if (!Array.isArray(ids)) return {};
  const out: ViewedMap = {};
  for (const id of ids) {
    const fp = typeof id === "string" ? fingerprints.get(id) : undefined;
    if (typeof id === "string" && fp !== undefined) out[id] = { fingerprint: fp, viewedAt: now, headSha };
  }
  return out;
}

/** Fingerprint to use for an item: the backend's, or (older cached reviews) one that changes with every head commit, i.e. the former behaviour. */
export const fingerprintOr = (fp: string | undefined, headSha: string): string => (fp && fp !== "" ? fp : `head:${headSha}`);

export const FILTER_LABEL: Record<ItemFilter, string> = { all: "All", unreviewed: "Unreviewed", updated: "Updated since last visit" };

export const isItemFilter = (v: unknown): v is ItemFilter => v === "all" || v === "unreviewed" || v === "updated";
