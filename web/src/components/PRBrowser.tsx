import { useCallback, useEffect, useRef, useState } from "react";
import type { PRRef, PRStateFilter, ViewId } from "../types";
import type { ThemePref } from "../hooks/useTheme";
import { useStoredState } from "../hooks/storage";
import { useRepos } from "../hooks/useRepos";
import { useViewCounts } from "../hooks/usePRSearch";
import { useRecentRepos } from "../hooks/useRecentRepos";
import { useLandingTarget } from "../hooks/useLandingTarget";
import { useMediaQuery } from "../hooks/useMediaQuery";
import type { Route } from "../lib/route";
import { viewLabel } from "../lib/views";
import { SidebarIcon } from "./icons";
import { PRPane, type PaneSelection } from "./PRPane";
import { RepoSidebar } from "./RepoSidebar";
import { UpdateChip } from "./UpdateChip";
import { Account } from "./Account";

interface Props {
  route: Route;
  /** configured default repository ("" when none) */
  defaultRepo: string;
  /** shown above everything when the URL asked for a PR but no repo is known */
  banner?: string;
  navigate: (r: Route, opts?: { replace?: boolean }) => void;
  theme: ThemePref;
  onTheme: () => void;
  /** breview build version from /api/config */
  version?: string;
}

const THEME_ICON: Record<ThemePref, string> = { system: "◐", light: "☀", dark: "☾" };
const isBool = (v: unknown): v is boolean => typeof v === "boolean";
const NARROW = "(max-width: 899px)";

/** The landing page: a sidebar of cross-repo views and repositories, and the PR list of whatever is selected. */
export function PRBrowser({ route, defaultRepo, banner, navigate, theme, onTheme, version }: Props) {
  const repos = useRepos();
  const counts = useViewCounts();
  const { recent } = useRecentRepos();
  const [filter, setFilter] = useState<PRStateFilter>("open");
  const [groupBy, setGroupBy] = useStoredState<boolean>("breview:group-by-repo", false, isBool);
  const [collapsed, setCollapsed] = useStoredState<boolean>("breview:sidebar-collapsed", false, isBool);
  const [overlay, setOverlay] = useState(false);
  const narrow = useMediaQuery(NARROW);
  const filterRef = useRef<HTMLInputElement>(null);
  const sidebarVisible = narrow ? overlay : !collapsed;

  const landing = route.repo === "" && route.view === null;
  const target = useLandingTarget(landing, defaultRepo, counts["review-requested"]);
  useEffect(() => {
    if (!landing || !target || target.kind === "none") return;
    navigate(target.kind === "repo" ? { repo: target.repo, pr: null, view: null } : { repo: "", pr: null, view: target.view }, { replace: true });
  }, [landing, target, navigate]);

  // what is on screen; while "/" is undecided it stays null (neutral loading state)
  const selection: PaneSelection | null = route.repo
    ? { kind: "repo", repo: route.repo }
    : route.view
      ? { kind: "view", view: route.view }
      : target && target.kind !== "none"
        ? target.kind === "repo"
          ? { kind: "repo", repo: target.repo }
          : { kind: "view", view: target.view }
        : null;
  const selKey = selection ? (selection.kind === "repo" ? `repo:${selection.repo}` : `view:${selection.view}`) : "";

  useEffect(() => {
    document.title = `${selection ? (selection.kind === "repo" ? selection.repo : viewLabel(selection.view)) : "Pull requests"} · breview`;
  }, [selection?.kind, selKey]); // eslint-disable-line react-hooks/exhaustive-deps

  const closeOverlay = useCallback(() => setOverlay(false), []);
  const selectView = useCallback(
    (view: ViewId) => {
      navigate({ repo: "", pr: null, view });
      if (narrow) closeOverlay();
    },
    [navigate, narrow, closeOverlay],
  );
  const selectRepo = useCallback(
    (repo: string) => {
      navigate({ repo, pr: null, view: null });
      if (narrow) closeOverlay();
    },
    [navigate, narrow, closeOverlay],
  );
  const originView = selection?.kind === "view" ? selection.view : null;
  const openPR = useCallback((ref: PRRef) => navigate({ repo: ref.repo, pr: ref.number, view: originView }), [navigate, originView]);

  const toggleSidebar = () => (narrow ? setOverlay((v) => !v) : setCollapsed(!collapsed));

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && narrow && overlay) return setOverlay(false);
      const t = e.target as HTMLElement | null;
      const typing = t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.tagName === "SELECT" || t.isContentEditable);
      if (e.key !== "/" || typing || e.metaKey || e.ctrlKey || e.altKey) return;
      e.preventDefault();
      if (!sidebarVisible) {
        if (narrow) setOverlay(true);
        else setCollapsed(false);
      }
      window.requestAnimationFrame(() => filterRef.current?.focus());
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [narrow, overlay, sidebarVisible, setCollapsed]);

  return (
    <div className="picker">
      <header className="picker-bar">
        <button type="button" className={`btn icon ghost${sidebarVisible ? " on" : ""}`} onClick={toggleSidebar} aria-expanded={sidebarVisible} aria-controls="browse-sidebar" title={sidebarVisible ? "Hide sidebar" : "Show sidebar"} aria-label={sidebarVisible ? "Hide sidebar" : "Show sidebar"}>
          <SidebarIcon />
        </button>
        <img className="logo" src="./bear.svg" alt="breview" title="breview" width={26} height={26} />
        <h1>Pull requests</h1>
        {version && <span className="muted small" title="breview version">{version}</span>}
        <UpdateChip />
        <button type="button" className="btn icon" onClick={onTheme} title={`Theme: ${theme} (click to change)`} aria-label={`Theme: ${theme}. Click to change`}>
          {THEME_ICON[theme]}
        </button>
        <Account />
      </header>
      {banner && <div className="warn-banner" role="alert">{banner}</div>}
      <div className="browser-body">
        {sidebarVisible && (
          <div id="browse-sidebar" className="sidebar-wrap">
            <RepoSidebar
              repos={repos.state}
              onRetryRepos={repos.retry}
              onRefreshRepos={repos.refresh}
              counts={counts}
              view={selection?.kind === "view" ? selection.view : null}
              repo={selection?.kind === "repo" ? selection.repo : ""}
              recent={recent}
              filterRef={filterRef}
              onSelectView={selectView}
              onSelectRepo={selectRepo}
              onOpenPR={openPR}
            />
          </div>
        )}
        {narrow && sidebarVisible && <div className="sb-scrim" onClick={closeOverlay} aria-hidden="true" />}
        <main className="browser-main">
          <div className="browser-inner">
            {selection ? (
              <PRPane key={selKey} selection={selection} filter={filter} onFilter={setFilter} groupBy={groupBy} onGroupBy={setGroupBy} onOpenPR={openPR} onSelectRepo={selectRepo} />
            ) : landing && target === null ? (
              <div className="pr-status" role="status" aria-label="Loading">
                <div className="spinner" aria-hidden="true" />
              </div>
            ) : (
              <div className="pr-status">
                <p className="muted">Pick a view or a repository on the left to list its pull requests.</p>
              </div>
            )}
          </div>
        </main>
      </div>
    </div>
  );
}
