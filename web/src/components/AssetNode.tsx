import { memo } from "react";
import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import type { AssetNode as AssetNodeModel } from "../types";
import { middleTruncate, STATUS_ICON, STATUS_LABEL } from "../lib/format";
import type { ChangedFile } from "../lib/files";
import type { PipelineIssueInfo } from "../lib/validation";
import { FileIcon } from "./icons";
import { PendingBadge } from "./PendingBadge";
import { causeHint, renderedBadge } from "../lib/rendered";
import { PipelineValidationChip } from "./PipelineValidationChip";
import { ValidationBadge } from "./ValidationBadge";
import { UpdatedBadge } from "./UpdatedMarker";
import { CardColumns, type CardColsData } from "./CardColumns";
import { impactLabel } from "../lib/columns";

export interface AssetNodeData extends Record<string, unknown> {
  asset: AssetNodeModel;
  dim: boolean;
  viewed: boolean;
  /** viewed before, changed since */
  updated?: boolean;
  hiddenCount: number;
  /** inline review threads on this asset's files */
  threads: { open: number; total: number } | undefined;
  onExpand: (id: string) => void;
  /** column-level review: absent when the review has no column data */
  cols?: CardColsData;
}
export type AssetFlowNode = Node<AssetNodeData, "asset">;

export interface PipelineGroupData extends Record<string, unknown> {
  label: string;
  changed: number;
  hasError: boolean;
  /** the pipeline's changed pipeline.yml, shown as a chip in the header */
  definition?: { file: ChangedFile; viewed: boolean; updated?: boolean; selected: boolean; threads: { open: number; total: number } | undefined };
  onSelectFile?: (id: string) => void;
  /** the pipeline has no asset on the canvas */
  orphan?: boolean;
  /** header of the "Files in this pipeline" row, and its expand/collapse */
  row?: { x: number; y: number; width: number; total: number; hidden: number; expanded: boolean } | null;
  onToggleKey?: (key: string, expanded: boolean) => void;
  pipelineId?: string;
  /** pipeline-level validation issues, or a validation that could not run */
  validation?: PipelineIssueInfo;
  onOpenValidation?: () => void;
}
export type GroupFlowNode = Node<PipelineGroupData, "pipelineGroup">;

export function visualKind(n: AssetNodeModel): keyof typeof STATUS_LABEL {
  if (n.external) return "external";
  if (n.status !== "unchanged") return n.status;
  if (n.renderedOnly) return "rendered";
  return n.impacted ? "impacted" : "unchanged";
}

/** Counts for the card: the query/code section when the backend split the file, else the whole file diff. */
export function nodeDelta(n: AssetNodeModel): { adds: number; dels: number } {
  let adds = 0;
  let dels = 0;
  for (const f of n.files) {
    if (f.sections && f.sections.length > 0) {
      const code = f.sections.find((s) => s.kind === "code");
      adds += code?.additions ?? 0;
      dels += code?.deletions ?? 0;
    } else {
      adds += f.additions;
      dels += f.deletions;
    }
  }
  return { adds, dels };
}

export function changeHints(n: AssetNodeModel): string[] {
  const hints: string[] = [];
  const c = n.changes;
  if (c) {
    const cols = c.columns.added.length + c.columns.removed.length + c.columns.modified.length;
    if (cols) hints.push(`${cols} col${cols > 1 ? "s" : ""}`);
    const checks = c.customChecks.added.length + c.customChecks.removed.length + c.customChecks.modified.length;
    if (checks) hints.push("checks");
    if (c.upstreams.added.length + c.upstreams.removed.length) hints.push("deps");
    if (c.fields.length) hints.push(c.fields.length > 1 ? `${c.fields.length} fields` : "meta");
  }
  // the definition section proves metadata changed even when the structured summary found nothing to name
  if (hints.length === 0 && n.files.some((f) => f.sections?.some((s) => s.kind === "definition"))) hints.push("meta");
  return hints;
}

