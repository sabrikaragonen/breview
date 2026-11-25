import { useCallback, useEffect, useRef, useState } from "react";
import { searchPRs } from "../api";
import { VIEWS } from "../lib/views";
import type { CountPhase } from "../lib/defaultView";
import type { PRSummary, SearchParams, SearchResult, ViewId } from "../types";

const TTL_MS = 60_000;
const cache = new Map<string, { at: number; res: SearchResult }>();
const inflight = new Map<string, Promise<SearchResult>>();
const listeners = new Set<() => void>();

const keyOf = (p: SearchParams) => `${p.scope}|${p.state}|${p.q}|${p.limit}`;

/** Same query as the default list of a view: its result doubles as the sidebar count. */
export const countParams = (scope: ViewId): SearchParams => ({ scope, state: "open", q: "", limit: 100 });

/** Cached search; concurrent identical requests share one fetch and results stay fresh for a minute. */
export function loadSearch(p: SearchParams, refresh = false): Promise<SearchResult> {
  const k = keyOf(p);
  const hit = cache.get(k);
  if (!refresh && hit && Date.now() - hit.at < TTL_MS) return Promise.resolve(hit.res);
  const running = inflight.get(k);
  if (running && !refresh) return running;
  // never aborted: other consumers (the sidebar counts) may be waiting on the same request
  const run = searchPRs(p, { refresh })
    .then((res) => {
      cache.set(k, { at: Date.now(), res });
      listeners.forEach((f) => f());
      return res;
    })
    .finally(() => {
      if (inflight.get(k) === run) inflight.delete(k);
    });
  inflight.set(k, run);
  return run;
}

export type SearchState =
  | { phase: "idle" }
  | { phase: "loading"; prs: PRSummary[]; truncated: boolean }
  | { phase: "ready"; prs: PRSummary[]; truncated: boolean }
  | { phase: "error"; message: string };

/** Cross-repo PR list; shows cached results at once, then revalidates. The previous list stays visible while a changed query loads. */
export function usePRSearch(params: SearchParams | null): { state: SearchState; retry: () => void; refresh: () => void } {
  const [s, setS] = useState<SearchState>({ phase: "idle" });
  const [nonce, setNonce] = useState(0);
  const force = useRef(false);
  const scope = params?.scope;
  const state = params?.state;
  const q = params?.q;
  const limit = params?.limit;

  useEffect(() => {
    if (scope === undefined || state === undefined || q === undefined || limit === undefined) {
      setS({ phase: "idle" });
      return;
    }
    const p: SearchParams = { scope, state, q, limit };
    const refresh = force.current;
    force.current = false;
    let live = true;
    const hit = cache.get(keyOf(p));
    if (hit && !refresh) {
      setS({ phase: "ready", prs: hit.res.prs, truncated: hit.res.truncated });
      if (Date.now() - hit.at < TTL_MS) return;
    } else {
      setS((prev) => ({ phase: "loading", prs: prev.phase === "ready" || prev.phase === "loading" ? prev.prs : [], truncated: prev.phase === "ready" || prev.phase === "loading" ? prev.truncated : false }));
    }
    loadSearch(p, refresh)
      .then((r) => live && setS({ phase: "ready", prs: r.prs, truncated: r.truncated }))
      .catch((e: unknown) => live && setS((prev) => (prev.phase === "ready" ? prev : { phase: "error", message: e instanceof Error ? e.message : String(e) })));
    return () => {
      live = false;
    };
  }, [scope, state, q, limit, nonce]);

  const retry = useCallback(() => setNonce((n) => n + 1), []);
  const refresh = useCallback(() => {
    force.current = true;
    setNonce((n) => n + 1);
  }, []);
  return { state: s, retry, refresh };
}

export type ViewCount = CountPhase & { truncated?: boolean };
export type ViewCounts = Record<ViewId, ViewCount>;

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/**
 * Open-PR count of every cross-repo view. Review requested loads straight away (the landing page decision depends on it),
 * the others one after another in the background so they never compete with what the user is looking at.
 */
export function useViewCounts(): ViewCounts {
  const [, setTick] = useState(0);
  const [failed, setFailed] = useState<ReadonlySet<ViewId>>(new Set());

  useEffect(() => {
    const on = () => setTick((t) => t + 1);
    listeners.add(on);
    return () => void listeners.delete(on);
  }, []);

  useEffect(() => {
    let live = true;
    void (async () => {
      for (const [i, v] of VIEWS.entries()) {
        if (!live) return;
        if (i > 0) await sleep(i === 1 ? 700 : 350);
        if (!live) return;
        try {
          await loadSearch(countParams(v.id));
          if (live) setFailed((f) => (f.has(v.id) ? new Set([...f].filter((x) => x !== v.id)) : f));
        } catch {
          if (live) setFailed((f) => new Set(f).add(v.id));
        }
      }
    })();
    return () => {
      live = false;
    };
  }, []);

  const out = {} as ViewCounts;
  for (const v of VIEWS) {
    const hit = cache.get(keyOf(countParams(v.id)));
    out[v.id] = hit ? { phase: "ready", count: hit.res.prs.length, truncated: hit.res.truncated } : failed.has(v.id) ? { phase: "error" } : { phase: "loading" };
  }
  return out;
}
