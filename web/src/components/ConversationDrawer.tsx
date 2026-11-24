import { useEffect, useMemo, useState } from "react";
import type { Comment, Conversation, Thread } from "../types";
import type { ConversationHandle } from "../hooks/useConversation";
import { relativeTime } from "../lib/time";
import { draftKey } from "../lib/drafts";
import { groupByPath, matchesFilter, sortThreads, threadMatches, unresolvedCount, type AuthorFilter } from "../lib/conversation";
import { Avatar, CommentCard, LinkIcon } from "./CommentCard";
import { MarkdownBody } from "./MarkdownBody";
import { ThreadCard } from "./ThreadCard";
import { useCommenting } from "./CommentingContext";
import { Composer } from "./Composer";

interface Props {
  conversation: ConversationHandle;
  prUrl: string;
  /** file path -> asset node id, for "Go to asset" */
  pathIndex: ReadonlyMap<string, string>;
  onGoToAsset: (nodeId: string) => void;
  onClose: () => void;
}

const FILTERS: { id: AuthorFilter; label: string }[] = [
  { id: "all", label: "All" },
  { id: "humans", label: "Humans" },
  { id: "bots", label: "Bots" },
];

function Description({ d }: { d: Conversation["description"] }) {
  return (
    <section aria-label="Description">
      <h4>Description</h4>
      <div className="desc-card">
        <div className="comment-head">
          <Avatar src="" name={d.author} />
          <b>{d.author}</b>
          <span className="muted small">opened this {d.createdAt ? relativeTime(d.createdAt) : ""}</span>
        </div>
        {d.html.trim() ? <MarkdownBody html={d.html} /> : <p className="muted">No description provided.</p>}
      </div>
    </section>
  );
}

function FileThreads({ path, threads, nodeId, onGoToAsset }: { path: string; threads: Thread[]; nodeId: string | undefined; onGoToAsset: (id: string) => void }) {
  const cut = path.lastIndexOf("/");
  return (
    <div className="file-threads">
      <div className="file-head">
        <span className="mono small file-path" title={path}>
          <span className="muted">{path.slice(0, cut + 1)}</span>
          <b>{path.slice(cut + 1)}</b>
        </span>
        {nodeId && (
          <button type="button" className="link small" onClick={() => onGoToAsset(nodeId)}>
            Go to asset →
          </button>
        )}
      </div>
      {threads.map((t) => (
        <ThreadCard key={t.id} thread={t} />
      ))}
    </div>
  );
}

function Body({ data, filter, pathIndex, onGoToAsset, prUrl }: { data: Conversation; filter: AuthorFilter; pathIndex: ReadonlyMap<string, string>; onGoToAsset: (id: string) => void; prUrl: string }) {
  const cm = useCommenting();
  const [showResolved, setShowResolved] = useState(false);
  // a marker in a diff pointed at a resolved thread: it has to be listed to be found
  const reveal = cm?.reveal ?? null;
  const revealResolved = reveal !== null && Date.now() - reveal.at < 2500 && data.threads.some((t) => t.id === reveal.id && t.isResolved);
  useEffect(() => {
    if (revealResolved) setShowResolved(true);
  }, [revealResolved, reveal]);
  const comments = data.comments.filter((c) => matchesFilter(c, filter));
  const threads = useMemo(() => sortThreads(data.threads.filter((t) => threadMatches(t, filter))), [data.threads, filter]);
  const resolved = threads.filter((t) => t.isResolved).length;
  const shown = showResolved ? threads : threads.filter((t) => !t.isResolved);
  const groups = groupByPath(shown);
  return (
    <>
      <Description d={data.description} />
      <section aria-label="Timeline">
        <h4>Timeline <span className="count">{comments.length}</span></h4>
        {comments.length === 0 ? <p className="muted small">{data.comments.length === 0 ? "No comments yet." : "No comments from this group."}</p> : (
          <div className="timeline">
            {comments.map((c: Comment) => (
              <CommentCard key={c.id} comment={c} />
            ))}
          </div>
        )}
        {cm && (
          <div className="add-comment">
            <h4>Add a comment</h4>
            <Composer draftKey={draftKey(cm.ref, { kind: "pr" })} label="Add a comment" onSubmit={cm.postComment} />
          </div>
        )}
      </section>
      <section aria-label="Inline threads">
        <div className="sec-head">
          <h4>Inline threads <span className="count">{threads.length}</span></h4>
          {resolved > 0 && (
            <button type="button" className="btn small-btn" aria-pressed={showResolved} onClick={() => setShowResolved((v) => !v)}>
              {showResolved ? "Hide" : "Show"} resolved ({resolved})
            </button>
          )}
        </div>
        {threads.length === 0 && <p className="muted small">{data.threads.length === 0 ? "No inline review comments." : "No threads from this group."}</p>}
        {threads.length > 0 && shown.length === 0 && <p className="muted small">Every thread here is resolved.</p>}
        {groups.map((g) => (
          <FileThreads key={g.path} path={g.path} threads={g.threads} nodeId={pathIndex.get(g.path)} onGoToAsset={onGoToAsset} />
        ))}
      </section>
      {data.truncated && (
        <p className="trunc-note muted small">
          Showing the first 100 comments and threads.{" "}
          <a href={prUrl} target="_blank" rel="noopener noreferrer">See the rest on GitHub</a>
        </p>
      )}
    </>
  );
}

