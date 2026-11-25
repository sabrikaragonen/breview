import { useEffect, useState } from "react";
import type { Thread } from "../types";
import { baseName, fileLabel, githubFileUrl, type ChangedFile } from "../lib/files";
import { STATUS_LABEL } from "../lib/format";
import { DiffView, FormatToggle, useDiffFormat } from "./DiffView";
import { fileKind } from "./FileNode";
import { ThreadList } from "./ThreadCard";
import { InterdiffView, SinceToggle } from "./InterdiffView";
import { UpdatedNote } from "./UpdatedMarker";
import type { ViewedEntry } from "../types/since";

interface Props {
  item: ChangedFile;
  prUrl: string;
  /** inline review threads on this file, unresolved first */
  threads: Thread[];
  viewed: boolean;
  /** the stored viewed entry when the file changed after it was viewed; null otherwise */
  updated?: ViewedEntry | null;
  /** current head commit of the review */
  headSha?: string;
  onToggleViewed: () => void;
  onClose: () => void;
  onToggleWide: () => void;
}

/** The right-hand panel for a changed file that is not an asset: header, the diff, its review threads. */
export function FileDetailPanel({ item, prUrl, threads, viewed, updated, headSha, onToggleViewed, onClose, onToggleWide }: Props) {
  const f = item.file;
  const kind = fileKind(item);
  const [format, setFormat] = useDiffFormat();
  const [copied, setCopied] = useState(false);
  const [since, setSince] = useState(true);
  const [ghUrl, setGhUrl] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    void githubFileUrl(prUrl, item.path).then((u) => {
      if (live) setGhUrl(u);
    });
    return () => {
      live = false;
    };
  }, [prUrl, item.path]);

  const copy = () => {
    navigator.clipboard
      .writeText(item.path)
      .then(() => {
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1200);
      })
      .catch(() => undefined);
  };
  const label = fileLabel(f);
  const where = item.placement.kind === "lane" ? null : item.placement.kind === "definition" ? "pipeline definition" : "inside a pipeline";
  const textual = !f.binary && f.patch.trim() !== "";

  return (
    <div className="detail">
      <div className="detail-head">
        <div className="dh-top">
          <h2 className={`mono dh-name${f.status === "removed" ? " strike" : ""}`}>{baseName(item.path)}</h2>
          <span className="dh-actions">
            <button type="button" className="btn icon" onClick={onToggleWide} aria-label="Toggle wide panel" title="Toggle wide panel">⇔</button>
            <button type="button" className="btn icon" onClick={onClose} aria-label="Close panel (Esc)" title="Close (Esc)">✕</button>
          </span>
        </div>
        <div className="dh-meta">
          <span className={`tag tag-${kind}`}>{f.status === "renamed" ? "Renamed" : STATUS_LABEL[kind]}</span>
          {!f.binary && (
            <span className="delta">
              <span className="plus">+{f.additions}</span> <span className="minus">−{f.deletions}</span>
            </span>
          )}
          {where && <span className="muted small">{where}</span>}
          {ghUrl && (
            <a className="link small" href={ghUrl} target="_blank" rel="noopener noreferrer">
              View on GitHub ↗
            </a>
          )}
        </div>
        <div className="dh-path">
          <span className="mono small path" title={label}>{label}</span>
          <button type="button" className="link small" onClick={copy}>{copied ? "Copied" : "Copy"}</button>
        </div>
        <label className="viewed-check">
          <input type="checkbox" checked={viewed} onChange={onToggleViewed} /> Mark as viewed
        </label>
        {updated && <UpdatedNote entry={updated} />}
      </div>

      <div className="detail-body">
        <div>
          <div className="sec-head">
            <h4>File changes</h4>
            {(textual || (updated && headSha)) && (
              <span className="sec-tools">
                {updated && headSha && <SinceToggle since={since} onChange={setSince} />}
                <FormatToggle format={format} onChange={setFormat} />
              </span>
            )}
          </div>
          {updated && headSha && since ? (
            <InterdiffView files={[f]} from={updated.headSha} to={headSha} format={format} split={false} />
          ) : f.binary ? (
            <p className="muted pad">Binary file{f.status === "added" ? " added" : f.status === "removed" ? " removed" : " changed"}: there is no textual diff to show.</p>
          ) : !textual ? (
            <p className="muted pad">No textual changes{f.status === "renamed" ? " (the file was only renamed)" : ""}.</p>
          ) : (
            <DiffView files={[f]} format={format} split={false} />
          )}
        </div>

        {threads.length > 0 && (
          <div>
            <div className="sec-head">
              <h4>Comments <span className="count">{threads.length}</span></h4>
              {threads.some((t) => t.isResolved) && <span className="muted small">{threads.filter((t) => t.isResolved).length} resolved</span>}
            </div>
            <ThreadList threads={threads} showPath={new Set(threads.map((t) => t.path)).size > 1} />
          </div>
        )}
      </div>
    </div>
  );
}
