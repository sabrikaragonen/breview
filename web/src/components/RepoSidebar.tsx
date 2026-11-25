import { useMemo, useRef, useState, type FormEvent, type KeyboardEvent, type RefObject } from "react";
import type { ReposState } from "../hooks/useRepos";
import type { ViewCounts } from "../hooks/usePRSearch";
import { usePinnedRepos } from "../hooks/usePinnedRepos";
import { useStoredState } from "../hooks/storage";
import { parsePRRef, parseRepo } from "../lib/prref";
import { buildRepoRows, externalRepo, filterRepos, ownerCounts, sortByPushed, type RepoRowItem } from "../lib/repos";
import type { PRRef, ViewId } from "../types";
import { RefreshIcon } from "./icons";
import { RepoList, type RepoListHandle } from "./RepoList";
import { ViewNav } from "./ViewNav";

const isBool = (v: unknown): v is boolean => typeof v === "boolean";

interface Props {
  repos: ReposState;
  onRetryRepos: () => void;
  onRefreshRepos: () => void;
  counts: ViewCounts;
  view: ViewId | null;
  /** the repository being viewed, "" for none */
  repo: string;
  /** repositories opened earlier that may not be in the list */
  recent: readonly string[];
  filterRef: RefObject<HTMLInputElement | null>;
  onSelectView: (view: ViewId) => void;
  onSelectRepo: (repo: string) => void;
  onOpenPR: (ref: PRRef) => void;
}

