import { useCallback, useEffect, useMemo, useReducer, useRef, useState, type ReactNode } from "react";
import { submitReview } from "../api";
import type { ConversationHandle } from "../hooks/useConversation";
import { buildDiffIndex, buildSubmit, findAnchor, lineText, loadPending, pendingReducer, savePending, submitProblem, withStatus } from "../lib/pendingReview";
import { applyReview } from "../lib/reviewEdit";
import type { Review } from "../types";
import type { PendingComment, ReviewEvent } from "../types/review";
import { useCommenting } from "./CommentingContext";
import { PendingReviewContext, type PendingReveal, type PendingReview } from "./PendingReviewContext";

interface Props {
  review: Review;
  conversation: ConversationHandle | null;
  children: ReactNode;
}

const TOAST: Record<ReviewEvent, string> = { APPROVE: "Approved", REQUEST_CHANGES: "Changes requested", COMMENT: "Review submitted" };
let seq = 0;
const newId = () => `pending-${Date.now().toString(36)}-${(++seq).toString(36)}`;

/** Owns the pending review of one PR (kept in localStorage) and submits it. Provides nothing when commenting is not available (local mode). */
export function PendingReviewProvider({ review, conversation, children }: Props) {
  const cm = useCommenting();
  const { repo, number, headSha } = review.pr;
  const [comments, dispatch] = useReducer(pendingReducer, undefined, () => loadPending(repo, number));
  const [reveal, setReveal] = useState<PendingReveal | null>(null);

  useEffect(() => savePending(repo, number, comments), [repo, number, comments]);

  const index = useMemo(() => buildDiffIndex(review), [review]);
  const items = useMemo(() => withStatus(comments, index, headSha), [comments, index, headSha]);
  const itemsRef = useRef(items);
  itemsRef.current = items;
  const convRef = useRef(conversation);
  convRef.current = conversation;
  const submitting = useRef(false);

  const data = conversation?.state.phase === "ready" ? conversation.state.data : null;
  const viewerDidAuthor = data?.viewerDidAuthor === true;
  const latest = data?.viewerLatestReview;
  const notify = cm?.notify;

  const add = useCallback<PendingReview["add"]>(
    (t, body) => {
      const c: PendingComment = { id: newId(), path: t.path, line: t.line, side: t.side, body, anchor: lineText(index, t.path, t.side, t.line) ?? "", headSha, createdAt: new Date().toISOString() };
      dispatch({ type: "add", comment: c });
    },
    [index, headSha],
  );
  const reanchor = useCallback<PendingReview["reanchor"]>(
    (id) => {
      const c = itemsRef.current.find((i) => i.comment.id === id)?.comment;
      const line = c ? findAnchor(c, index) : null;
      if (!c || line === null) return false;
      dispatch({ type: "move", id, line, anchor: c.anchor, headSha });
      return true;
    },
    [index, headSha],
  );
  const submit = useCallback<PendingReview["submit"]>(
    async (event, body) => {
      if (submitting.current) return;
      const sent = itemsRef.current.filter((i) => !i.status.outdated);
      const problem = submitProblem(event, body, sent.length, viewerDidAuthor);
      if (problem) throw new Error(problem);
      submitting.current = true;
      try {
        const res = await submitReview({ repo, number }, buildSubmit(event, body, itemsRef.current));
        dispatch({ type: "remove", ids: sent.map((i) => i.comment.id) });
        convRef.current?.update((c) => applyReview(c, res, new Date().toISOString()));
        notify?.({ tone: "ok", text: TOAST[event], link: res.url ? { href: res.url, label: "View on GitHub" } : undefined }, 8000);
        convRef.current?.revalidate();
      } finally {
        submitting.current = false;
      }
    },
    [repo, number, viewerDidAuthor, notify],
  );

  const value = useMemo<PendingReview | null>(() => {
    if (!cm) return null;
    const outdated = items.filter((i) => i.status.outdated).length;
    return {
      items,
      submittable: items.length - outdated,
      outdated,
      viewerDidAuthor,
      latest,
      add,
      edit: (id, body) => dispatch({ type: "edit", id, body }),
      remove: (id) => dispatch({ type: "delete", id }),
      reanchor,
      submit,
      reveal,
      revealPending: (id) => setReveal((r) => ({ id, nonce: (r?.nonce ?? 0) + 1, at: Date.now() })),
    };
  }, [cm, items, viewerDidAuthor, latest, add, reanchor, submit, reveal]);

  return <PendingReviewContext.Provider value={value}>{children}</PendingReviewContext.Provider>;
}
