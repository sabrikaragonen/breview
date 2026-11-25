import { memo, type MouseEvent } from "react";
import type { RepoSummary } from "../types";
import { hrefFor } from "../hooks/useRoute";
import { relativeTime } from "../lib/time";
import { ArchiveIcon, ForkIcon, LockIcon, RepoIcon, StarIcon } from "./icons";

export const ROW_HEIGHT = 30;

interface Props {
  repo: RepoSummary;
  index: number;
  current: boolean;
  /** the one row of the list that is a Tab stop */
  tabbable: boolean;
  pinned: boolean;
  onSelect: (repo: string) => void;
  onTogglePin: (repo: string) => void;
}

/** One repository of the sidebar, absolutely positioned by the windowed list. */
export const RepoRow = memo(function RepoRow({ repo, index, current, tabbable, pinned, onSelect, onTogglePin }: Props) {
  const known = repo.openPRs >= 0;
  const pushed = repo.pushedAt ? `pushed ${relativeTime(repo.pushedAt)}` : "";
  const title = [repo.nameWithOwner, pushed, repo.isArchived && "archived", repo.isFork && "fork", repo.description].filter(Boolean).join(" · ");
  const label = [
    repo.nameWithOwner,
    known && `${repo.openPRs} open pull ${repo.openPRs === 1 ? "request" : "requests"}`,
    repo.isPrivate && "private",
    repo.isFork && "fork",
    repo.isArchived && "archived",
  ]
    .filter(Boolean)
    .join(", ");
  const click = (e: MouseEvent) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onSelect(repo.nameWithOwner);
  };
  return (
    <div
      className={`repo-row${current ? " current" : ""}${known && repo.openPRs === 0 ? " no-prs" : ""}${pinned ? " pinned" : ""}`}
      data-row-idx={index}
      style={{ transform: `translateY(${index * ROW_HEIGHT}px)` }}
    >
      <a
        className="repo-main"
        href={hrefFor({ repo: repo.nameWithOwner, pr: null, view: null })}
        tabIndex={tabbable ? 0 : -1}
        title={title}
        aria-label={label}
        aria-current={current ? "page" : undefined}
        onClick={click}
      >
        <span className="repo-ico" title={repo.isPrivate ? "Private" : undefined}>{repo.isPrivate ? <LockIcon /> : <RepoIcon />}</span>
        <span className="repo-text">
          <span className="repo-owner">{repo.owner}/</span>
          <span className="repo-name">{repo.name}</span>
        </span>
        {repo.isFork && <span className="repo-flag" title="Fork"><ForkIcon /></span>}
        {repo.isArchived && <span className="repo-flag" title="Archived"><ArchiveIcon /></span>}
        <span className="badge" aria-hidden="true">{known ? repo.openPRs : ""}</span>
      </a>
      {known && (
        <button type="button" className="star" tabIndex={-1} aria-pressed={pinned} aria-label={pinned ? `Unpin ${repo.nameWithOwner}` : `Pin ${repo.nameWithOwner}`} title={pinned ? "Unpin (p)" : "Pin to the top (p)"} onClick={() => onTogglePin(repo.nameWithOwner)}>
          <StarIcon filled={pinned} />
        </button>
      )}
    </div>
  );
});
