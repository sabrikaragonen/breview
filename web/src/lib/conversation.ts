import type { AssetNode, Comment, Conversation, ReviewVerdict, Thread } from "../types";

export type AuthorFilter = "all" | "humans" | "bots";

/** path (head or base side) -> node id. The first node wins if two claim the same path. */
export function buildPathIndex(nodes: readonly AssetNode[]): Map<string, string> {
  const idx = new Map<string, string>();
  const add = (p: string | undefined, id: string) => {
    if (p && !idx.has(p)) idx.set(p, id);
  };
  for (const n of nodes) {
    for (const f of n.files) {
      add(f.path, n.id);
      add(f.oldPath, n.id);
    }
    add(n.path, n.id);
  }
  return idx;
}

/** Inline threads grouped by the asset node their file belongs to. Threads on files that are not part of an asset are omitted. */
export function threadsByNode(nodes: readonly AssetNode[], threads: readonly Thread[]): Map<string, Thread[]> {
  const idx = buildPathIndex(nodes);
  const out = new Map<string, Thread[]>();
  for (const t of threads) {
    const id = idx.get(t.path);
    if (!id) continue;
    const list = out.get(id);
    if (list) list.push(t);
    else out.set(id, [t]);
  }
  return out;
}

export const unresolvedCount = (threads: readonly Thread[]): number => threads.filter((t) => !t.isResolved).length;

/** What the top-bar badge shows: timeline comments plus threads still waiting on someone. */
export function conversationBadge(c: Conversation): number {
  return c.comments.length + unresolvedCount(c.threads);
}

/** Unresolved first, then the backend's own order (path, line). */
export function sortThreads(threads: readonly Thread[]): Thread[] {
  return threads
    .map((t, i) => ({ t, i }))
    .sort((a, b) => Number(a.t.isResolved) - Number(b.t.isResolved) || a.i - b.i)
    .map((x) => x.t);
}

export function groupByPath(threads: readonly Thread[]): { path: string; threads: Thread[] }[] {
  const groups: { path: string; threads: Thread[] }[] = [];
  const byPath = new Map<string, Thread[]>();
  for (const t of threads) {
    let list = byPath.get(t.path);
    if (!list) {
      list = [];
      byPath.set(t.path, list);
      groups.push({ path: t.path, threads: list });
    }
    list.push(t);
  }
  return groups;
}

/** "L42", "L40–42", or "" for a thread that lost its line (outdated). */
export function lineLabel(t: Pick<Thread, "line" | "startLine">): string {
  if (t.line === null) return t.startLine !== null ? `L${t.startLine}` : "";
  if (t.startLine !== null && t.startLine !== t.line) return `L${Math.min(t.startLine, t.line)}–${Math.max(t.startLine, t.line)}`;
  return `L${t.line}`;
}

export interface HunkLine {
  kind: "add" | "del" | "ctx" | "hdr";
  text: string;
}

/** The last `max` lines of a diff hunk with their kind; the `@@` header is only kept when nothing else is left. */
export function hunkTail(diffHunk: string, max = 6): HunkLine[] {
  const lines = diffHunk.replace(/\n+$/, "").split("\n");
  const parsed: HunkLine[] = lines
    .filter((l) => l !== "" || lines.length === 1)
    .map((l) => {
      if (l.startsWith("@@")) return { kind: "hdr", text: l };
      if (l.startsWith("+")) return { kind: "add", text: l };
      if (l.startsWith("-")) return { kind: "del", text: l };
      return { kind: "ctx", text: l };
    });
  const body = parsed.filter((l) => l.kind !== "hdr");
  return (body.length ? body : parsed).slice(-max);
}

export function matchesFilter(c: Pick<Comment, "isBot">, f: AuthorFilter): boolean {
  return f === "all" || (f === "bots" ? c.isBot : !c.isBot);
}
/** A thread shows under a filter when any of its comments does. */
export const threadMatches = (t: Thread, f: AuthorFilter): boolean => t.comments.some((c) => matchesFilter(c, f));

export const isBareReview = (c: Comment): boolean => c.kind === "review" && c.html.trim() === "";

export const VERDICT_LABEL: Record<ReviewVerdict, string> = {
  APPROVED: "Approved",
  CHANGES_REQUESTED: "Changes requested",
  COMMENTED: "Commented",
  DISMISSED: "Dismissed",
  PENDING: "Pending",
};

/** The one-liner for a review with no body: "X approved". */
export function reviewSentence(c: Pick<Comment, "author" | "reviewState">): string {
  switch (c.reviewState) {
    case "APPROVED": return `${c.author} approved`;
    case "CHANGES_REQUESTED": return `${c.author} requested changes`;
    case "DISMISSED": return `${c.author}'s review was dismissed`;
    case "PENDING": return `${c.author} has a pending review`;
    default: return `${c.author} reviewed`;
  }
}
