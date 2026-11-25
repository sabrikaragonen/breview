import { useCallback, useMemo, useRef, useState } from "react";
import type { PRInfo } from "../types";
import type { ItemState, ViewedEntry, ViewedMap } from "../types/since";
import { classifyAll, idsInState, legacyViewedKey, migrateLegacy, parseViewed, serializeViewed, toggled, viewedKeyV2, viewedReducer } from "../lib/viewedState";
import { mockVisitOn, mockVisitScenario } from "../lib/mockSince";
import { readStorage, removeStorage, writeStorage } from "./storage";

export { viewedKeyV2 as viewedKey };

export interface ViewedHandle {
  /** items that are viewed and unchanged since */
  viewed: ReadonlySet<string>;
  /** items that were viewed but whose content changed since */
  updated: ReadonlySet<string>;
  states: ReadonlyMap<string, ItemState>;
  /** the stored entry (fingerprint, time, head) of every item ever marked, updated ones included */
  entries: Readonly<ViewedMap>;
  toggle: (id: string) => void;
}

function load(pr: PRInfo, fingerprints: ReadonlyMap<string, string>): ViewedMap {
  const key = viewedKeyV2(pr.repo, pr.number);
  const raw = readStorage(key);
  let map = parseViewed(raw);
  if (raw === null && mockVisitOn()) map = mockVisitScenario(fingerprints, Date.now()).viewed;
  // one-time migration of the list stored per head commit by earlier versions (only the head that is open now)
  const legacy = legacyViewedKey(pr.repo, pr.number, pr.headSha);
  const old = readStorage(legacy);
  if (old !== null) {
    map = viewedReducer(map, { type: "merge", entries: migrateLegacy(old, fingerprints, pr.headSha, Date.now()) });
    writeStorage(key, serializeViewed(map));
    removeStorage(legacy);
  } else if (raw === null && Object.keys(map).length > 0) {
    writeStorage(key, serializeViewed(map));
  }
  return map;
}

/**
 * The reviewer's viewed marks for one PR, kept across head commits: an item stays `viewed` while its fingerprint
 * (`fingerprints`: item id -> current fingerprint) is the one it had when it was ticked, and turns `updated` when it changes.
 */
export function useViewed(pr: PRInfo, fingerprints: ReadonlyMap<string, string>): ViewedHandle {
  const key = viewedKeyV2(pr.repo, pr.number);
  const [state, setState] = useState(() => ({ key, map: load(pr, fingerprints) }));
  const map = state.key === key ? state.map : load(pr, fingerprints);
  const latest = useRef({ map, fingerprints, headSha: pr.headSha, key });
  latest.current = { map, fingerprints, headSha: pr.headSha, key };

  const toggle = useCallback((id: string) => {
    const cur = latest.current;
    const fp = cur.fingerprints.get(id);
    if (fp === undefined) return;
    const next = toggled(cur.map, id, fp, cur.headSha, Date.now());
    latest.current = { ...cur, map: next };
    setState({ key: cur.key, map: next });
    writeStorage(cur.key, serializeViewed(next));
  }, []);

  return useMemo(() => {
    const states = classifyAll(fingerprints, map);
    return { viewed: idsInState(states, "viewed"), updated: idsInState(states, "updated"), states, entries: map, toggle };
  }, [map, fingerprints, toggle]);
}

export type { ViewedEntry };
