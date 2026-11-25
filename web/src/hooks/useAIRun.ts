import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "../api";
import { cancelSummary, lookupSummary, pollSummary, startSummary } from "../lib/aiApi";
import type { PRRef } from "../types";
import type { AIJob, AIScope, AISummary } from "../types/ai";

export type RunState =
  | { phase: "checking" }
  | { phase: "idle" }
  | { phase: "running"; jobId: string; startedAt: number; provider: string; partial: string }
  | { phase: "done"; result: AISummary }
  | { phase: "error"; message: string }
  | { phase: "cancelled" };

export interface AIRun {
  state: RunState;
  /** Starts a run (after the consent step), or shows the cached summary. `refresh` recomputes a finished one. */
  start: (refresh?: boolean) => Promise<void>;
  cancel: () => void;
}

interface Opts {
  ref: PRRef | null;
  scope: AIScope;
  /** "" for the whole PR */
  nodeId: string;
  provider: string;
  /** What the summary is about (the PR's head commit): another one starts from scratch. */
  version: string;
  /** Asks for consent; resolves with the provider to use, or null when the user backed out. */
  confirm: (preferred: string) => Promise<string | null>;
  /** The provider the user chose in the consent step differs from the current one. */
  onProvider: (id: string) => void;
}

const POLL_MS = 1000;
const MAX_POLL_FAILURES = 4;

function toState(job: AIJob): RunState {
  switch (job.state) {
    case "running":
      return { phase: "running", jobId: job.jobId ?? "", startedAt: Date.parse(job.startedAt ?? "") || Date.now(), provider: job.provider, partial: job.partial ?? "" };
    case "done":
      return job.result ? { phase: "done", result: job.result } : { phase: "error", message: "The server returned no result." };
    case "error":
      return { phase: "error", message: job.error || "The summary failed." };
    case "cancelled":
      return { phase: "cancelled" };
    default:
      return { phase: "idle" };
  }
}

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

/**
 * One summary (whole PR or one asset): on mount it only looks for a running or cached one, it never starts a run by
 * itself. `start` is the explicit user action; running jobs are polled once a second.
 */
export function useAIRun({ ref, scope, nodeId, provider, version, confirm, onProvider }: Opts): AIRun {
  const [state, setState] = useState<RunState>({ phase: "checking" });
  const stateRef = useRef(state);
  stateRef.current = state;
  const startedFor = useRef("");
  const keyFor = (p: string) => `${ref ? `${ref.repo}#${ref.number}` : "local"}@${version}|${scope}|${nodeId}|${p}`;
  const key = keyFor(provider);

  // find what is already there
  useEffect(() => {
    if (!provider) {
      setState({ phase: "idle" });
      return;
    }
    const cur = stateRef.current;
    if (startedFor.current === key && (cur.phase === "running" || cur.phase === "done")) return; // we just started this one
    const ac = new AbortController();
    setState({ phase: "checking" });
    lookupSummary(ref, scope, nodeId, provider, ac.signal)
      .then((job) => setState(toState(job)))
      .catch((e: unknown) => {
        if (ac.signal.aborted) return;
        setState(e instanceof ApiError && e.status === 409 ? { phase: "idle" } : { phase: "error", message: message(e) });
      });
    return () => ac.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- key covers ref, scope, nodeId and provider
  }, [key]);

  // follow a running job
  const jobId = state.phase === "running" ? state.jobId : "";
  useEffect(() => {
    if (!jobId) return;
    const ac = new AbortController();
    let failures = 0;
    const tick = async () => {
      while (!ac.signal.aborted) {
        await new Promise((r) => setTimeout(r, POLL_MS));
        if (ac.signal.aborted) return;
        try {
          const job = await pollSummary(jobId, ac.signal);
          failures = 0;
          if (ac.signal.aborted) return;
          setState((s) => (s.phase === "running" && s.jobId === jobId ? toState(job) : s));
          if (job.state !== "running") return;
        } catch (e) {
          if (ac.signal.aborted) return;
          if (e instanceof ApiError && e.status === 404) {
            setState({ phase: "error", message: "The run was lost (the breview server restarted). Start it again." });
            return;
          }
          if (++failures >= MAX_POLL_FAILURES) {
            setState({ phase: "error", message: `Lost contact with the server: ${message(e)}` });
            return;
          }
        }
      }
    };
    void tick();
    return () => ac.abort();
  }, [jobId]);

  const start = useCallback(
    async (refresh = false) => {
      if (stateRef.current.phase === "running") return;
      const chosen = await confirm(provider);
      if (!chosen) return;
      setState({ phase: "running", jobId: "", startedAt: Date.now(), provider: chosen, partial: "" });
      try {
        const job = await startSummary(ref, scope, nodeId, chosen, refresh);
        startedFor.current = keyFor(chosen);
        setState(toState(job));
        if (chosen !== provider) onProvider(chosen);
      } catch (e) {
        setState({ phase: "error", message: message(e) });
      }
    },
    [confirm, provider, ref, scope, nodeId, version, onProvider], // eslint-disable-line react-hooks/exhaustive-deps -- keyFor is derived from these
  );

  const cancel = useCallback(() => {
    const s = stateRef.current;
    if (s.phase !== "running") return;
    setState({ phase: "cancelled" });
    if (s.jobId) void cancelSummary(s.jobId).catch(() => undefined);
  }, []);

  return { state, start, cancel };
}
