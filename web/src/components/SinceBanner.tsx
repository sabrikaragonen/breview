import { useEffect, useState } from "react";
import type { PRRef } from "../types";
import type { CommitInfo } from "../types/since";
import { fetchCommits, HistoryError } from "../sinceApi";
import { relativeTime } from "../lib/time";
import { shortSha } from "./UpdatedMarker";

type CommitsState = { phase: "loading" } | { phase: "ready"; commits: CommitInfo[] } | { phase: "rewritten" } | { phase: "error"; message: string };

function useCommits(ref: PRRef | null, from: string): CommitsState {
  const [state, setState] = useState<CommitsState>({ phase: "loading" });
  useEffect(() => {
    const c = new AbortController();
    setState({ phase: "loading" });
    fetchCommits(ref, from, c.signal)
      .then((commits) => setState({ phase: "ready", commits }))
      .catch((e: unknown) => {
        if (c.signal.aborted) return;
        if (e instanceof HistoryError && e.problem) setState({ phase: "rewritten" });
        else setState({ phase: "error", message: e instanceof Error ? e.message : String(e) });
      });
    return () => c.abort();
  }, [ref?.repo, ref?.number, from]); // eslint-disable-line react-hooks/exhaustive-deps
  return state;
}

interface Props {
  pr: PRRef | null;
  from: string;
  to: string;
  changed: number;
  onShowOnly: () => void;
  onStep: () => void;
  onDismiss: () => void;
}

/** "N items changed since your last visit (abc1234 → def5678, 3 commits)" with the commits one click away. */
export function SinceBanner({ pr, from, to, changed, onShowOnly, onStep, onDismiss }: Props) {
  const commits = useCommits(pr, from);
  const [open, setOpen] = useState(false);
  const tail = commits.phase === "ready" ? `, ${commits.commits.length} commit${commits.commits.length === 1 ? "" : "s"}` : commits.phase === "rewritten" ? ", history was rewritten" : "";
  const canExpand = commits.phase === "ready" && commits.commits.length > 0;
  return (
    <div className="since-banner" role="region" aria-label="Changes since your last visit">
      <div className="since-main">
        <span className="since-text">
          <b>
            {changed} item{changed === 1 ? "" : "s"}
          </b>{" "}
          changed since your last visit (<span className="mono">{shortSha(from)}</span> → <span className="mono">{shortSha(to)}</span>
          {tail})
        </span>
        <span className="since-actions">
          {canExpand && (
            <button type="button" className="link small" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
              {open ? "Hide commits" : "Show commits"}
            </button>
          )}
          {changed > 0 && (
            <>
              <button type="button" className="btn small" onClick={onShowOnly}>
                Show only these
              </button>
              <button type="button" className="btn small primary" onClick={onStep}>
                Step through them
              </button>
            </>
          )}
          <button type="button" className="btn icon small" onClick={onDismiss} aria-label="Dismiss" title="Dismiss">
            ✕
          </button>
        </span>
      </div>
      {open && commits.phase === "ready" && (
        <ul className="since-commits">
          {commits.commits.map((c) => (
            <li key={c.sha}>
              <span className="mono sha">{c.shortSha}</span>
              <span className="msg" title={c.message}>
                {c.message}
              </span>
              <span className="muted small">
                {c.author} · {relativeTime(c.committedAt)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
