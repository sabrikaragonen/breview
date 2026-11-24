import { useState } from "react";
import type { Comment } from "../types";
import { relativeTime } from "../lib/time";
import { isBareReview, reviewSentence, VERDICT_LABEL } from "../lib/conversation";
import { MarkdownBody } from "./MarkdownBody";

export function Avatar({ src, name }: { src: string; name: string }) {
  const [failed, setFailed] = useState(false);
  if (!src || failed) return <span className="avatar fallback" aria-hidden="true">{name.slice(0, 1).toUpperCase()}</span>;
  return <img className="avatar" src={src} alt="" width={20} height={20} loading="lazy" referrerPolicy="no-referrer" onError={() => setFailed(true)} />;
}

export function LinkIcon() {
  return (
    <svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true" fill="currentColor">
      <path d="M7.775 3.275a.75.75 0 0 0 1.06 1.06l1.25-1.25a2 2 0 1 1 2.83 2.83l-2.5 2.5a2 2 0 0 1-2.83 0 .75.75 0 0 0-1.06 1.06 3.5 3.5 0 0 0 4.95 0l2.5-2.5a3.5 3.5 0 0 0-4.95-4.95l-1.25 1.25Zm-4.69 9.64a2 2 0 0 1 0-2.83l2.5-2.5a2 2 0 0 1 2.83 0 .75.75 0 0 0 1.06-1.06 3.5 3.5 0 0 0-4.95 0l-2.5 2.5a3.5 3.5 0 0 0 4.95 4.95l1.25-1.25a.75.75 0 0 0-1.06-1.06l-1.25 1.25a2 2 0 0 1-2.83 0Z" />
    </svg>
  );
}

function Verdict({ comment }: { comment: Comment }) {
  if (!comment.reviewState) return null;
  return <span className={`chip verdict v-${comment.reviewState.toLowerCase()}`}>{VERDICT_LABEL[comment.reviewState]}</span>;
}

/** One comment, review summary or inline reply. A review without a body collapses to a single line. */
export function CommentCard({ comment: c }: { comment: Comment }) {
  const bare = isBareReview(c);
  return (
    <article className={`comment${bare ? " bare" : ""}`} id={`comment-${c.id}`}>
      <header className="comment-head">
        <Avatar src={c.avatarUrl} name={c.author} />
        {bare ? (
          <span className="comment-sentence">
            <b>{c.author}</b> {reviewSentence(c).slice(c.author.length + 1)}
          </span>
        ) : (
          <b className="comment-author">{c.author}</b>
        )}
        {c.isBot && <span className="tag bot-tag">bot</span>}
        {!bare && <Verdict comment={c} />}
        <time className="muted small" dateTime={c.createdAt} title={new Date(c.createdAt).toLocaleString()}>{relativeTime(c.createdAt)}</time>
        {c.url && (
          <a className="comment-link" href={c.url} target="_blank" rel="noopener noreferrer" title="Open on GitHub" aria-label={`Open ${c.author}'s comment on GitHub`}>
            <LinkIcon />
          </a>
        )}
      </header>
      {!bare && <MarkdownBody html={c.html} />}
    </article>
  );
}
