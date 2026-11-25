import type { Thread } from "../types";
import { PendingList } from "./PendingCard";
import { usePendingReview } from "./PendingReviewContext";
import { ThreadList } from "./ThreadCard";

/** The "Comments" section of an asset or file panel: the comments of the pending review first, then the review threads. */
export function ReviewComments({ threads, paths }: { threads: Thread[]; paths: readonly string[] }) {
  const pr = usePendingReview();
  const items = (pr?.items ?? []).filter((i) => paths.includes(i.comment.path));
  const total = threads.length + items.length;
  if (total === 0) return null;
  const resolved = threads.filter((t) => t.isResolved).length;
  const files = new Set([...threads.map((t) => t.path), ...items.map((i) => i.comment.path)]);
  return (
    <div>
      <div className="sec-head">
        <h4>Comments <span className="count">{total}</span></h4>
        <span className="muted small">
          {[items.length > 0 && `${items.length} pending`, resolved > 0 && `${resolved} resolved`].filter(Boolean).join(" · ")}
        </span>
      </div>
      <PendingList items={items} showPath={files.size > 1} />
      <ThreadList threads={threads} showPath={files.size > 1} />
    </div>
  );
}
