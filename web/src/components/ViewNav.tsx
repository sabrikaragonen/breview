import type { KeyboardEvent, MouseEvent, ReactNode } from "react";
import type { ViewCounts } from "../hooks/usePRSearch";
import { hrefFor } from "../hooks/useRoute";
import { VIEWS } from "../lib/views";
import type { ViewId } from "../types";
import { CountBadge } from "./CountBadge";
import { GlobeIcon, InboxIcon, PenIcon, PeopleIcon } from "./icons";

const ICON: Record<ViewId, ReactNode> = {
  "review-requested": <InboxIcon />,
  authored: <PenIcon />,
  involved: <PeopleIcon />,
  all: <GlobeIcon />,
};

interface Props {
  counts: ViewCounts;
  current: ViewId | null;
  onSelect: (view: ViewId) => void;
  /** ArrowUp on the first item / ArrowDown on the last hand focus to the neighbours in the sidebar */
  onLeaveTop: () => void;
  onLeaveBottom: () => void;
}

/** The cross-repo views ("Review requested", ...). */
export function ViewNav({ counts, current, onSelect, onLeaveTop, onLeaveBottom }: Props) {
  const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp" && e.key !== "Home" && e.key !== "End") return;
    const items = [...e.currentTarget.querySelectorAll<HTMLAnchorElement>("a.nav-item")];
    const i = items.indexOf(document.activeElement as HTMLAnchorElement);
    if (i === -1) return;
    e.preventDefault();
    if (e.key === "ArrowUp" && i === 0) return onLeaveTop();
    if (e.key === "ArrowDown" && i === items.length - 1) return onLeaveBottom();
    items[e.key === "Home" ? 0 : e.key === "End" ? items.length - 1 : i + (e.key === "ArrowDown" ? 1 : -1)]?.focus();
  };
  const click = (e: MouseEvent, view: ViewId) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onSelect(view);
  };
  return (
    <nav className="view-nav" aria-label="Pull request views" onKeyDown={onKeyDown}>
      {VIEWS.map((v, i) => (
        <a
          key={v.id}
          className={`nav-item${current === v.id ? " current" : ""}`}
          href={hrefFor({ repo: "", pr: null, view: v.id })}
          title={v.hint}
          tabIndex={current === null ? (i === 0 ? 0 : -1) : current === v.id ? 0 : -1}
          aria-current={current === v.id ? "page" : undefined}
          onClick={(e) => click(e, v.id)}
        >
          <span className="nav-ico">{ICON[v.id]}</span>
          <span className="nav-label">{v.label}</span>
          <CountBadge count={counts[v.id]} />
        </a>
      ))}
    </nav>
  );
}
