import type { Comment, Conversation, Thread } from "../types";

/** Pure state edits for the conversation after a write; the UI splices server answers (or optimistic guesses) in with these. */

/** Appends a timeline comment. A comment already present (same id) is left alone, so a late refetch cannot duplicate it. */
export function addComment(c: Conversation, comment: Comment): Conversation {
  if (c.comments.some((x) => x.id === comment.id)) return c;
  return { ...c, comments: [...c.comments, comment] };
}

/**
 * Inserts a new inline thread. Within its file it goes after the last thread that sits on or before its line (threads
 * without a line keep their place); a file with no threads yet goes last, because the backend's order of files is its own.
 */
export function addThread(c: Conversation, thread: Thread): Conversation {
  if (c.threads.some((t) => t.id === thread.id)) return c;
  const threads = c.threads;
  let at = threads.length;
  let lastSamePath = -1;
  let lastBefore = -1;
  let firstSamePath = -1;
  threads.forEach((t, i) => {
    if (t.path !== thread.path) return;
    if (firstSamePath === -1) firstSamePath = i;
    lastSamePath = i;
    if (t.line !== null && thread.line !== null && t.line <= thread.line) lastBefore = i;
  });
  if (lastSamePath !== -1) at = lastBefore !== -1 ? lastBefore + 1 : thread.line === null ? lastSamePath + 1 : firstSamePath;
  return { ...c, threads: [...threads.slice(0, at), thread, ...threads.slice(at)] };
}

/** Appends a reply to a thread. Unknown threads and replies already present are ignored. */
export function addReply(c: Conversation, threadId: string, comment: Comment): Conversation {
  const t = c.threads.find((x) => x.id === threadId);
  if (!t || t.comments.some((x) => x.id === comment.id)) return c;
  return { ...c, threads: c.threads.map((x) => (x === t ? { ...x, comments: [...x.comments, comment] } : x)) };
}

export function setResolved(c: Conversation, threadId: string, resolved: boolean): Conversation {
  const t = c.threads.find((x) => x.id === threadId);
  if (!t || t.isResolved === resolved) return c;
  return { ...c, threads: c.threads.map((x) => (x === t ? { ...x, isResolved: resolved } : x)) };
}

/**
 * Undoes an optimistic `setResolved(…, attempted)`. If something else changed the thread in the meantime (a refetch
 * landed with the real value) it is left alone rather than overwritten with an older guess.
 */
export function rollbackResolved(c: Conversation, threadId: string, attempted: boolean, previous: boolean): Conversation {
  const t = c.threads.find((x) => x.id === threadId);
  if (!t || t.isResolved !== attempted) return c;
  return setResolved(c, threadId, previous);
}
