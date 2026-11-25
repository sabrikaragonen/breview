import type { Review, ViewId } from "../types";
import type { ThemePref } from "../hooks/useTheme";
import type { PRRef } from "../types";
import type { Route } from "../lib/route";
import { PRSwitcher } from "./PRSwitcher";
import { ChecksPill } from "./ChecksPill";
import { ValidationChip } from "./ValidationChip";
import type { ChecksHandle } from "../hooks/useChecks";
import type { PlacedIssue } from "../lib/validation";
import { UpdateChip } from "./UpdateChip";

/** PR navigation; absent in local mode (single review, no picker). */
export interface TopBarNav {
  switcherOpen: boolean;
  onSwitcherOpen: (open: boolean) => void;
  onOpenPR: (ref: PRRef, origin?: ViewId) => void;
  onAll: () => void;
  /** where "All pull requests" goes: the view the review was opened from, else the repo */
  allRoute: Route;
  onRefresh: () => void;
}

interface Props {
  review: Review;
  reviewed: number;
  total: number;
  /** viewed earlier but changed since (not counted in `reviewed`) */
  updated?: number;
  /** changed files that live outside every pipeline: the lane under the graph */
  otherFiles: number;
  onGoToLane: () => void;
  filesCount: number;
  /** null when there is no conversation (local mode) or it is not loaded: the button is hidden */
  conversation: { count: number | null; onOpen: () => void } | null;
  onOpenFiles: () => void;
  theme: ThemePref;
  onTheme: () => void;
  nav: TopBarNav | null;
  /** CI status; null in local mode (hidden) */
  checks?: ChecksHandle | null;
  /** the validation chip's popover; jumping to an issue is up to the app */
  validation?: { open: boolean; onOpenChange: (open: boolean) => void; onJump: (issue: PlacedIssue) => void };
}

const THEME_ICON: Record<ThemePref, string> = { system: "◐", light: "☀", dark: "☾" };

export function TopBar({ review, reviewed, total, updated = 0, otherFiles, onGoToLane, filesCount, conversation, onOpenFiles, theme, onTheme, nav, checks, validation }: Props) {
  const { pr, summary } = review;
  const a = summary.assets;
  const pct = total ? Math.round((reviewed / total) * 100) : 0;
  return (
    <header className="topbar">
      <div className="tb-left">
        <img className="logo" src="./bear.svg" alt="breview" title="breview" width={26} height={26} />
        {nav ? (
          <PRSwitcher repo={pr.repo} currentNumber={pr.number} open={nav.switcherOpen} onOpenChange={nav.onSwitcherOpen} onOpenPR={nav.onOpenPR} onAll={nav.onAll} allRoute={nav.allRoute} />
        ) : (
          <span className="muted mono small">
            {pr.repo}#{pr.number}
          </span>
        )}
        <a className="pr-title" href={pr.url} target="_blank" rel="noreferrer" title={pr.title}>
          {pr.title}
        </a>
        <span className="muted small">by {pr.author}</span>
        <span className="mono small refs" title={`${pr.baseRef} ← ${pr.headRef}`}>
          <span className="ref">{pr.baseRef}</span> ← <span className="ref">{pr.headRef}</span>
        </span>
        {pr.state && pr.state.toLowerCase() !== "open" && <span className="chip">{pr.state}</span>}
      </div>
      <div className="tb-right">
        <div className="chips" aria-label="Summary">
          <span className="chip c-added">{a.added} added</span>
          <span className="chip c-modified">{a.modified} modified</span>
          <span className="chip c-removed">{a.removed} removed</span>
          {(a.renderedOnly ?? 0) > 0 && (
            <span className="chip c-rendered" title="Assets whose file did not change but whose rendered SQL did">
              ƒ {a.renderedOnly} rendered only
            </span>
          )}
          <span className="chip c-impacted">{a.impacted} impacted</span>
          <span className="chip">{summary.filesChanged} files</span>
          {validation && (
            <ValidationChip review={review} open={validation.open} onOpenChange={validation.onOpenChange} onJump={validation.onJump} pipelineName={(id) => review.pipelines.find((p) => p.id === id)?.name ?? id} />
          )}
          {otherFiles > 0 && (
            <button type="button" className="chip chip-btn" onClick={onGoToLane} title="Jump to the changed files that are not part of an asset or a pipeline">
              {otherFiles} other file{otherFiles === 1 ? "" : "s"}
            </button>
          )}
        </div>
        {checks && <ChecksPill checks={checks} />}
        <div className="progress" title={`${pct}% of changed assets and files marked viewed${updated > 0 ? `; ${updated} viewed earlier but changed since` : ""}`}>
          <span className="small">
            {reviewed} / {total} reviewed
            {updated > 0 && <span className="progress-updated"> · {updated} updated</span>}
          </span>
          <span className="bar" aria-hidden="true">
            <span style={{ width: `${pct}%` }} />
          </span>
        </div>
        {conversation && (
          <button type="button" className="btn" onClick={conversation.onOpen} title="Description, comments and review threads (c)">
            Conversation{conversation.count !== null && conversation.count > 0 && <span className="count">{conversation.count}</span>}
          </button>
        )}
        <button type="button" className="btn" onClick={onOpenFiles}>
          Files{filesCount > 0 && <span className="count">{filesCount}</span>}
        </button>
        {nav && (
          <button type="button" className="btn icon" onClick={nav.onRefresh} title="Reload this review from GitHub" aria-label="Reload review">
            ↻
          </button>
        )}
        <UpdateChip />
        <button type="button" className="btn icon" onClick={onTheme} title={`Theme: ${theme} (click to change)`} aria-label={`Theme: ${theme}. Click to change`}>
          {THEME_ICON[theme]}
        </button>
      </div>
    </header>
  );
}
