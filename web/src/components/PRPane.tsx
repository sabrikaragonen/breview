import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import type { PRRef, PRStateFilter, ViewId } from "../types";
import { useDebounced } from "../hooks/useDebounced";
import { usePRs } from "../hooks/usePRs";
import { usePRSearch } from "../hooks/usePRSearch";
import { useRecentRepos } from "../hooks/useRecentRepos";
import { parsePRRef } from "../lib/prref";
import { VIEWS } from "../lib/views";
import { RefreshIcon } from "./icons";
import { PRList } from "./PRList";
import { PRStatus, StateSegmented } from "./PRStatus";

export type PaneSelection = { kind: "repo"; repo: string } | { kind: "view"; view: ViewId };

interface Props {
  selection: PaneSelection;
  filter: PRStateFilter;
  onFilter: (f: PRStateFilter) => void;
  groupBy: boolean;
  onGroupBy: (v: boolean) => void;
  onOpenPR: (ref: PRRef) => void;
  onSelectRepo: (repo: string) => void;
}

const STATE_NOUN: Record<PRStateFilter, string> = { open: "open", merged: "merged", closed: "closed", all: "total" };

/** The PR list of one repository or one cross-repo view. Remounted per selection, so search text and loading state never leak between them. */
export function PRPane({ selection, filter, onFilter, groupBy, onGroupBy, onOpenPR, onSelectRepo }: Props) {
  const repo = selection.kind === "repo" ? selection.repo : "";
  const view = selection.kind === "view" ? VIEWS.find((v) => v.id === selection.view) : undefined;
  const [search, setSearch] = useState("");
  const q = useDebounced(search, 300);
  const { remember } = useRecentRepos();
  const single = usePRs(repo, filter, q, 100);
  const multi = usePRSearch(view ? { scope: view.id, state: filter, q, limit: 100 } : null);
  const { state, retry } = view ? multi : single;
  const listRef = useRef<HTMLUListElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (single.state.phase === "ready" && repo) remember(repo);
  }, [single.state.phase, repo, remember]);

  const onSearchKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      const ref = parsePRRef(search);
      if (ref) {
        e.preventDefault();
        onOpenPR(ref);
      }
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      listRef.current?.querySelector<HTMLAnchorElement>("a.pr-row")?.focus();
    }
  };

  const prs = state.phase === "ready" || state.phase === "loading" ? state.prs : [];
  const busy = state.phase === "loading" && prs.length > 0;
  const truncated = (state.phase === "ready" || state.phase === "loading") && "truncated" in state && state.truncated;
  const [owner = "", name = ""] = repo.split("/");
  const title = view ? view.label : `${owner}/${name}`;
  const count = state.phase === "ready" ? `${state.prs.length}${truncated ? "+" : ""} ${STATE_NOUN[filter]}` : "";

  return (
    <section className="pane" aria-label={title}>
      <div className="pane-head">
        <h2 className="pane-title">
          {view ? view.label : (
            <>
              <span className="repo-owner">{owner}/</span>
              {name}
            </>
          )}
        </h2>
        {!view && (
          <a className="pane-ext muted small" href={`https://github.com/${repo}`} target="_blank" rel="noreferrer" title="Open on GitHub">
            GitHub ↗
          </a>
        )}
        <span className="pane-count muted small" aria-live="polite">{count}</span>
        <span className="grow" />
        {view && (
          <button type="button" className={`btn toggle${groupBy ? " on" : ""}`} aria-pressed={groupBy} onClick={() => onGroupBy(!groupBy)} title="Lay the list out in one section per repository">
            Group by repo
          </button>
        )}
        <button type="button" className="btn icon" onClick={view ? multi.refresh : retry} title="Reload from GitHub" aria-label="Reload pull requests" disabled={state.phase === "loading" && prs.length === 0}>
          <RefreshIcon />
        </button>
      </div>
      <p className="pane-hint muted small">{view ? view.hint : " "}</p>
      <div className="picker-tools">
        <StateSegmented value={filter} onChange={onFilter} />
        <input
          ref={searchRef}
          className="input grow"
          type="search"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          onKeyDown={onSearchKey}
          placeholder="Search title, author, branch, label…  (or paste a PR URL / owner/repo#123)"
          aria-label="Search pull requests"
          spellCheck={false}
        />
      </div>
      <PRStatus state={state} where={view ? `for ${view.label}` : `in ${repo}`} filter={filter} q={q} onRetry={retry} />
      {prs.length > 0 && (
        <div className={`pr-list-wrap${busy ? " busy" : ""}`}>
          <PRList prs={prs} repo={repo} showRepo={!!view} groupBy={groupBy} onOpen={onOpenPR} onSelectRepo={onSelectRepo} listRef={listRef} onLeaveTop={() => searchRef.current?.focus()} />
        </div>
      )}
      {truncated && prs.length > 0 && <p className="pane-note muted small">Showing the {prs.length} most recently updated. Search to narrow it down.</p>}
    </section>
  );
}