/** Left pane of the landing page: cross-repo views, then every repository the user can access. */
export function RepoSidebar({ repos, onRetryRepos, onRefreshRepos, counts, view, repo, recent, filterRef, onSelectView, onSelectRepo, onOpenPR }: Props) {
  const root = useRef<HTMLElement>(null);
  const openRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<RepoListHandle>(null);
  const [query, setQuery] = useState("");
  const [owner, setOwner] = useState("");
  const [hideEmpty, setHideEmpty] = useStoredState<boolean>("breview:hide-empty-repos", true, isBool);
  const { pinned, toggle } = usePinnedRepos();
  const [draft, setDraft] = useState("");
  const [hint, setHint] = useState("");

  const all = useMemo(() => (repos.phase === "ready" ? sortByPushed(repos.data.repos) : []), [repos]);
  const known = useMemo(() => new Set(all.map((r) => r.nameWithOwner)), [all]);
  const owners = useMemo(() => ownerCounts(filterRepos(all, { query, owner: "", hideEmpty, pinned, keep: repo })), [all, query, hideEmpty, pinned, repo]);
  const filtered = useMemo(() => filterRepos(all, { query, owner, hideEmpty, pinned, keep: repo }), [all, query, owner, hideEmpty, pinned, repo]);

  // repositories that are open or remembered but not in the list (typed by hand, or outside what GitHub returned)
  const extras = useMemo(() => {
    if (repos.phase !== "ready") return [];
    const names = [...new Set([repo, ...recent].filter((r) => r && !known.has(r)))];
    return filterRepos(names.map(externalRepo), { query, owner, hideEmpty: false });
  }, [repos.phase, repo, recent, known, query, owner]);

  const rows = useMemo<RepoRowItem[]>(() => {
    const main = buildRepoRows(filtered, pinned);
    if (extras.length === 0) return main;
    return [{ kind: "header", id: "h:extra", label: "Not in your list", count: extras.length }, ...extras.map((r): RepoRowItem => ({ kind: "repo", id: r.nameWithOwner, repo: r })), ...main];
  }, [filtered, extras, pinned]);

  const submitOpen = (e: FormEvent) => {
    e.preventDefault();
    const pr = parsePRRef(draft);
    if (pr) return onOpenPR(pr);
    const r = parseRepo(draft);
    if (r) {
      setHint("");
      setDraft("");
      return onSelectRepo(r);
    }
    setHint("Use owner/repo, owner/repo#123 or a pull request URL");
  };

  const sidebarItems = () => [...(root.current?.querySelectorAll<HTMLAnchorElement>("a.nav-item") ?? [])];
  const onFilterKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      listRef.current?.focusActive();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      sidebarItems().at(-1)?.focus();
    } else if (e.key === "Escape" && (query || owner)) {
      e.preventDefault();
      setQuery("");
      setOwner("");
    }
  };

  const total = all.length;
  const filtering = query !== "" || owner !== "";
  const hiddenEmpty = hideEmpty && total > 0 ? all.filter((r) => r.openPRs === 0 && !pinned.has(r.nameWithOwner) && r.nameWithOwner !== repo).length : 0;

  return (
    <aside ref={root} className="sidebar" aria-label="Browse pull requests">
      <form className="sb-open" onSubmit={submitOpen}>
        <input
          ref={openRef}
          className="input mono sm"
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value);
            setHint("");
          }}
          placeholder="Open repo or PR…"
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          aria-label="Open a repository or pull request: owner/repo, owner/repo#123 or a pull request URL"
          aria-describedby={hint ? "sb-open-hint" : undefined}
          aria-invalid={hint ? true : undefined}
        />
      </form>
      {hint && <p id="sb-open-hint" className="small error sb-hint" role="alert">{hint}</p>}

      <div className="sb-title"><span>Pull requests</span></div>
      <ViewNav counts={counts} current={repo ? null : view} onSelect={onSelectView} onLeaveTop={() => openRef.current?.focus()} onLeaveBottom={() => filterRef.current?.focus()} />

      <div className="sb-title">
        <span>Repositories</span>
        {repos.phase === "ready" && <span className="muted">{total}{repos.data.truncated ? "+" : ""}</span>}
        <button type="button" className={`btn icon ghost${repos.phase === "ready" && repos.refreshing ? " spin" : ""}`} onClick={onRefreshRepos} disabled={repos.phase === "loading" || (repos.phase === "ready" && repos.refreshing)} title="Reload repositories and counts from GitHub" aria-label="Reload repositories">
          <RefreshIcon />
        </button>
      </div>
      <div className="sb-filter">
        <input
          ref={filterRef}
          className="input sm"
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={onFilterKey}
          placeholder="Filter repositories…  ( / )"
          aria-label="Filter repositories by owner or name"
          aria-keyshortcuts="/"
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
        />
        <div className="sb-opts">
          <select className="input sm" value={owner} onChange={(e) => setOwner(e.target.value)} aria-label="Filter by owner" disabled={repos.phase !== "ready"}>
            <option value="">All owners</option>
            {owner && !owners.some((o) => o.owner === owner) && <option value={owner}>{owner} (0)</option>}
            {owners.map((o) => (
              <option key={o.owner} value={o.owner}>
                {o.owner} ({o.count})
              </option>
            ))}
          </select>
          <label className="check" title="Hide repositories that have no open pull requests (pinned ones stay)">
            <input type="checkbox" checked={hideEmpty} onChange={(e) => setHideEmpty(e.target.checked)} />
            <span>Only with open PRs</span>
          </label>
        </div>
      </div>

      {repos.phase === "loading" && (
        <div className="sb-skeleton" role="status" aria-label="Loading repositories">
          {Array.from({ length: 9 }, (_, i) => (
            <div key={i} className="skel-row">
              <span className="skel dot" />
              <span className="skel line" style={{ width: `${48 + ((i * 29) % 40)}%` }} />
              <span className="skel pill" />
            </div>
          ))}
        </div>
      )}
      {repos.phase === "error" && (
        <div className="sb-msg" role="alert">
          <p className="error small">{repos.message}</p>
          <button type="button" className="btn" onClick={onRetryRepos}>Retry</button>
        </div>
      )}
      {repos.phase === "ready" && (
        <>
          {rows.length > 0 ? (
            <RepoList rows={rows} selected={repo} pinned={pinned} onSelect={onSelectRepo} onTogglePin={toggle} onLeaveTop={() => filterRef.current?.focus()} handleRef={listRef} />
          ) : (
            <div className="sb-msg">
              <p className="muted small">{total === 0 ? "No repositories found." : filtering ? "No repositories match." : "No repositories have open pull requests."}</p>
              {filtering && <button type="button" className="btn" onClick={() => { setQuery(""); setOwner(""); }}>Clear filters</button>}
              {!filtering && hideEmpty && total > 0 && <button type="button" className="btn" onClick={() => setHideEmpty(false)}>Show all {total}</button>}
            </div>
          )}
          <div className="sb-foot small muted" aria-live="polite">
            {repos.refreshError ? <span className="error" title={repos.refreshError}>Reload failed: {repos.refreshError}</span> : <span>{filtered.length} of {total} repos{hiddenEmpty > 0 && !filtering ? ` · ${hiddenEmpty} without open PRs hidden` : ""}</span>}
            {repos.data.truncated && <span title="GitHub returned only part of your repositories">The list is truncated. Use “Open repo or PR…” for the rest.</span>}
          </div>
        </>
      )}
    </aside>
  );
}
