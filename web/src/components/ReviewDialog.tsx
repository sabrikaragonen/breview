import { useEffect, useRef, useState } from "react";
import { ApiError } from "../api";
import { lineLabel } from "../lib/conversation";
import { clearDraft, readDraft, writeDraft } from "../lib/drafts";
import { groupByFile } from "../lib/pendingGroups";
import { submitProblem } from "../lib/pendingReview";
import type { PRRef } from "../types";
import type { ReviewEvent } from "../types/review";
import { filesTabUrl } from "./CommentingContext";
import { usePendingReview } from "./PendingReviewContext";

interface Props {
  pr: PRRef;
  prUrl: string;
  /** changed assets and files marked viewed, and how many there are */
  reviewed: number;
  total: number;
  /** show a pending comment: the dialog closes and the workspace opens the asset it is on */
  onJump: (commentId: string, path: string) => void;
  onClose: () => void;
}

const CHOICES: { event: ReviewEvent; label: string; hint: string; submit: string }[] = [
  { event: "COMMENT", label: "Comment", hint: "Submit general feedback without explicit approval.", submit: "Submit review" },
  { event: "APPROVE", label: "Approve", hint: "Submit feedback and approve merging these changes.", submit: "Approve" },
  { event: "REQUEST_CHANGES", label: "Request changes", hint: "Submit feedback that must be addressed before merging.", submit: "Request changes" },
];

const OWN_PR = "You opened this pull request, so GitHub does not let you approve it or request changes. You can still comment.";

/** Finish the review: a summary, a verdict, and all the pending comments in one submission. Cmd/Ctrl+Enter submits, Esc closes. */
export function ReviewDialog({ pr, prUrl, reviewed, total, onJump, onClose }: Props) {
  const review = usePendingReview();
  const draftKey = `breview:draft:${pr.repo}#${pr.number}:review`;
  const [body, setBody] = useState(() => readDraft(draftKey));
  const [event, setEvent] = useState<ReviewEvent>("COMMENT");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; status: number } | null>(null);
  const area = useRef<HTMLTextAreaElement>(null);
  const inFlight = useRef(false);

  useEffect(() => area.current?.focus({ preventScroll: true }), []);
  if (!review) return null;

  const own = review.viewerDidAuthor;
  const problem = submitProblem(event, body, review.submittable, own);
  const choice = CHOICES.find((c) => c.event === event) ?? CHOICES[0];
  const unviewed = Math.max(0, total - reviewed);
  const warnings: string[] = [];
  if (event === "APPROVE" && unviewed > 0) warnings.push(`You have not viewed ${unviewed} of ${total} changed assets and files.`);
  if (review.outdated > 0) warnings.push(`${review.outdated} pending comment${review.outdated === 1 ? " is" : "s are"} outdated and will not be submitted. Re-anchor or delete ${review.outdated === 1 ? "it" : "them"}.`);
  const groups = groupByFile(review.items);

  const submit = async () => {
    if (inFlight.current || problem) return;
    inFlight.current = true;
    setBusy(true);
    setError(null);
    try {
      await review.submit(event, body);
      clearDraft(draftKey);
      onClose();
    } catch (e) {
      setError({ message: e instanceof Error ? e.message : String(e), status: e instanceof ApiError ? e.status : 0 });
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  };

  return (
    <>
      <div className="scrim" onClick={() => !busy && onClose()} />
      <div
        className="review-dialog"
        role="dialog"
        aria-modal="true"
        aria-label="Finish your review"
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return;
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            void submit();
          } else if (e.key === "Escape") {
            e.preventDefault();
            e.stopPropagation();
            if (!busy) onClose();
          }
        }}
      >
        <header className="rd-head">
          <h2>Finish your review</h2>
          <button type="button" className="btn icon ghost" onClick={onClose} disabled={busy} aria-label="Close">✕</button>
        </header>
        <div className="rd-body">
          <textarea
            ref={area}
            className="composer-input"
            rows={4}
            value={body}
            readOnly={busy}
            placeholder="Leave a summary (optional for Approve; required to request changes)"
            aria-label="Review summary"
            onChange={(e) => {
              setBody(e.target.value);
              writeDraft(draftKey, e.target.value);
            }}
          />
          <fieldset className="rd-choices" disabled={busy}>
            <legend className="sr-only">Review verdict</legend>
            {CHOICES.map((c) => {
              const blocked = own && c.event !== "COMMENT";
              return (
                <label key={c.event} className={`rd-choice${event === c.event ? " on" : ""}${blocked ? " blocked" : ""}`}>
                  <input type="radio" name="review-event" value={c.event} checked={event === c.event} disabled={blocked} onChange={() => setEvent(c.event)} />
                  <span>
                    <b>{c.label}</b>
                    <span className="muted small"> {c.hint}</span>
                  </span>
                </label>
              );
            })}
          </fieldset>
          {own && <p className="rd-note small" role="note">{OWN_PR}</p>}

          <section className="rd-section" aria-label="Pending comments">
            <h3>
              Pending comments <span className="count">{review.items.length}</span>
            </h3>
            {groups.length === 0 ? (
              <p className="muted small">None. Use the + in the diff gutter and choose Add to review to collect comments here.</p>
            ) : (
              <div className="rd-files">
                {groups.map((g) => (
                  <div key={g.path} className="rd-file">
                    <div className="mono small rd-path" title={g.path}>{g.path}</div>
                    {g.items.map(({ comment: c, status }) => (
                      <button key={c.id} type="button" className={`rd-item${status.outdated ? " outdated" : ""}`} onClick={() => onJump(c.id, c.path)} title="Show in the diff">
                        <span className="mono small rd-line">{lineLabel({ line: c.line, startLine: c.startLine ?? null })}</span>
                        <span className="rd-text">{c.body}</span>
                        {status.outdated && <span className="tag tag-outdated">{status.reason}</span>}
                      </button>
                    ))}
                  </div>
                ))}
              </div>
            )}
          </section>

          <div className="rd-progress" title={`${total ? Math.round((reviewed / total) * 100) : 0}% viewed`}>
            <span className="small">{reviewed} of {total} changed assets and files viewed</span>
            <span className="bar" aria-hidden="true"><span style={{ width: `${total ? Math.round((reviewed / total) * 100) : 0}%` }} /></span>
          </div>

          {warnings.length > 0 && (
            <ul className="rd-warn" role="status">
              {warnings.map((w) => <li key={w}>{w}</li>)}
            </ul>
          )}
          {error && (
            <div className="composer-error" role="alert">
              {error.message}
              {error.status === 409 && (
                <>
                  {" "}
                  <a href={filesTabUrl(prUrl)} target="_blank" rel="noopener noreferrer">Open the Files tab on GitHub</a>
                </>
              )}
            </div>
          )}
        </div>
        <footer className="rd-foot">
          <span className="muted small rd-problem">{problem}</span>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>Cancel</button>
          <button type="button" className="btn primary" onClick={() => void submit()} disabled={busy || problem !== ""} title="Submit (Cmd/Ctrl+Enter)">
            {busy ? "Submitting…" : (choice?.submit ?? "Submit review")}
          </button>
        </footer>
      </div>
    </>
  );
}
