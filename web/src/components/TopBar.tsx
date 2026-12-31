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
import { Account } from "./Account";
import { BreakingChip } from "./BreakingChip";
import type { ColumnImpact } from "../types/columns";
import type { AssetNode } from "../types";
import { Popover } from "./Popover";
import { useTopBarTier } from "../hooks/useTopBarTier";
import { useState } from "react";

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
  /** null when no agent CLI is installed: the button is hidden */
  ai?: { onOpen: () => void; running: boolean; ready: boolean } | null;
  /** null in local mode or while the conversation is not loaded: no review button */
  submitReview?: { pending: number; onOpen: () => void; latest: { label: string; url: string } | null } | null;
  /** column-level changes (removed / renamed / retyped columns); the chip is hidden without any */
  columnImpacts?: { impacts: readonly ColumnImpact[]; byId: ReadonlyMap<string, AssetNode>; onPick: (nodeId: string, column: string) => void };
  theme: ThemePref;
  onTheme: () => void;
  nav: TopBarNav | null;
  /** CI status; null in local mode (hidden) */
  checks?: ChecksHandle | null;
  /** the validation chip's popover; jumping to an issue is up to the app */
  validation?: { open: boolean; onOpenChange: (open: boolean) => void; onJump: (issue: PlacedIssue) => void };
}

const SHORT_REVIEW: Record<string, string> = { "You approved": "Approved", "You requested changes": "Changes req.", "You commented": "Commented" };

const THEME_ICON: Record<ThemePref, string> = { system: "◐", light: "☀", dark: "☾" };

export function TopBar({ review, reviewed, total, updated = 0, otherFiles, onGoToLane, filesCount, conversation, onOpenFiles, ai, submitReview, columnImpacts, theme, onTheme, nav, checks, validation }: Props) {
  const { pr, summary } = review;
  const a = summary.assets;
  const pct = total ? Math.round((reviewed / total) * 100) : 0;
  const tier = useTopBarTier();
  const compact = tier !== "full";
  const tight = tier === "tight";
  const [sumOpen, setSumOpen] = useState(false);
  const [moreOpen, setMoreOpen] = useState(false);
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
          {compact ? (
            <Popover
              open={sumOpen}
              onOpenChange={setSumOpen}
              label="Summary of the changes"
              trigger={(t) => (
                <button type="button" className="chip chip-btn chip-sum" {...t} title="Added, modified and removed assets; open for the full summary">
                  <span className="sum-added">+{a.added}</span>
                  <span className="sum-modified">~{a.modified}</span>
                  <span className="sum-removed">−{a.removed}</span>
                  <span aria-hidden="true">▾</span>
                </button>
              )}
            >
              <div className="sum-list">
                <span className="chip c-added">{a.added} added</span>
                <span className="chip c-modified">{a.modified} modified</span>
                <span className="chip c-removed">{a.removed} removed</span>
                {(a.renderedOnly ?? 0) > 0 && <span className="chip c-rendered">ƒ {a.renderedOnly} rendered only</span>}
                <span className="chip c-impacted">{a.impacted} impacted</span>
                <span className="chip">{summary.filesChanged} files</span>
                {otherFiles > 0 && (
                  <button type="button" className="chip chip-btn" onClick={() => { setSumOpen(false); onGoToLane(); }}>
                    {otherFiles} other file{otherFiles === 1 ? "" : "s"}
                  </button>
                )}
              </div>
            </Popover>
          ) : (
            <>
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
            </>
          )}
          {columnImpacts && <BreakingChip impacts={columnImpacts.impacts} byId={columnImpacts.byId} onPick={columnImpacts.onPick} short={compact} />}
          {validation && (
            <ValidationChip review={review} open={validation.open} onOpenChange={validation.onOpenChange} onJump={validation.onJump} pipelineName={(id) => review.pipelines.find((p) => p.id === id)?.name ?? id} />
          )}
          {!compact && otherFiles > 0 && (
            <button type="button" className="chip chip-btn" onClick={onGoToLane} title="Jump to the changed files that are not part of an asset or a pipeline">
              {otherFiles} other file{otherFiles === 1 ? "" : "s"}
            </button>
          )}
        </div>
        {checks && <ChecksPill checks={checks} />}
        <div className={`progress${compact ? " compact" : ""}`} title={`${pct}% of changed assets and files marked viewed${updated > 0 ? `; ${updated} viewed earlier but changed since` : ""}`}>
          <span className="small">
            {compact ? `${reviewed}/${total}` : `${reviewed} / ${total} reviewed`}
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
        {ai && (
          <button type="button" className="btn ai-btn" onClick={ai.onOpen} title="AI summary of this pull request (a)" aria-label="AI summary">
            <span aria-hidden="true">✦</span>
            {!compact && <span className="ai-label"> AI summary</span>}
            {ai.running && <span className="ai-dot" role="status" aria-label="running" />}
            {!ai.running && ai.ready && <span className="ai-dot ready" aria-label="ready" />}
          </button>
        )}
        {!tight && (
          <button type="button" className="btn" onClick={onOpenFiles}>
            Files{filesCount > 0 && <span className="count">{filesCount}</span>}
          </button>
        )}
        {submitReview && (
          <>
            {submitReview.latest && (
              <a className="chip chip-review" href={submitReview.latest.url} target="_blank" rel="noreferrer" title="Your latest review on GitHub">
                {compact ? (SHORT_REVIEW[submitReview.latest.label] ?? submitReview.latest.label) : submitReview.latest.label}
              </a>
            )}
            <button type="button" className="btn primary" onClick={submitReview.onOpen} title="Finish your review: comment, approve or request changes (r)">
              Review{submitReview.pending > 0 && <span className="count on-primary">{submitReview.pending}</span>}
            </button>
          </>
        )}
        {tight && (
          <Popover
            open={moreOpen}
            onOpenChange={setMoreOpen}
            label="More"
            trigger={(t) => (
              <button type="button" className="btn icon" {...t} title="Files and reload" aria-label="More">
                ⋯
              </button>
            )}
          >
            <div className="more-list">
              <button type="button" className="btn" onClick={() => { setMoreOpen(false); onOpenFiles(); }}>
                Files{filesCount > 0 && <span className="count">{filesCount}</span>}
              </button>
              {nav && (
                <button type="button" className="btn" onClick={() => { setMoreOpen(false); nav.onRefresh(); }}>
                  Reload review from GitHub
                </button>
              )}
            </div>
          </Popover>
        )}
        {nav && !tight && (
          <button type="button" className="btn icon" onClick={nav.onRefresh} title="Reload this review from GitHub" aria-label="Reload review">
            ↻
          </button>
        )}
        <UpdateChip />
        <button type="button" className="btn icon" onClick={onTheme} title={`Theme: ${theme} (click to change)`} aria-label={`Theme: ${theme}. Click to change`}>
          {THEME_ICON[theme]}
        </button>
        <Account />
      </div>
    </header>
  );
}
