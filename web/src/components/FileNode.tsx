import { memo } from "react";
import type { Node, NodeProps } from "@xyflow/react";
import type { ChangedFile } from "../lib/files";
import { baseName, parentDir } from "../lib/files";
import { middleTruncate, STATUS_ICON, STATUS_LABEL } from "../lib/format";
import type { LaidSection } from "../lib/fileLayout";
import { ThreadBadge } from "./AssetNode";
import { PendingBadge } from "./PendingBadge";
import { ChevronIcon, FileIcon } from "./icons";
import { UpdatedBadge } from "./UpdatedMarker";

export interface FileNodeData extends Record<string, unknown> {
  file: ChangedFile;
  viewed: boolean;
  /** viewed before, changed since */
  updated?: boolean;
  /** shown for context only (outside the active filter) */
  dim?: boolean;
  threads: { open: number; total: number } | undefined;
  /** keyboard focus reached the card: bring it into view */
  onKeyboardFocus: (id: string) => void;
}
export type FileFlowNode = Node<FileNodeData, "file">;

export interface MoreNodeData extends Record<string, unknown> {
  expandKey: string;
  count: number;
  onToggleKey: (key: string, expanded: boolean) => void;
}
export type MoreFlowNode = Node<MoreNodeData, "fileMore">;

export interface LaneNodeData extends Record<string, unknown> {
  collapsed: boolean;
  total: number;
  sections: LaidSection[];
  onToggleLane: () => void;
  onToggleKey: (key: string, expanded: boolean) => void;
}
export type LaneFlowNode = Node<LaneNodeData, "lane">;

/** Same colour semantics as assets; a rename reads as a modification. */
export const fileKind = (c: ChangedFile): "added" | "removed" | "modified" => (c.file.status === "renamed" ? "modified" : c.file.status);

function FileView({ data, selected }: NodeProps<FileFlowNode>) {
  const { file: c, viewed, updated, dim, threads, onKeyboardFocus } = data;
  const kind = fileKind(c);
  const dir = parentDir(c.path);
  const f = c.file;
  const label = f.status === "renamed" ? "Renamed" : STATUS_LABEL[kind];
  return (
    <button
      type="button"
      className={`fcard nokey st-${kind}${selected ? " is-selected" : ""}${updated ? " is-updated" : ""}${dim ? " is-dim" : ""}`}
      title={f.oldPath && f.oldPath !== f.path ? `${f.oldPath} → ${f.path}` : c.path}
      aria-label={`${c.path}, ${label}${updated ? ", updated since viewed" : viewed ? ", viewed" : ""}`}
      aria-pressed={selected}
      // clicking must not focus (and so browser-scroll) a card that is partly outside the canvas; keyboard focus is unaffected
      onMouseDown={(e) => e.preventDefault()}
      onFocus={(e) => {
        if (e.currentTarget.matches(":focus-visible")) onKeyboardFocus(c.id);
      }}
    >
      <span className="fcard-row">
        <span className="fcard-icon"><FileIcon /></span>
        <span className="fcard-name">{baseName(c.path)}</span>
        {updated && <UpdatedBadge />}
        {viewed && (
          <span className="viewed-mark" title="Viewed" aria-label="Viewed">
            ✓
          </span>
        )}
      </span>
      <span className="fcard-dir">{dir ? middleTruncate(dir, 34) : "repository root"}</span>
      <span className="fcard-row fcard-meta">
        <span className={`tag tag-${kind}`}>
          {STATUS_ICON[kind] && <span aria-hidden="true">{STATUS_ICON[kind]} </span>}
          {label}
        </span>
        {f.binary ? (
          <span className="hints">binary</span>
        ) : (
          <span className="delta">
            <span className="plus">+{f.additions}</span> <span className="minus">−{f.deletions}</span>
          </span>
        )}
      </span>
      <ThreadBadge threads={threads} />
      <PendingBadge id={c.id} />
    </button>
  );
}
export const FileCard = memo(FileView);

function MoreView({ data }: NodeProps<MoreFlowNode>) {
  return (
    <button
      type="button"
      className="fcard fmore nokey nodrag nopan"
      aria-label={`Show ${data.count} more files`}
      onMouseDown={(e) => e.preventDefault()}
      onClick={(e) => {
        e.stopPropagation();
        data.onToggleKey(data.expandKey, true);
      }}
    >
      <span className="fmore-n">+{data.count} more</span>
      <span className="muted small">Show all</span>
    </button>
  );
}
export const FileMoreCard = memo(MoreView);

function LaneView({ data }: NodeProps<LaneFlowNode>) {
  return (
    <div className={`lane${data.collapsed ? " is-collapsed" : ""}`}>
      <button
        type="button"
        className="lane-head nokey nodrag nopan"
        aria-expanded={!data.collapsed}
        onMouseDown={(e) => e.preventDefault()}
        onClick={(e) => {
          e.stopPropagation();
          data.onToggleLane();
        }}
      >
        <ChevronIcon open={!data.collapsed} />
        <span className="lane-title">Other changed files</span>
        <span className="count">{data.total}</span>
        <span className="muted small lane-sub">not part of an asset or a pipeline directory</span>
      </button>
      {data.sections.map((s) => (
        <div key={s.key} className="lane-section" style={{ left: s.x, top: s.y, width: s.width }}>
          <span className="lane-dir mono">{s.label}{s.root ? "" : "/"}</span>
          <span className="count">{s.count}</span>
          {s.count > 12 && s.expanded && (
            <button type="button" className="link small nokey nodrag nopan" onMouseDown={(e) => e.preventDefault()} onClick={(e) => { e.stopPropagation(); data.onToggleKey(`lane:${s.key}`, false); }}>
              Show fewer
            </button>
          )}
        </div>
      ))}
    </div>
  );
}
export const LaneNode = memo(LaneView);
