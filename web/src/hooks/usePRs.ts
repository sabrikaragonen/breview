import { useCallback, useEffect, useState } from "react";
import { fetchPRs } from "../api";
import type { PRStateFilter, PRSummary } from "../types";

export type PRsState =
  | { phase: "idle" }
  | { phase: "loading"; prs: PRSummary[] }
  | { phase: "ready"; prs: PRSummary[]; repo: string }
  | { phase: "error"; message: string };

/** Fetches the PR list; stale requests are aborted and the previous list stays visible while a new one loads. */
export function usePRs(repo: string, state: PRStateFilter, q: string, limit = 50): { state: PRsState; retry: () => void } {
  const [s, setS] = useState<PRsState>({ phase: "idle" });
  const [nonce, setNonce] = useState(0);
  const retry = useCallback(() => setNonce((n) => n + 1), []);

  useEffect(() => {
    if (!repo) {
      setS({ phase: "idle" });
      return;
    }
    const ctl = new AbortController();
    setS((prev) => ({ phase: "loading", prs: prev.phase === "ready" || prev.phase === "loading" ? prev.prs : [] }));
    fetchPRs(repo, state, q, ctl.signal, limit)
      .then((r) => !ctl.signal.aborted && setS({ phase: "ready", prs: r.prs, repo: r.repo }))
      .catch((e: unknown) => {
        if (!ctl.signal.aborted) setS({ phase: "error", message: e instanceof Error ? e.message : String(e) });
      });
    return () => ctl.abort();
  }, [repo, state, q, limit, nonce]);

  return { state: s, retry };
}