/** The speech-bubble badge on the corner of a card: unresolved inline threads, or the resolved total in muted style. */
export function ThreadBadge({ threads }: { threads: { open: number; total: number } | undefined }) {
  if (!threads || threads.total === 0) return null;
  return (
    <span
      className={`cbadge${threads.open === 0 ? " all-resolved" : ""}`}
      title={threads.open === 0 ? `${threads.total} review thread${threads.total > 1 ? "s" : ""}, all resolved` : `${threads.open} unresolved review thread${threads.open > 1 ? "s" : ""}`}
      aria-label={threads.open === 0 ? `${threads.total} resolved review threads` : `${threads.open} unresolved review threads`}
    >
      <svg viewBox="0 0 16 16" width="11" height="11" aria-hidden="true" fill="currentColor">
        <path d="M1.75 1h12.5c.966 0 1.75.784 1.75 1.75v7.5A1.75 1.75 0 0 1 14.25 12H8.06l-2.573 2.573A1.458 1.458 0 0 1 3 13.543V12H1.75A1.75 1.75 0 0 1 0 10.25v-7.5C0 1.784.784 1 1.75 1Z" />
      </svg>
      {threads.open === 0 ? threads.total : threads.open}
    </span>
  );
}

function AssetNodeView({ data, selected }: NodeProps<AssetFlowNode>) {
  const { asset: n, dim, viewed, updated, hiddenCount, threads, onExpand, cols } = data;
  const kind = visualKind(n);
  const { adds, dels } = nodeDelta(n);
  const hints = changeHints(n);
  const badge = renderedBadge(n, { adds, dels });
  const cause = kind === "rendered" ? causeHint(n) : null;
  if (cause) hints.unshift(cause);
  const expanded = Boolean(cols?.expanded && n.columns && n.columns.length > 0);
  const showImpact = n.impacted && n.status === "unchanged" && n.impactLevel;
  const head = (
    <>
      <div className="asset-row">
        <span className="asset-name">{middleTruncate(n.name, 26)}</span>
        {n.type && <span className="badge-type">{n.type}</span>}
        {cols && n.columns && n.columns.length > 0 && (
          <button
            type="button"
            className={`col-chevron nodrag nopan${expanded ? " open" : ""}`}
            aria-label={`${expanded ? "Hide" : "Show"} columns of ${n.name}`}
            aria-expanded={expanded}
            title={`${expanded ? "Hide" : "Show"} ${n.columns.length} columns`}
            onClick={(e) => {
              e.stopPropagation();
              cols.onToggle(n.id);
            }}
          >
            <svg viewBox="0 0 10 10" width="9" height="9" aria-hidden="true"><path d="M2 3.5 5 6.5 8 3.5" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" /></svg>
          </button>
        )}
      </div>
      <div className="asset-row asset-meta">
        <span className={`tag tag-${kind}`}>
          {STATUS_ICON[kind] && <span aria-hidden="true">{STATUS_ICON[kind]} </span>}
          {STATUS_LABEL[kind]}
        </span>
        {cols?.breakingNode && (
          <span className="tag tag-breaking" title="Part of a breaking column change: a column was removed, renamed or retyped upstream and this asset uses it">
            breaking
          </span>
        )}
        {n.status === "modified" && (adds > 0 || dels > 0) && (
          <span className="delta">
            <span className="plus">+{adds}</span> <span className="minus">−{dels}</span>
          </span>
        )}
        {badge && (
          <span className={`tag tag-rendered-mini${badge.tone === "error" ? " is-error" : ""}`} title={badge.title}>
            {badge.text}
          </span>
        )}
        {showImpact && n.impactLevel && (
          <span className={`impact-level il-${n.impactLevel}`} title={`Column-level impact: ${impactLabel(n.impactLevel)}`}>
            {n.impactLevel === "column" ? "column use" : n.impactLevel === "none-detected" ? "no column use" : "column use ?"}
          </span>
        )}
        {hints.length > 0 && <span className="hints">{hints.slice(0, 3).join(" · ")}</span>}
        {updated && <UpdatedBadge />}
        {viewed && (
          <span className="viewed-mark" title="Viewed" aria-label="Viewed">
            ✓
          </span>
        )}
      </div>
    </>
  );
  return (
    <div className={`asset st-${kind}${selected ? " is-selected" : ""}${dim ? " is-dim" : ""}${updated ? " is-updated" : ""}${expanded ? " has-cols" : ""}`} title={n.name}>
      <Handle type="target" position={Position.Left} className="rf-handle" isConnectable={false} />
      {expanded && cols ? <div className="asset-head">{head}</div> : head}
      {expanded && cols && <CardColumns node={n} d={cols} />}
      {hiddenCount > 0 && (
        <button
          type="button"
          className="expand nodrag nopan"
          title={`Show ${hiddenCount} hidden neighbour${hiddenCount > 1 ? "s" : ""}`}
          aria-label={`Show ${hiddenCount} hidden neighbours of ${n.name}`}
          onClick={(e) => {
            e.stopPropagation();
            onExpand(n.id);
          }}
        >
          +{hiddenCount}
        </button>
      )}
      <ThreadBadge threads={threads} />
      <PendingBadge id={n.id} />
      <ValidationBadge issues={n.issues} />
      <Handle type="source" position={Position.Right} className="rf-handle" isConnectable={false} />
    </div>
  );
}
export const AssetNodeCard = memo(AssetNodeView);

