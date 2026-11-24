import { memo, useEffect, useMemo, useRef, type KeyboardEvent, type MouseEvent, type RefObject } from "react";
import type { PRSummary } from "../types";
import { relativeTime } from "../lib/time";
import { readProgress, type ReviewProgress } from "../lib/progress";
import { prefetchReview } from "../api";
import { hrefFor } from "../hooks/useRoute";

const DECISION: Record<string, { label: string; cls: string }> = {
  APPROVED: { label: "Approved", cls: "tag-added" },
  CHANGES_REQUESTED: { label: "Changes requested", cls: "tag-removed" },
  REVIEW_REQUIRED: { label: "Review required", cls: "tag-modified" },
};
const MAX_LABELS = 3;
const HOVER_INTENT_MS = 150;

function StateBadge({ pr }: { pr: PRSummary }) {
  if (pr.state === "OPEN" && pr.isDraft) return <span className="tag tag-draft">Draft</span>;
  if (pr.state === "OPEN") return <span className="tag tag-open">Open</span>;
  if (pr.state === "MERGED") return <span className="tag tag-merged">Merged</span>;
  return <span className="tag tag-closed">Closed</span>;
}

interface RowProps {
  pr: PRSummary;
  repo: string;
  current: boolean;
  compact: boolean;
  progress: ReviewProgress | null;
  onOpen: (n: number) => void;
}

export const PRRow = memo(function PRRow({ pr, repo, current, compact, progress, onOpen }: RowProps) {
  const ref = useRef<HTMLAnchorElement>(null);
  useEffect(() => {
    if (current) ref.current?.scrollIntoView({ block: "nearest" });
  }, [current]);
  // Hover for a moment (or keyboard focus) is a strong hint the PR is about to be opened: warm the server and the client cache.
  const hoverTimer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(hoverTimer.current), []);
  const prefetch = () => prefetchReview({ repo, number: pr.number });
  const decision = DECISION[pr.reviewDecision];
  const click = (e: MouseEvent) => {
    // let the browser handle open-in-new-tab gestures
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onOpen(pr.number);
  };
  return (
    <li>
      <a
        ref={ref}
        className={`pr-row${current ? " current" : ""}`}
        href={hrefFor({ repo, pr: pr.number })}
        onClick={click}
        onPointerEnter={() => {
          window.clearTimeout(hoverTimer.current);
          hoverTimer.current = window.setTimeout(prefetch, HOVER_INTENT_MS);
        }}
        onPointerLeave={() => window.clearTimeout(hoverTimer.current)} // the request itself is never aborted
        onFocus={prefetch}
        aria-current={current ? "true" : undefined}
      >
        <span className="pr-line">
          <span className="pr-num mono">#{pr.number}</span>
          <span className="pr-title-text" title={pr.title}>{pr.title}</span>
          {current && <span className="tag tag-current">Current</span>}
          <StateBadge pr={pr} />
          {decision && !compact && <span className={`tag ${decision.cls}`}>{decision.label}</span>}
          <span className="pr-time muted small">{relativeTime(pr.updatedAt)}</span>
        </span>
        <span className="pr-line pr-sub muted small">
          <span>{pr.author}</span>
          {!compact && (
            <span className="mono refs" title={`${pr.baseRef} ← ${pr.headRef}`}>
              <span className="ref">{pr.baseRef}</span> ← <span className="ref">{pr.headRef}</span>
            </span>
          )}
          {!compact && pr.labels.slice(0, MAX_LABELS).map((l) => <span key={l} className="tag label">{l}</span>)}
          {!compact && pr.labels.length > MAX_LABELS && <span className="muted small" title={pr.labels.slice(MAX_LABELS).join(", ")}>+{pr.labels.length - MAX_LABELS}</span>}
          <span className="pr-stats">
            <span className="plus">+{pr.additions}</span> <span className="minus">−{pr.deletions}</span>
            <span> · {pr.changedFiles} {pr.changedFiles === 1 ? "file" : "files"}</span>
          </span>
          {progress && progress.reviewed > 0 && (
            <span className={`tag ${progress.reviewed >= progress.total ? "tag-added" : "tag-impacted"}`} title="Assets marked viewed in this browser">
              {progress.reviewed} / {progress.total} reviewed
            </span>
          )}
        </span>
      </a>
    </li>
  );
});

interface ListProps {
  prs: readonly PRSummary[];
  repo: string;
  currentNumber?: number;
  compact?: boolean;
  onOpen: (n: number) => void;
  /** ArrowUp on the first row hands focus back to the search field. */
  onLeaveTop?: () => void;
  listRef?: RefObject<HTMLUListElement | null>;
}

export function PRList({ prs, repo, currentNumber, compact = false, onOpen, onLeaveTop, listRef }: ListProps) {
  const progress = useMemo(() => new Map(prs.map((p) => [p.number, readProgress(repo, p.number)])), [prs, repo]);

  const onKeyDown = (e: KeyboardEvent<HTMLUListElement>) => {
    const keys = ["ArrowDown", "ArrowUp", "Home", "End"];
    if (!keys.includes(e.key)) return;
    const rows = [...e.currentTarget.querySelectorAll<HTMLAnchorElement>("a.pr-row")];
    const i = rows.indexOf(document.activeElement as HTMLAnchorElement);
    if (i === -1) return;
    e.preventDefault();
    if (e.key === "ArrowUp" && i === 0) return onLeaveTop?.();
    const next = e.key === "Home" ? 0 : e.key === "End" ? rows.length - 1 : Math.min(rows.length - 1, Math.max(0, i + (e.key === "ArrowDown" ? 1 : -1)));
    rows[next]?.focus();
  };

  return (
    <ul ref={listRef} className={`pr-list${compact ? " compact" : ""}`} onKeyDown={onKeyDown}>
      {prs.map((pr) => (
        <PRRow key={pr.number} pr={pr} repo={repo} current={pr.number === currentNumber} compact={compact} progress={progress.get(pr.number) ?? null} onOpen={onOpen} />
      ))}
    </ul>
  );
}
