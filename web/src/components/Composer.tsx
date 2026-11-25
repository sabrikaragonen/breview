import { useLayoutEffect, useRef, useState } from "react";
import { ApiError } from "../api";
import { clearDraft, readDraft, writeDraft } from "../lib/drafts";
import { filesTabUrl, useCommenting } from "./CommentingContext";
import { usePendingReview } from "./PendingReviewContext";

interface Props {
  /** where the unsent text is kept (see `draftKey`) */
  draftKey: string;
  placeholder?: string;
  /** accessible name of the textarea */
  label: string;
  autoFocus?: boolean;
  /** Post the text. Reject with the reason to keep the text and show it under the box. */
  onSubmit: (body: string) => Promise<void>;
  /** Called after the draft was discarded; without it Cancel/Esc only empties and leaves the box. */
  onCancel?: () => void;
  /** Called after a successful post. */
  onDone?: () => void;
  /** Keep the text for the pending review instead of posting it. Adds an "Add to review" button next to "Comment now". */
  onAddToReview?: (body: string) => void;
}

/** Plain-text (GitHub-flavoured markdown) box with Comment / Cancel. Cmd/Ctrl+Enter posts, Esc cancels. */
export function Composer({ draftKey, placeholder = "Leave a comment (Markdown is supported)", label, autoFocus = false, onSubmit, onCancel, onDone, onAddToReview }: Props) {
  const cm = useCommenting();
  const pending = usePendingReview();
  // once a pending review exists, adding to it is the default (Cmd/Ctrl+Enter); Cmd/Ctrl+Shift+Enter does the other one
  const reviewFirst = onAddToReview !== undefined && (pending?.items.length ?? 0) > 0;
  const [text, setText] = useState(() => readDraft(draftKey));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; status: number } | null>(null);
  const area = useRef<HTMLTextAreaElement>(null);
  const inFlight = useRef(false);

  // grow with the text; the box scrolls past 50% of the window height
  useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${el.scrollHeight}px`;
  }, [text]);
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (!autoFocus) return;
    area.current?.focus({ preventScroll: true });
    // bring the whole box (buttons included) into view, not just the caret
    const raf = window.requestAnimationFrame(() => box.current?.scrollIntoView({ block: "nearest" }));
    return () => window.cancelAnimationFrame(raf);
  }, [autoFocus]);

  const empty = text.trim() === "";

  const submit = async () => {
    const body = text.trim();
    if (!body || inFlight.current) return;
    inFlight.current = true;
    setBusy(true);
    setError(null);
    try {
      await onSubmit(body);
      clearDraft(draftKey); // even if the box is gone by now (another asset was opened while this was posting)
      setText("");
      onDone?.();
    } catch (e) {
      setError({ message: e instanceof Error ? e.message : String(e), status: e instanceof ApiError ? e.status : 0 });
      area.current?.focus();
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  };

  const addToReview = () => {
    const body = text.trim();
    if (!body || inFlight.current || !onAddToReview) return;
    onAddToReview(body);
    clearDraft(draftKey);
    setText("");
    onDone?.();
  };

  const cancel = () => {
    if (inFlight.current) return;
    if (!empty && !window.confirm("Discard this comment?")) return;
    clearDraft(draftKey);
    setText("");
    setError(null);
    if (onCancel) onCancel();
    else area.current?.blur();
  };

  return (
    <div className="composer" ref={box}>
      <textarea
        ref={area}
        className="composer-input"
        value={text}
        rows={3}
        readOnly={busy}
        placeholder={placeholder}
        aria-label={label}
        aria-invalid={error ? true : undefined}
        onChange={(e) => {
          setText(e.target.value);
          writeDraft(draftKey, e.target.value);
        }}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return;
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            if (onAddToReview && reviewFirst !== e.shiftKey) addToReview();
            else void submit();
          } else if (e.key === "Escape") {
            // handled here: the app-wide Esc would close the panel or drawer behind the box
            e.preventDefault();
            e.stopPropagation();
            cancel();
          }
        }}
      />
      {error && (
        <div className="composer-error" role="alert">
          {error.message}
          {error.status === 409 && cm && (
            <>
              {" "}
              <a href={filesTabUrl(cm.prUrl)} target="_blank" rel="noopener noreferrer">Open the Files tab on GitHub</a>
            </>
          )}
        </div>
      )}
      <div className="composer-foot">
        <span className="composer-as muted small">{cm?.viewer ? <>Commenting as <b>@{cm.viewer}</b></> : null}</span>
        {(onCancel || !empty) && (
          <button type="button" className="btn" onClick={cancel} disabled={busy}>
            Cancel
          </button>
        )}
        {onAddToReview ? (
          <>
            <button
              type="button"
              className={`btn${reviewFirst ? "" : " primary"}`}
              onClick={() => void submit()}
              disabled={busy || empty}
              title={`Post this comment on GitHub now (${reviewFirst ? "Cmd/Ctrl+Shift+Enter" : "Cmd/Ctrl+Enter"})`}
            >
              {busy ? "Posting…" : "Comment now"}
            </button>
            <button
              type="button"
              className={`btn${reviewFirst ? " primary" : ""}`}
              onClick={addToReview}
              disabled={busy || empty}
              title={`Keep it in your pending review, submitted together later (${reviewFirst ? "Cmd/Ctrl+Enter" : "Cmd/Ctrl+Shift+Enter"})`}
            >
              Add to review
            </button>
          </>
        ) : (
          <button type="button" className="btn primary" onClick={() => void submit()} disabled={busy || empty} title="Comment (Cmd/Ctrl+Enter)">
            {busy ? "Posting…" : "Comment"}
          </button>
        )}
      </div>
    </div>
  );
}