export function ConversationDrawer({ conversation, prUrl, pathIndex, onGoToAsset, onClose }: Props) {
  const [filter, setFilter] = useState<AuthorFilter>("all");
  const { state, refreshing, reload } = conversation;
  const data = state.phase === "ready" ? state.data : null;
  const counts = useMemo<Record<AuthorFilter, number>>(() => {
    if (!data) return { all: 0, humans: 0, bots: 0 };
    const n = (f: AuthorFilter) => data.comments.filter((c) => matchesFilter(c, f)).length + unresolvedCount(data.threads.filter((t) => threadMatches(t, f)));
    return { all: n("all"), humans: n("humans"), bots: n("bots") };
  }, [data]);

  return (
    <>
      <div className="scrim" onClick={onClose} />
      <aside className="drawer wide" role="dialog" aria-label="Conversation">
        <div className="drawer-head">
          <h2>Conversation</h2>
          <span className="dh-actions">
            <a className="btn icon" href={prUrl} target="_blank" rel="noopener noreferrer" title="Open the pull request on GitHub" aria-label="Open the pull request on GitHub">
              <LinkIcon />
            </a>
            <button type="button" className="btn icon" onClick={() => reload(true)} disabled={refreshing || state.phase === "loading"} title="Reload from GitHub" aria-label="Reload conversation">
              <span className={refreshing ? "spin-text" : undefined} aria-hidden="true">↻</span>
            </button>
            <button type="button" className="btn icon" onClick={onClose} aria-label="Close conversation (Esc)">✕</button>
          </span>
        </div>
        {data && (
          <div className="conv-bar" role="radiogroup" aria-label="Show comments from">
            {FILTERS.map((f) => (
              <button key={f.id} type="button" role="radio" aria-checked={filter === f.id} className={`chip chip-btn${filter === f.id ? " on" : ""}`} onClick={() => setFilter(f.id)}>
                {f.label} <span className="muted">{counts[f.id]}</span>
              </button>
            ))}
          </div>
        )}
        <div className="drawer-body conv-body">
          {state.phase === "loading" && (
            <div className="conv-status" role="status">
              <div className="spinner" aria-hidden="true" />
              <p className="muted">Loading conversation…</p>
            </div>
          )}
          {state.phase === "error" && (
            <div className="conv-status" role="alert">
              <p><b>Could not load the conversation</b></p>
              <p className="mono small error load-error">{state.message}</p>
              <button type="button" className="btn primary" onClick={() => reload(false)}>Retry</button>
            </div>
          )}
          {data && <Body data={data} filter={filter} pathIndex={pathIndex} onGoToAsset={onGoToAsset} prUrl={prUrl} />}
        </div>
      </aside>
    </>
  );
}
