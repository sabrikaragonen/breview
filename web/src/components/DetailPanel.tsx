import { useState } from "react";
import type { AssetNode, Pipeline, Thread } from "../types";
import { STATUS_LABEL } from "../lib/format";
import { ChangeSummary } from "./ChangeSummary";
import { DiffView, FormatToggle, SplitToggle, hasSections, useDiffFormat, useSplitSections } from "./DiffView";
import { FileViewer } from "./FileViewer";
import { visualKind } from "./AssetNode";
import { ThreadList } from "./ThreadCard";
import { RenderedDiff, RenderedOnlyNote, ViewToggle, useDiffView } from "./RenderedDiff";
import { hasRenderedView } from "../lib/rendered";
import { ValidationSection } from "./ValidationSection";
import type { ValidationIssue } from "../types/validation";
import { InterdiffView, SinceToggle } from "./InterdiffView";
import { UpdatedNote } from "./UpdatedMarker";
import type { ViewedEntry } from "../types/since";

interface Props {
  node: AssetNode;
  pipeline: Pipeline | undefined;
  byId: ReadonlyMap<string, AssetNode>;
  upstream: string[];
  downstream: string[];
  changedAncestors: string[];
  /** inline review threads on this asset's files, unresolved first */
  threads: Thread[];
  /** `bruin validate` issues of this asset, new first */
  issues?: ValidationIssue[];
  viewed: boolean;
  /** the stored viewed entry when the item changed after it was viewed; null otherwise */
  updated?: ViewedEntry | null;
  /** current head commit of the review */
  headSha?: string;
  onToggleViewed: () => void;
  onSelect: (id: string) => void;
  onClose: () => void;
  onToggleWide: () => void;
  /** ids of the file cards that exist, to link the files that explain a rendered-only change */
  fileIds?: { has(id: string): boolean };
}

function NodeList({ ids, byId, onSelect }: { ids: string[]; byId: ReadonlyMap<string, AssetNode>; onSelect: (id: string) => void }) {
  if (!ids.length) return <p className="muted small">None</p>;
  return (
    <ul className="nodelist">
      {ids.map((id) => {
        const n = byId.get(id);
        const kind = n ? visualKind(n) : "unchanged";
        return (
          <li key={id}>
            <button type="button" className="link mono" onClick={() => onSelect(id)}>{n?.name ?? id}</button>
            <span className={`tag tag-${kind}`}>{STATUS_LABEL[kind]}</span>
          </li>
        );
      })}
    </ul>
  );
}

