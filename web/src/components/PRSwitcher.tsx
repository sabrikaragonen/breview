import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import type { PRRef, PRStateFilter, ViewId } from "../types";
import { useDebounced } from "../hooks/useDebounced";
import { usePRs } from "../hooks/usePRs";
import { usePRSearch } from "../hooks/usePRSearch";
import { hrefFor } from "../hooks/useRoute";
import { parsePRRef } from "../lib/prref";
import type { Route } from "../lib/route";
import { viewLabel } from "../lib/views";
import { PRList } from "./PRList";
import { PRStatus, StateSegmented } from "./PRStatus";

interface Props {
  repo: string;
  currentNumber: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** `origin` is the cross-repo view the PR was picked from (so back returns to it); absent for the PR's own repo */
  onOpenPR: (ref: PRRef, origin?: ViewId) => void;
  onAll: () => void;
  /** the list the user came from: a cross-repo view or this PR's repository */
  allRoute: Route;
}

type Scope = "repo" | ViewId;
const SCOPES: { id: Scope; label: string }[] = [
  { id: "repo", label: "This repo" },
  { id: "review-requested", label: "Review requested" },
  { id: "all", label: "All open" },
];

/** Quick-switch popover: the PR list of the current repo, anchored to the top-bar identity button. */
export function PRSwitcher({ repo, currentNumber, open, onOpenChange, onOpenPR, onAll, allRoute }: Props) {
  const root = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (root.current && !root.current.contains(e.target as Node)) onOpenChange(false);
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [open, onOpenChange]);

  // give focus back to the trigger when the popover closes while focus is inside it
  const wasOpen = useRef(open);
  useEffect(() => {
    if (wasOpen.current && !open && (!document.activeElement || document.activeElement === document.body || root.current?.contains(document.activeElement))) button.current?.focus();
    wasOpen.current = open;
  }, [open]);

  return (
    <div className="switcher" ref={root}>
      <button
        ref={button}
        type="button"
        className={`btn switch-btn mono small${open ? " on" : ""}`}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-keyshortcuts="o"
        title="Switch pull request (o)"
        onClick={() => onOpenChange(!open)}
      >
        <span>{repo}#{currentNumber}</span>
        <span className="chev" aria-hidden="true">▾</span>
      </button>
      {open && <SwitcherPopover repo={repo} currentNumber={currentNumber} onOpenPR={onOpenPR} onAll={onAll} allRoute={allRoute} />}
    </div>
  );
}

function SwitcherPopover({ repo, currentNumber, onOpenPR, onAll, allRoute }: Omit<Props, "open" | "onOpenChange">) {
  const [scope, setScope] = useState<Scope>("repo");
  const [filter, setFilter] = useState<PRStateFilter>("open");
  const [search, setSearch] = useState("");
  const q = useDebounced(search, 300);
  const cross = scope !== "repo";
  const single = usePRs(cross ? "" : repo, filter, q);
  const multi = usePRSearch(cross ? { scope, state: filter, q, limit: 50 } : null);
  const { state, retry } = cross ? multi : single;
  const where = cross ? `for ${SCOPES.find((x) => x.id === scope)?.label ?? ""}` : `in ${repo}`;
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLUListElement>(null);
  useEffect(() => inputRef.current?.focus(), []);

  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      listRef.current?.querySelector<HTMLAnchorElement>("a.pr-row")?.focus();
    } else if (e.key === "Enter") {
      const ref = parsePRRef(search);
      if (ref) onOpenPR(ref, cross ? scope : undefined);
      else listRef.current?.querySelector<HTMLAnchorElement>("a.pr-row")?.click();
    }
  };

  const prs = state.phase === "ready" || state.phase === "loading" ? state.prs : [];
  return (
    <div className="switcher-pop" role="dialog" aria-label="Switch pull request">
      <div className="switcher-scope">
        <div className="segmented small" role="group" aria-label="Which pull requests">
          {SCOPES.map((x) => (
            <button key={x.id} type="button" className={scope === x.id ? "on" : ""} aria-pressed={scope === x.id} onClick={() => setScope(x.id)}>
              {x.label}
            </button>
          ))}
        </div>
      </div>
      <div className="switcher-head">
        <input ref={inputRef} className="input grow" type="search" value={search} onChange={(e) => setSearch(e.target.value)} onKeyDown={onKey} placeholder={cross ? "Search all repositories…" : `Search ${repo}…`} aria-label="Search pull requests" spellCheck={false} />
        <StateSegmented value={filter} onChange={setFilter} small />
      </div>
      <div className={`switcher-list${state.phase === "loading" && prs.length > 0 ? " busy" : ""}`}>
        <PRStatus state={state} where={where} filter={filter} q={q} onRetry={retry} />
        {prs.length > 0 && (
          <PRList prs={prs} repo={repo} current={{ repo, number: currentNumber }} compact showRepo={cross} onOpen={(ref) => onOpenPR(ref, cross ? scope : undefined)} listRef={listRef} onLeaveTop={() => inputRef.current?.focus()} />
        )}
      </div>
      <div className="switcher-foot">
        <a
          className="link"
          href={hrefFor(allRoute)}
          onClick={(e) => {
            if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) return;
            e.preventDefault();
            onAll();
          }}
        >
          {allRoute.view ? `Back to ${viewLabel(allRoute.view)}` : "All pull requests"} →
        </a>
        <span className="muted small">↑↓ move · Enter open · Esc close</span>
      </div>
    </div>
  );
}
