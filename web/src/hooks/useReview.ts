import { useCallback, useEffect, useRef, useState } from "react";
import { loadReview, reviewCache, type LoadResult } from "../api";
import { refKey } from "../lib/reviewCache";
import type { PRRef } from "../types";

export { refKey };

/** `quiet` loading is the first ~200 ms of a load: nothing is drawn yet, so a fast load never flashes the loading screen. */
export type ReviewState = { phase: "loading"; quiet: boolean } | { phase: "error"; message: string } | { phase: "ready"; result: LoadResult };

const QUIET_MS = 200;
const NOTICE_MS = 4000;

function initial(key: string): ReviewState {
  const cached = reviewCache.get(key);
  return cached ? { phase: "ready", result: cached } : { phase: "loading", quiet: true };
}

/**
 * Loads the review for `ref` (null = local mode). Switching PR aborts the in-flight request, and a result
 * that belongs to a previous PR is never shown. A review already in the client cache renders immediately and is
 * revalidated in the background; if the head commit moved, the new review is swapped in with a short notice.
 */
export function useReview(ref: PRRef | null): { state: ReviewState; reload: (refresh?: boolean) => void; notice: string | null } {
  const key = refKey(ref);
  const [held, setHeld] = useState<{ key: string; state: ReviewState }>(() => ({ key, state: initial(key) }));
  const [notice, setNotice] = useState<{ key: string; text: string } | null>(null);
  const reqId = useRef(0);
  const ctl = useRef<AbortController | null>(null);
  const quietTimer = useRef<number | undefined>(undefined);
  const noticeTimer = useRef<number | undefined>(undefined);
  const refRef = useRef(ref);
  refRef.current = ref;

  const start = useCallback((k: string, refresh: boolean) => {
    ctl.current?.abort();
    window.clearTimeout(quietTimer.current);
    const c = new AbortController();
    ctl.current = c;
    const id = ++reqId.current;
    const current = () => id === reqId.current && !c.signal.aborted;

    const cached = refresh ? undefined : reviewCache.get(k);
    if (cached) {
      setHeld({ key: k, state: { phase: "ready", result: cached } });
      loadReview(refRef.current, { signal: c.signal })
        .then((fresh) => {
          if (!current()) return;
          reviewCache.keep(k, fresh);
          if (fresh.review.pr.headSha === cached.review.pr.headSha) return;
          setHeld({ key: k, state: { phase: "ready", result: fresh } });
          setNotice({ key: k, text: "Updated to latest commit" });
          window.clearTimeout(noticeTimer.current);
          noticeTimer.current = window.setTimeout(() => setNotice(null), NOTICE_MS);
        })
        .catch(() => undefined); // the cached review is still good; a failed silent refresh is not worth an error screen
      return;
    }

    setHeld({ key: k, state: { phase: "loading", quiet: !refresh } });
    if (!refresh) {
      quietTimer.current = window.setTimeout(() => {
        if (current()) setHeld((h) => (h.key === k && h.state.phase === "loading" ? { key: k, state: { phase: "loading", quiet: false } } : h));
      }, QUIET_MS);
    }
    const pending = refresh ? undefined : reviewCache.inflight(k); // a hover prefetch is already on its way
    (pending ?? loadReview(refRef.current, { signal: c.signal, refresh }))
      .then((result) => {
        if (!current()) return;
        window.clearTimeout(quietTimer.current);
        reviewCache.keep(k, result);
        setHeld({ key: k, state: { phase: "ready", result } });
      })
      .catch((e: unknown) => {
        if (!current()) return;
        window.clearTimeout(quietTimer.current);
        setHeld({ key: k, state: { phase: "error", message: e instanceof Error ? e.message : String(e) } });
      });
  }, []);

  useEffect(() => {
    start(key, false);
    return () => {
      reqId.current++;
      ctl.current?.abort();
      window.clearTimeout(quietTimer.current);
    };
  }, [key, start]);
  useEffect(() => () => window.clearTimeout(noticeTimer.current), []);

  const reload = useCallback((refresh = false) => start(key, refresh), [key, start]);
  return { state: held.key === key ? held.state : initial(key), reload, notice: notice?.key === key ? notice.text : null };
}