export function DetailPanel(p: Props) {
  const { node: n } = p;
  const [format, setFormat] = useDiffFormat();
  const [split, setSplit] = useSplitSections();
  const [copied, setCopied] = useState(false);
  const [diffView, setDiffView] = useDiffView();
  const [since, setSince] = useState(true);
  const kind = visualKind(n);

  const copy = () => {
    if (!n.path) return;
    navigator.clipboard
      .writeText(n.path)
      .then(() => {
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1200);
      })
      .catch(() => undefined);
  };

  const hasDiff = n.files.length > 0;
  const fileSide = n.status === "removed" ? "base" : "head";
  const hasRendered = hasRenderedView(n.rendered);
  const showRendered = hasRendered && diffView === "rendered";

  return (
    <div className="detail">
      <div className="detail-head">
        <div className="dh-top">
          <h2 className={`mono dh-name${n.status === "removed" ? " strike" : ""}`}>{n.name}</h2>
          <span className="dh-actions">
            <button type="button" className="btn icon" onClick={p.onToggleWide} aria-label="Toggle wide panel" title="Toggle wide panel">⇔</button>
            <button type="button" className="btn icon" onClick={p.onClose} aria-label="Close panel (Esc)" title="Close (Esc)">✕</button>
          </span>
        </div>
        <div className="dh-meta">
          <span className={`tag tag-${kind}`}>{STATUS_LABEL[kind]}</span>
          {n.type && <span className="badge-type">{n.type}</span>}
          {p.pipeline && <span className="muted small">pipeline <b>{p.pipeline.name}</b></span>}
          {n.external && <span className="muted small">not defined in this repo</span>}
        </div>
        {n.path && (
          <div className="dh-path">
            <span className="mono small path" title={n.path}>{n.path}</span>
            <button type="button" className="link small" onClick={copy}>{copied ? "Copied" : "Copy"}</button>
          </div>
        )}
        {!n.external && (
          <label className="viewed-check">
            <input type="checkbox" checked={p.viewed} onChange={p.onToggleViewed} /> Mark as viewed
          </label>
        )}
        {p.updated && <UpdatedNote entry={p.updated} />}
      </div>

      <div className="detail-body">
        {p.pipeline?.parseErrors && (
          <div className="warn" role="alert">
            <b>⚠ Parse error in pipeline {p.pipeline.name}</b>
            {p.pipeline.parseErrors.base && <div className="mono small">base: {p.pipeline.parseErrors.base}</div>}
            {p.pipeline.parseErrors.head && <div className="mono small">head: {p.pipeline.parseErrors.head}</div>}
          </div>
        )}

        {n.renderedOnly && <RenderedOnlyNote node={n} fileIds={p.fileIds} onSelect={p.onSelect} />}

        <ChangeSummary node={n} onSelect={p.onSelect} knownIds={new Set(p.byId.keys())} />

        <ValidationSection issues={p.issues ?? []} />

        {p.threads.length > 0 && (
          <div>
            <div className="sec-head">
              <h4>Comments <span className="count">{p.threads.length}</span></h4>
              {p.threads.some((t) => t.isResolved) && <span className="muted small">{p.threads.filter((t) => t.isResolved).length} resolved</span>}
            </div>
            <ThreadList threads={p.threads} showPath={new Set(p.threads.map((t) => t.path)).size > 1} />
          </div>
        )}

        {hasDiff ? (
          <div>
            <div className="sec-head">
              <h4>File changes</h4>
              <span className="sec-tools">
                {hasRendered && <ViewToggle view={diffView} onChange={setDiffView} />}
                {!showRendered && p.updated && p.headSha && <SinceToggle since={since} onChange={setSince} />}
                {!showRendered && n.files.some(hasSections) && <SplitToggle split={split} onChange={setSplit} />}
                <FormatToggle format={format} onChange={setFormat} />
              </span>
            </div>
            {n.rendered?.status === "skipped" && <p className="muted small rendered-same">No rendered view: {n.rendered.note ?? "not a SQL asset"}.</p>}
            {showRendered ? (
              <RenderedDiff node={n} format={format} />
            ) : p.updated && p.headSha && since ? (
              <InterdiffView files={n.files} from={p.updated.headSha} to={p.headSha} format={format} split={split} />
            ) : (
              <DiffView files={n.files} format={format} split={split} />
            )}
          </div>
        ) : n.renderedOnly && n.rendered ? (
          <div>
            <div className="sec-head">
              <h4>Rendered query</h4>
              <span className="sec-tools">
                <FormatToggle format={format} onChange={setFormat} />
              </span>
            </div>
            <RenderedDiff node={n} format={format} />
          </div>
        ) : (
          <div className="why">
            {n.external ? (
              <p>This is an external upstream: referenced by assets in the repo but not defined here.</p>
            ) : n.impacted ? (
              <>
                <p>Not changed itself, but shown because it is downstream of a changed asset.</p>
                <h4>Downstream of</h4>
                <NodeList ids={p.changedAncestors} byId={p.byId} onSelect={p.onSelect} />
              </>
            ) : n.status === "unchanged" ? (
              <p>Unchanged. Shown for context as a neighbour of a changed asset.</p>
            ) : (
              <p className="muted">No file diff available for this asset.</p>
            )}
            {n.path && !n.external && <FileViewer path={n.path} side={fileSide} />}
          </div>
        )}

        <div className="two-col">
          <div>
            <h4>Upstream <span className="count">{p.upstream.length}</span></h4>
            <NodeList ids={p.upstream} byId={p.byId} onSelect={p.onSelect} />
          </div>
          <div>
            <h4>Downstream <span className="count">{p.downstream.length}</span></h4>
            <NodeList ids={p.downstream} byId={p.byId} onSelect={p.onSelect} />
          </div>
        </div>
      </div>
    </div>
  );
}
