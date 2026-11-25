import { useEffect, useRef, useState } from "react";
import type { PRInfo } from "../types";
import type { ItemFilter, VisitRecord } from "../types/since";
import { isItemFilter } from "../lib/viewedState";
import { filterKey, makeVisit, parseVisit, visitChanged, visitKey, visitQualifies } from "../lib/visit";
import { mockVisitOn, mockVisitScenario } from "../lib/mockSince";
import { readStorage, useStoredState, writeStorage } from "./storage";

const TICK_MS = 500;

/**
 * Remembers the head (and every item's fingerprint) at the reviewer's last visit.
 *
 * Rule: a visit is recorded once this review has been mounted with the page visible for 5 s in total (time spent in a
 * hidden tab does not count). A review that is only prefetched, or glanced at and left, records nothing. Once recorded,
 * the stored head follows the review while it stays open (a refresh that moves the head is "seen", it shows a notice).
 *
 * Returns the previous visit as it was when this review was opened; it does not change while the review is open,
 * so the "since your last visit" banner and filter stay stable.
 */
export function useVisit(pr: PRInfo, fingerprints: ReadonlyMap<string, string>): VisitRecord | null {
  const key = visitKey(pr.repo, pr.number);
  const mock = mockVisitOn();
  const [last] = useState<VisitRecord | null>(() => {
    const stored = parseVisit(readStorage(key));
    return stored ?? (mock ? mockVisitScenario(fingerprints, Date.now()).visit : null);
  });
  const [qualified, setQualified] = useState(false);

  useEffect(() => {
    let visibleMs = 0;
    let prev = performance.now();
    const id = window.setInterval(() => {
      const now = performance.now();
      if (document.visibilityState === "visible") visibleMs += now - prev;
      prev = now;
      if (visitQualifies(visibleMs)) {
        setQualified(true);
        window.clearInterval(id);
      }
    }, TICK_MS);
    return () => window.clearInterval(id);
  }, []);

  const latest = useRef({ fingerprints, headSha: pr.headSha });
  latest.current = { fingerprints, headSha: pr.headSha };
  useEffect(() => {
    if (!qualified || mock) return; // the mock scenario must survive a reload
    const rec = makeVisit(pr.headSha, fingerprints, Date.now());
    if (visitChanged(parseVisit(readStorage(key)), rec)) writeStorage(key, JSON.stringify(rec));
  }, [qualified, mock, key, pr.headSha, fingerprints]);

  return last;
}

/** The toolbar filter of one PR, remembered across reloads. */
export function useItemFilter(pr: PRInfo): [ItemFilter, (f: ItemFilter) => void] {
  return useStoredState<ItemFilter>(filterKey(pr.repo, pr.number), "all", isItemFilter);
}