function GroupView({ data }: NodeProps<GroupFlowNode>) {
  const def = data.definition;
  const dk = def ? (def.file.file.status === "renamed" ? "modified" : def.file.file.status) : "modified";
  return (
    <div className="pgroup">
      <div className="pgroup-label">
        <span className="pgroup-name">{data.label}</span>
        {data.changed > 0 && <span className="pgroup-count">{data.changed} changed</span>}
        {data.orphan && <span className="pgroup-note">no asset changes</span>}
        {data.hasError && <span className="pgroup-warn" title="Parse errors in this pipeline">⚠ parse error</span>}
        {data.validation && <PipelineValidationChip info={data.validation} onOpen={data.onOpenValidation} />}
        {def && (
          <button
            type="button"
            className={`defchip nokey nodrag nopan st-${dk}${def.selected ? " is-selected" : ""}`}
            title={`${def.file.path}: ${STATUS_LABEL[dk]}`}
            aria-label={`${def.file.path}, ${STATUS_LABEL[dk]}`}
            aria-pressed={def.selected}
            onMouseDown={(e) => e.preventDefault()}
            onClick={(e) => {
              e.stopPropagation();
              data.onSelectFile?.(def.file.id);
            }}
          >
            <FileIcon />
            <span className="defchip-name">{def.file.path.split("/").pop()}</span>
            <span className={`tag tag-${dk}`}>{STATUS_ICON[dk]}</span>
            <span className="delta">
              <span className="plus">+{def.file.file.additions}</span> <span className="minus">−{def.file.file.deletions}</span>
            </span>
            {def.updated && <UpdatedBadge />}
            {def.viewed && <span className="viewed-mark" title="Viewed" aria-label="Viewed">✓</span>}
            <ThreadBadge threads={def.threads} />
            <PendingBadge id={def.file.id} />
          </button>
        )}
      </div>
      {data.row && (
        <div className="pgroup-row" style={{ left: data.row.x, top: data.row.y, width: data.row.width }}>
          <span>Files in this pipeline</span>
          <span className="count">{data.row.total}</span>
          {data.row.total > 12 && data.row.expanded && data.pipelineId && (
            <button type="button" className="link small nokey nodrag nopan" onMouseDown={(e) => e.preventDefault()} onClick={(e) => { e.stopPropagation(); data.onToggleKey?.(`pipe:${data.pipelineId}`, false); }}>
              Show fewer
            </button>
          )}
        </div>
      )}
    </div>
  );
}
export const PipelineGroup = memo(GroupView);
