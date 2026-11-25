import { useCallback, useEffect, useRef, useState } from "react";
import { fetchChecks } from "../checksApi";
import { POLL_MS, shouldPoll } from "../lib/checks";
import type { PRRef } from "../types";
import type { Checks } from "../types/validation";

export type ChecksState = { phase: "loading" } | { phase: "error"; message: string } | { phase: "ready"; data: Checks };

export interface ChecksHandle {
  state: ChecksState;
  refreshing: boolean;
  /** asks the backend to bypass its 20 s cache */
  refresh: () => void;
}

/**
 * CI status of a PR, loaded alongside the review (never blocking it). While any check is pending it refreshes every
 * 30 s, but only while the tab is visible; it also refreshes right away when the tab becomes visible again.
 * `ref === null` (local mode) loads nothing and returns null.
 */
export function useChecks(ref: PRRef | null): ChecksHandle | null {
  const repo = ref?.repo ?? "";
  const number = ref?.number ?? 0;
  const [state, setState] = useState<ChecksState>({ phase: "loading" });
  const [refreshing, setRefreshing] = useState(false);
  const ctl = useRef<AbortController | null>(null);
  const overall = useRef<Checks["overall"] | null>(null);

  const load = useCallback(
    (refresh: boolean, quiet: boolean) => {
      if (!repo) return;
      ctl.current?.abort();
      const c = new AbortController();
      ctl.current = c;
      if (!quiet) setRefreshing(true);
      fetchChecks({ repo, number }, { signal: c.signal, refresh })
        .then((data) => {
          if (c.signal.aborted) return;
          overall.current = data.overall;
          setState({ phase: "ready", data });
          setRefreshing(false);
        })
        .catch((e: unknown) => {
          if (c.signal.aborted) return;
          setRefreshing(false);
          // a failed poll keeps what is on screen
          setState((s) => (s.phase === "ready" ? s : { phase: "error", message: e instanceof Error ? e.message : String(e) }));
        });
    },
    [repo, number],
  );

  useEffect(() => {
    if (!repo) return;
    overall.current = null;
    setState({ phase: "loading" });
    load(false, true);
    const tick = window.setInterval(() => {
      if (overall.current && shouldPoll(overall.current, document.visibilityState === "visible")) load(true, true);
    }, POLL_MS);
    const onVisible = () => {
      if (overall.current && shouldPoll(overall.current, document.visibilityState === "visible")) load(true, true);
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      window.clearInterval(tick);
      document.removeEventListener("visibilitychange", onVisible);
      ctl.current?.abort();
    };
  }, [repo, number, load]);

  const refresh = useCallback(() => load(true, false), [load]);
  if (!ref) return null;
  return { state, refreshing, refresh };
}
