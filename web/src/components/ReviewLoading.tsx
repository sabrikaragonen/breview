import { useEffect, useRef, useState } from "react";
import { fetchStatus, knownTitle } from "../api";
import type { PRRef, ReviewStatus } from "../types";

const POLL_MS = 700;
const LOG_LINES = 14;

export function ReviewLoading({ pr, onBack }: { pr: PRRef | null; onBack?: () => void }) {
  const [status, setStatus] = useState<ReviewStatus | null>(null);
  const logRef = useRef<HTMLPreElement>(null);

  const repo = pr?.repo;
  const number = pr?.number;
  useEffect(() => {
    const ctl = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const ref = repo !== undefined && number !== undefined ? { repo, number } : null;
    const tick = () => {
      fetchStatus(ref, ctl.signal)
        .then((s) => !ctl.signal.aborted && setStatus(s))
        .catch(() => undefined) // progress is best-effort; the review request reports real errors
        .finally(() => {
          if (!ctl.signal.aborted) timer = setTimeout(tick, POLL_MS);
        });
    };
    setStatus(null);
    tick();
    return () => {
      ctl.abort();
      clearTimeout(timer);
    };
  }, [repo, number]);

  useEffect(() => {
    const el = logRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [status?.log.length]);

  const title = pr ? knownTitle(pr) : undefined;
  const log = status?.log.slice(-LOG_LINES) ?? [];
  return (
    <div className="center-state" role="status" aria-live="polite">
      <div className="spinner" aria-hidden="true" />
      <h2 className="load-title">{pr ? <><span className="mono">{pr.repo}#{pr.number}</span>{title && <span className="load-pr-title"> {title}</span>}</> : "Loading review…"}</h2>
      <p className="muted load-msg">{status?.message || (pr ? "Preparing review…" : "")}</p>
      {log.length > 0 && <pre ref={logRef} className="load-log mono small muted">{log.join("\n")}</pre>}
      {pr && <p className="muted small">The first review of a repository clones it, which can take a few minutes.</p>}
      {onBack && <button type="button" className="link" onClick={onBack}>← Back to pull requests</button>}
    </div>
  );
}
