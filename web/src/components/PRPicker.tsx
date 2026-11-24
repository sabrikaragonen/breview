import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import type { PRRef, PRStateFilter } from "../types";
import type { ThemePref } from "../hooks/useTheme";
import { useDebounced } from "../hooks/useDebounced";
import { usePRs } from "../hooks/usePRs";
import { useRecentRepos } from "../hooks/useRecentRepos";
import { parsePRRef, parseRepo } from "../lib/prref";
import { PRList } from "./PRList";
import { PRStatus, StateSegmented } from "./PRStatus";

interface Props {
  repo: string;
  /** shown above the form when the URL asked for a PR but no repo is known */
  banner?: string;
  onOpenRepo: (repo: string) => void;
  onOpenPR: (ref: PRRef) => void;
  theme: ThemePref;
  onTheme: () => void;
  /** breview build version from /api/config */
  version?: string;
}

const THEME_ICON: Record<ThemePref, string> = { system: "◐", light: "☀", dark: "☾" };

export function PRPicker({ repo, banner, onOpenRepo, onOpenPR, theme, onTheme, version }: Props) {
  const [repoDraft, setRepoDraft] = useState(repo);
  const [filter, setFilter] = useState<PRStateFilter>("open");
  const [search, setSearch] = useState("");
  const q = useDebounced(search, 300);
  const { recent, remember } = useRecentRepos();
  const { state, retry } = usePRs(repo, filter, q, 100);
  const listRef = useRef<HTMLUListElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const [hint, setHint] = useState("");

  // back/forward changes the repo from outside
  useEffect(() => setRepoDraft(repo), [repo]);
  useEffect(() => {
    if (state.phase === "ready" && repo) remember(repo);
  }, [state.phase, repo, remember]);

  const openRepoText = (e: FormEvent) => {
    e.preventDefault();
    const ref = parsePRRef(repoDraft);
    if (ref) return onOpenPR(ref);
    const r = parseRepo(repoDraft);
    if (r) {
      setHint("");
      return onOpenRepo(r);
    }
    setHint("Enter a repository as owner/repo, or paste a pull request URL");
  };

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

  return (
    <div className="picker">
      <header className="picker-bar">
        <img className="logo" src="./bear.svg" alt="breview" title="breview" width={26} height={26} />
        <h1>Pull requests</h1>
        {version && <span className="muted small" title="breview version">{version}</span>}
        <button type="button" className="btn icon" onClick={onTheme} title={`Theme: ${theme} (click to change)`} aria-label={`Theme: ${theme}. Click to change`}>
          {THEME_ICON[theme]}
        </button>
      </header>
      <div className="picker-body">
        {banner && <div className="warn-banner" role="alert">{banner}</div>}
        <form className="repo-form" onSubmit={openRepoText}>
          <label className="field">
            <span className="field-label">Repository</span>
            <input
              className="input mono"
              value={repoDraft}
              onChange={(e) => setRepoDraft(e.target.value)}
              placeholder="owner/repo or a pull request URL"
              spellCheck={false}
              autoCapitalize="off"
              autoCorrect="off"
              aria-label="Repository (owner/repo) or pull request URL"
              autoFocus={!repo}
            />
          </label>
          <button type="submit" className="btn primary">Load</button>
        </form>
        {hint && <p className="small error">{hint}</p>}
        {recent.length > 0 && (
          <div className="recent" aria-label="Recent repositories">
            <span className="muted small">Recent</span>
            {recent.map((r) => (
              <button key={r} type="button" className={`chip chip-btn mono${r === repo ? " on" : ""}`} onClick={() => onOpenRepo(r)}>
                {r}
              </button>
            ))}
          </div>
        )}

        {repo ? (
          <>
            <div className="picker-tools">
              <StateSegmented value={filter} onChange={setFilter} />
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
              <span className="muted small count-label" aria-live="polite">{state.phase === "ready" ? `${state.prs.length} shown` : ""}</span>
            </div>
            <PRStatus state={state} repo={repo} filter={filter} q={q} onRetry={retry} />
            {prs.length > 0 && (
              <div className={`pr-list-wrap${busy ? " busy" : ""}`}>
                <PRList prs={prs} repo={repo} onOpen={(number) => onOpenPR({ repo, number })} listRef={listRef} onLeaveTop={() => searchRef.current?.focus()} />
              </div>
            )}
          </>
        ) : (
          <div className="pr-status">
            <p className="muted">Enter a repository above to list its pull requests.</p>
          </div>
        )}
      </div>
    </div>
  );
}
