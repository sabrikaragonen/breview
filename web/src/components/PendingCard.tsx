import { useEffect, useRef, useState } from "react";
import { lineLabel } from "../lib/conversation";
import type { PendingItem } from "../lib/pendingReview";
import { usePendingReview } from "./PendingReviewContext";

interface Props {
  item: PendingItem;
  /** "diff": under its line in the diff (scrolls into view when asked for); "list": in the asset's Comments section */
  variant: "diff" | "list";
  showPath?: boolean;
}

/** A comment of the pending review: only on this machine until the review is submitted. Edit, delete, and re-anchor when outdated. */
export function PendingCard({ item, variant, showPath = false }: Props) {
  const pr = usePendingReview();
  const { comment: c, status } = item;
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState(c.body);
  const [note, setNote] = useState("");
  const [flash, setFlash] = useState(false);
  const root = useRef<HTMLElement>(null);
  const area = useRef<HTMLTextAreaElement>(null);

  const reveal = pr?.reveal ?? null;
  useEffect(() => {
    if (variant !== "diff" || !reveal || reveal.id !== c.id || Date.now() - reveal.at > 2500) return;
    setFlash(true);
    const raf = window.requestAnimationFrame(() => root.current?.scrollIntoView({ block: "center", behavior: "smooth" }));
    const off = window.setTimeout(() => setFlash(false), 1800);
    return () => {
      window.cancelAnimationFrame(raf);
      window.clearTimeout(off);
    };
  }, [reveal, c.id, variant]);

  useEffect(() => {
    if (editing) area.current?.focus();
  }, [editing]);

  if (!pr) return null;
  const label = lineLabel({ line: c.line, startLine: c.startLine ?? null });
  const save = () => {
    const body = text.trim();
    if (!body) return;
    pr.edit(c.id, body);
    setEditing(false);
  };
  const cancel = () => {
    setText(c.body);
    setEditing(false);
  };

  return (
    <section ref={root} className={`pending-card${status.outdated ? " outdated" : ""}${flash ? " flash" : ""}`} data-pending-id={variant === "diff" ? c.id : undefined} aria-label="Pending review comment">
      <header className="pending-head">
        <span className="tag tag-pending" title="Only on this machine until you submit the review">Pending</span>
        {showPath && <span className="mono small thread-path" title={c.path}>{c.path.split("/").pop()}</span>}
        {variant === "list" ? (
          <button type="button" className="link mono small" onClick={() => pr.revealPending(c.id)} title="Show in the diff">{label}</button>
        ) : (
          <span className="mono small thread-line">{label}</span>
        )}
        {c.side === "LEFT" && <span className="muted small">removed line</span>}
        {status.outdated && <span className="tag tag-outdated" title="This comment is left out of the review until it is moved or deleted">{status.reason}</span>}
        <span className="pending-actions">
          {status.outdated && (
            <button
              type="button"
              className="btn small-btn"
              onClick={() => setNote(pr.reanchor(c.id) ? "" : "That line is not in the diff any more. Delete the comment or copy its text.")}
              title="Move the comment to the same line text in the current diff"
            >
              Re-anchor
            </button>
          )}
          {!editing && (
            <button type="button" className="btn small-btn" onClick={() => setEditing(true)}>Edit</button>
          )}
          <button type="button" className="btn small-btn" onClick={() => pr.remove(c.id)}>Delete</button>
        </span>
      </header>
      {note && <div className="composer-error" role="alert">{note}</div>}
      {editing ? (
        <div className="composer">
          <textarea
            ref={area}
            className="composer-input"
            value={text}
            rows={3}
            aria-label="Edit pending comment"
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                e.preventDefault();
                save();
              } else if (e.key === "Escape") {
                e.preventDefault();
                e.stopPropagation();
                cancel();
              }
            }}
          />
          <div className="composer-foot">
            <button type="button" className="btn" onClick={cancel}>Cancel</button>
            <button type="button" className="btn primary" onClick={save} disabled={text.trim() === ""} title="Save (Cmd/Ctrl+Enter)">Save</button>
          </div>
        </div>
      ) : (
        <p className="pending-body">{c.body}</p>
      )}
    </section>
  );
}

/** The pending comments of one asset or file, under its other review threads. */
export function PendingList({ items, showPath = false }: { items: readonly PendingItem[]; showPath?: boolean }) {
  if (items.length === 0) return null;
  return (
    <div className="threads pending-list">
      {items.map((it) => (
        <PendingCard key={it.comment.id} item={it} variant="list" showPath={showPath} />
      ))}
    </div>
  );
}
