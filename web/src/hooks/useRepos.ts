import { useCallback, useEffect, useRef, useState } from "react";
import { fetchRepos } from "../api";
import type { ReposResult } from "../types";

export type ReposState =
  | { phase: "loading" }
  | { phase: "ready"; data: ReposResult; refreshing: boolean; refreshError?: string }
  | { phase: "error"; message: string };

/** The repository list is loaded once per page view and reused when the user goes into a review and back. */
let cache: ReposResult | null = null;

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

export function useRepos(): { state: ReposState; retry: () => void; refresh: () => void } {
  const [state, setState] = useState<ReposState>(() => (cache ? { phase: "ready", data: cache, refreshing: false } : { phase: "loading" }));
  const [nonce, setNonce] = useState(0);
  const forceRefresh = useRef(false);

  useEffect(() => {
    if (cache && !forceRefresh.current) return;
    const refresh = forceRefresh.current;
    forceRefresh.current = false;
    const ctl = new AbortController();
    setState((s) => (s.phase === "ready" ? { ...s, refreshing: true, refreshError: undefined } : { phase: "loading" }));
    let timer: number | undefined;
    // The server answers at once with a saved list marked stale while it reads a fresh one; ask again until it has it.
    const settle = (data: ReposResult, triesLeft: number) => {
      if (ctl.signal.aborted) return;
      cache = data;
      const waiting = data.stale === true && triesLeft > 0;
      setState({ phase: "ready", data, refreshing: waiting });
      if (!waiting) return;
      timer = window.setTimeout(() => {
        fetchRepos({ signal: ctl.signal })
          .then((next) => settle(next, triesLeft - 1))
          .catch(() => {
            if (!ctl.signal.aborted) setState({ phase: "ready", data, refreshing: false });
          });
      }, 3000);
    };
    fetchRepos({ signal: ctl.signal, refresh })
      .then((data) => settle(data, 8))
      .catch((e: unknown) => {
        if (ctl.signal.aborted) return;
        // a failed refresh keeps the list that is already on screen
        setState((s) => (s.phase === "ready" ? { ...s, refreshing: false, refreshError: message(e) } : { phase: "error", message: message(e) }));
      });
    return () => {
      ctl.abort();
      window.clearTimeout(timer);
    };
  }, [nonce]);

  const retry = useCallback(() => setNonce((n) => n + 1), []);
  const refresh = useCallback(() => {
    forceRefresh.current = true;
    setNonce((n) => n + 1);
  }, []);
  return { state, retry, refresh };
}
