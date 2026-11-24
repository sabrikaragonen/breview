import { memo } from "react";
import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import type { AssetNode as AssetNodeModel } from "../types";
import { middleTruncate, STATUS_ICON, STATUS_LABEL } from "../lib/format";

export interface AssetNodeData extends Record<string, unknown> {
  asset: AssetNodeModel;
  dim: boolean;
  viewed: boolean;
  hiddenCount: number;
  /** inline review threads on this asset's files */
  threads: { open: number; total: number } | undefined;
  onExpand: (id: string) => void;
}
export type AssetFlowNode = Node<AssetNodeData, "asset">;

export interface PipelineGroupData extends Record<string, unknown> {
  label: string;
  changed: number;
  hasError: boolean;
}
export type GroupFlowNode = Node<PipelineGroupData, "pipelineGroup">;

export function visualKind(n: AssetNodeModel): keyof typeof STATUS_LABEL {
  if (n.external) return "external";
  if (n.status !== "unchanged") return n.status;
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

function AssetNodeView({ data, selected }: NodeProps<AssetFlowNode>) {
  const { asset: n, dim, viewed, hiddenCount, threads, onExpand } = data;
  const kind = visualKind(n);
  const { adds, dels } = nodeDelta(n);
  const hints = changeHints(n);
  return (
    <div className={`asset st-${kind}${selected ? " is-selected" : ""}${dim ? " is-dim" : ""}`} title={n.name}>
      <Handle type="target" position={Position.Left} className="rf-handle" isConnectable={false} />
      <div className="asset-row">
        <span className="asset-name">{middleTruncate(n.name, 26)}</span>
        {n.type && <span className="badge-type">{n.type}</span>}
      </div>
      <div className="asset-row asset-meta">
        <span className={`tag tag-${kind}`}>
          {STATUS_ICON[kind] && <span aria-hidden="true">{STATUS_ICON[kind]} </span>}
          {STATUS_LABEL[kind]}
        </span>
        {n.status === "modified" && (adds > 0 || dels > 0) && (
          <span className="delta">
            <span className="plus">+{adds}</span> <span className="minus">−{dels}</span>
          </span>
        )}
        {hints.length > 0 && <span className="hints">{hints.slice(0, 3).join(" · ")}</span>}
        {viewed && (
          <span className="viewed-mark" title="Viewed" aria-label="Viewed">
            ✓
          </span>
        )}
      </div>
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
      {threads && threads.total > 0 && (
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
      )}
      <Handle type="source" position={Position.Right} className="rf-handle" isConnectable={false} />
    </div>
  );
}
export const AssetNodeCard = memo(AssetNodeView);

function GroupView({ data }: NodeProps<GroupFlowNode>) {
  return (
    <div className="pgroup">
      <div className="pgroup-label">
        <span className="pgroup-name">{data.label}</span>
        {data.changed > 0 && <span className="pgroup-count">{data.changed} changed</span>}
        {data.hasError && <span className="pgroup-warn" title="Parse errors in this pipeline">⚠ parse error</span>}
      </div>
    </div>
  );
}
export const PipelineGroup = memo(GroupView);
