import { useCallback, useEffect, useImperativeHandle, useRef, useState, type KeyboardEvent, type Ref } from "react";
import { stepSelectable, visibleRange, type RepoRowItem } from "../lib/repos";
import { RepoRow, ROW_HEIGHT } from "./RepoRow";

export interface RepoListHandle {
  /** moves focus to the current (or first) repository row */
  focusActive: () => void;
}

interface Props {
  rows: readonly RepoRowItem[];
  /** nameWithOwner of the repository being viewed, or "" */
  selected: string;
  pinned: ReadonlySet<string>;
  onSelect: (repo: string) => void;
  onTogglePin: (repo: string) => void;
  /** ArrowUp on the first row */
  onLeaveTop: () => void;
  handleRef: Ref<RepoListHandle>;
}

/**
 * Windowed list: only the rows in (or next to) the viewport exist in the DOM, so 1000+ repositories stay cheap.
 * The active row is always rendered and is the list's single Tab stop (roving tabindex).
 */
export function RepoList({ rows, selected, pinned, onSelect, onTogglePin, onLeaveTop, handleRef }: Props) {
  const scroller = useRef<HTMLDivElement>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [viewport, setViewport] = useState(420);
  const [activeKey, setActiveKey] = useState<string | null>(null);
  const focusAfterRender = useRef(false);

  const selectedIdx = rows.findIndex((r) => r.kind === "repo" && r.id === selected);
  const firstIdx = rows.findIndex((r) => r.kind === "repo");
  const lastIdx = rows.findLastIndex((r) => r.kind === "repo");
  const keyedIdx = activeKey === null ? -1 : rows.findIndex((r) => r.id === activeKey);
  const activeIdx = keyedIdx >= 0 ? keyedIdx : selectedIdx >= 0 ? selectedIdx : firstIdx;

  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const measure = () => setViewport(el.clientHeight);
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const ensureVisible = useCallback((idx: number, rowsNow: readonly RepoRowItem[]) => {
    const el = scroller.current;
    if (!el || idx < 0) return;
    const top = (rowsNow[idx - 1]?.kind === "header" ? idx - 1 : idx) * ROW_HEIGHT; // keep the group header with its first row
    const bottom = (idx + 1) * ROW_HEIGHT;
    if (top < el.scrollTop) el.scrollTop = top;
    else if (bottom > el.scrollTop + el.clientHeight) el.scrollTop = bottom - el.clientHeight;
    setScrollTop(el.scrollTop);
  }, []);

  // reveal the viewed repository when it changes (including from the URL)
  useEffect(() => {
    if (selectedIdx >= 0) ensureVisible(selectedIdx, rows);
    // only when the selection changes, not on every keystroke in the filter
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected]);

  const focusRow = useCallback(() => scroller.current?.querySelector<HTMLElement>("a.repo-main[tabindex='0']")?.focus(), []);
  useImperativeHandle(handleRef, () => ({ focusActive: () => { ensureVisible(activeIdx, rows); focusRow(); } }), [activeIdx, rows, ensureVisible, focusRow]);
  useEffect(() => {
    if (!focusAfterRender.current) return;
    focusAfterRender.current = false;
    focusRow();
  });

  const select = useCallback(
    (repo: string) => {
      setActiveKey(repo);
      onSelect(repo);
    },
    [onSelect],
  );

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const rowEl = (e.target as HTMLElement).closest<HTMLElement>("[data-row-idx]");
    if (!rowEl) return;
    const cur = Number(rowEl.dataset.rowIdx);
    let next = -1;
    if (e.key === "ArrowDown") next = stepSelectable(rows, cur, 1);
    else if (e.key === "ArrowUp") {
      next = stepSelectable(rows, cur, -1);
      if (next === -1) {
        e.preventDefault();
        return onLeaveTop();
      }
    } else if (e.key === "Home") next = firstIdx;
    else if (e.key === "End") next = lastIdx;
    else if (e.key === "PageDown" || e.key === "PageUp") {
      const dir = e.key === "PageDown" ? 1 : -1;
      next = cur;
      for (let n = 0; n < Math.max(1, Math.floor(viewport / ROW_HEIGHT) - 1); n++) {
        const s = stepSelectable(rows, next, dir);
        if (s === -1) break;
        next = s;
      }
    } else if (e.key === "p" && !e.metaKey && !e.ctrlKey && !e.altKey) {
      const r = rows[cur];
      if (r?.kind === "repo" && r.repo.openPRs >= 0) {
        e.preventDefault();
        onTogglePin(r.repo.nameWithOwner);
      }
      return;
    } else return;
    e.preventDefault();
    const target = rows[next];
    if (!target) return;
    setActiveKey(target.id);
    ensureVisible(next, rows);
    focusAfterRender.current = true;
  };

  const [start, end] = visibleRange(scrollTop, viewport, ROW_HEIGHT, rows.length);
  const indices: number[] = [];
  for (let i = start; i < end; i++) indices.push(i);
  if (activeIdx >= 0 && (activeIdx < start || activeIdx >= end)) indices.push(activeIdx);

  return (
    <div ref={scroller} className="repo-scroll" role="group" aria-label="Repositories" onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)} onKeyDown={onKeyDown}>
      <div className="repo-sizer" style={{ height: rows.length * ROW_HEIGHT }}>
        {indices.map((i) => {
          const row = rows[i];
          if (!row) return null;
          if (row.kind === "header") {
            return (
              <div key={row.id} className="repo-group-head" style={{ transform: `translateY(${i * ROW_HEIGHT}px)` }}>
                <span>{row.label}</span>
                <span className="badge zero">{row.count}</span>
              </div>
            );
          }
          return (
            <RepoRow
              key={row.id}
              repo={row.repo}
              index={i}
              current={row.repo.nameWithOwner === selected}
              tabbable={i === activeIdx}
              pinned={pinned.has(row.repo.nameWithOwner)}
              onSelect={select}
              onTogglePin={onTogglePin}
            />
          );
        })}
      </div>
    </div>
  );
}
