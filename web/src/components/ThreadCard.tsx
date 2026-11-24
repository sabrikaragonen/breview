import { useEffect, useRef, useState } from "react";
import type { Thread } from "../types";
import { hunkTail, lineLabel } from "../lib/conversation";
import { draftKey, readDraft } from "../lib/drafts";
import { CommentCard } from "./CommentCard";
import { useCommenting } from "./CommentingContext";
import { Composer } from "./Composer";

function Hunk({ diffHunk }: { diffHunk: string }) {
  if (!diffHunk.trim()) return null;
  return (
    <pre className="hunk" aria-label="Code the comment refers to">
      {hunkTail(diffHunk).map((l, i) => (
        <span key={i} className={`hl hl-${l.kind}`}>{l.text || " "}</span>
      ))}
    </pre>
  );
}

interface Props {
  thread: Thread;
  /** show the file path in the header (lists that mix several files) */
  showPath?: boolean;
}

/** One inline review thread: line reference, state tags, the code it is about and its comments. Resolved threads start collapsed. */
export function ThreadCard({ thread: t, showPath = false }: Props) {
  const cm = useCommenting();
  const [open, setOpen] = useState(!t.isResolved);
  const replyKey = cm ? draftKey(cm.ref, { kind: "reply", threadId: t.id }) : "";
  // an unsent reply from earlier keeps its box open
  const [replying, setReplying] = useState(() => cm !== null && readDraft(replyKey) !== "");
  const [flash, setFlash] = useState(false);
  const root = useRef<HTMLElement>(null);
  const label = lineLabel(t);
  const first = t.comments[0];

  // a gutter marker in a diff (or anything else) asked for this thread
  const reveal = cm?.reveal ?? null;
  useEffect(() => {
    if (!reveal || reveal.id !== t.id || Date.now() - reveal.at > 2500) return;
    setOpen(true);
    setFlash(true);
    const raf = window.requestAnimationFrame(() => root.current?.scrollIntoView({ block: "center", behavior: "smooth" }));
    const off = window.setTimeout(() => setFlash(false), 1800);
    return () => {
      window.cancelAnimationFrame(raf);
      window.clearTimeout(off);
    };
  }, [reveal, t.id]);

  return (
    <section ref={root} id={`thread-${t.id}`} className={`thread${t.isResolved ? " resolved" : ""}${open ? " open" : ""}${flash ? " flash" : ""}`}>
      <button type="button" className="thread-head" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
        <span className="chev" aria-hidden="true">{open ? "▾" : "▸"}</span>
        {showPath && <span className="mono small thread-path" title={t.path}>{t.path.split("/").pop()}</span>}
        {label && <span className="mono small thread-line">{label}</span>}
        {t.isOutdated && <span className="tag tag-outdated" title="The code this comment refers to has changed since">outdated</span>}
        {t.isResolved && <span className="tag tag-resolved">resolved</span>}
        {!open && first && (
          <span className="thread-peek muted small">
            {first.author}
            {t.comments.length > 1 ? ` · ${t.comments.length} comments` : ""}
          </span>
        )}
      </button>
      {open && (
        <div className="thread-body">
          <Hunk diffHunk={t.diffHunk} />
          <div className="thread-comments">
            {t.comments.map((c) => (
              <CommentCard key={c.id} comment={c} />
            ))}
          </div>
          {cm && (
            <div className="thread-foot">
              {replying ? (
                <Composer
                  draftKey={replyKey}
                  label={`Reply to ${first?.author ?? "this thread"}`}
                  placeholder="Reply…"
                  autoFocus
                  onSubmit={(body) => cm.postReply(t.id, body)}
                  onCancel={() => setReplying(false)}
                  onDone={() => setReplying(false)}
                />
              ) : (
                <button type="button" className="reply-trigger" onClick={() => setReplying(true)}>
                  Reply…
                </button>
              )}
              <button type="button" className="btn small-btn" disabled={cm.busy.has(t.id)} onClick={() => cm.setResolved(t.id, !t.isResolved)}>
                {t.isResolved ? "Unresolve" : "Resolve conversation"}
              </button>
            </div>
          )}
        </div>
      )}
    </section>
  );
}

/** Unresolved threads in order, then resolved ones (collapsed). Used under an asset in the detail panel. */
export function ThreadList({ threads, showPath = false }: { threads: Thread[]; showPath?: boolean }) {
  return (
    <div className="threads">
      {threads.map((t) => (
        <ThreadCard key={t.id} thread={t} showPath={showPath} />
      ))}
    </div>
  );
}
