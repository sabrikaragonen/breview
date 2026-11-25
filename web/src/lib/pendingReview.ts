import type { Review } from "../types";
import type { PendingComment, ReviewEvent, SubmitPayload } from "../types/review";
import { parsePatch } from "./sectionLines";
import { readStorage, removeStorage, writeStorage } from "../hooks/storage";

/** Pure logic of the pending review: the comments a reviewer collects before submitting. */

// ---- the diff, as far as comments need it ----

/** The commentable lines of one file at the PR head: text by line number, per side. Context lines exist on both sides. */
export interface FileLines {
  left: Map<number, string>;
  right: Map<number, string>;
}
export type DiffIndex = Map<string, FileLines>;

export function fileLines(patch: string): FileLines {
  const out: FileLines = { left: new Map(), right: new Map() };
  for (const e of parsePatch(patch)) {
    if (e.old !== null) out.left.set(e.old, e.text);
    if (e.new !== null) out.right.set(e.new, e.text);
  }
  return out;
}

/** Every changed file of the review that has a textual patch, by (new) path. */
export function buildDiffIndex(review: Pick<Review, "nodes" | "otherFiles" | "pipelines">): DiffIndex {
  const idx: DiffIndex = new Map();
  const add = (f: { path: string; patch: string; binary: boolean } | undefined | null) => {
    if (f && !f.binary && f.patch && !idx.has(f.path)) idx.set(f.path, fileLines(f.patch));
  };
  for (const n of review.nodes) n.files.forEach(add);
  review.otherFiles.forEach(add);
  for (const p of review.pipelines) add(p.definitionFile);
  return idx;
}

export const lineText = (idx: DiffIndex, path: string, side: "LEFT" | "RIGHT", line: number): string | undefined => {
  const f = idx.get(path);
  return f ? (side === "LEFT" ? f.left : f.right).get(line) : undefined;
};

// ---- state transitions ----

export type PendingAction =
  | { type: "add"; comment: PendingComment }
  | { type: "edit"; id: string; body: string }
  | { type: "delete"; id: string }
  | { type: "move"; id: string; line: number; startLine?: number; anchor: string; headSha: string }
  | { type: "remove"; ids: readonly string[] };

export function pendingReducer(state: readonly PendingComment[], a: PendingAction): readonly PendingComment[] {
  switch (a.type) {
    case "add":
      return state.some((c) => c.id === a.comment.id) ? state : [...state, a.comment];
    case "edit":
      return state.map((c) => (c.id === a.id ? { ...c, body: a.body } : c));
    case "delete":
      return state.filter((c) => c.id !== a.id);
    case "remove": {
      const gone = new Set(a.ids);
      return state.filter((c) => !gone.has(c.id));
    }
    case "move":
      return state.map((c) => {
        if (c.id !== a.id) return c;
        const { startLine: _drop, ...rest } = c;
        return { ...rest, line: a.line, anchor: a.anchor, headSha: a.headSha, ...(a.startLine !== undefined ? { startLine: a.startLine } : {}) };
      });
  }
}

// ---- outdated detection ----

export interface PendingStatus {
  outdated: boolean;
  /** why, for the card: "" when it is fine */
  reason: string;
}

/**
 * A comment is outdated when its line is no longer in the diff, or when the PR head moved since it was written and the
 * line at that number is no longer the line that was commented on. On the head it was written against it is never outdated
 * (the diff it was written on is the diff in front of the reviewer).
 */
export function pendingStatus(c: PendingComment, idx: DiffIndex, head: string): PendingStatus {
  const file = idx.get(c.path);
  if (!file) return { outdated: true, reason: "outdated: file is no longer changed" };
  const text = (c.side === "LEFT" ? file.left : file.right).get(c.line);
  if (text === undefined) return { outdated: true, reason: "outdated: line changed" };
  if (c.headSha !== head && c.anchor !== "" && text !== c.anchor) return { outdated: true, reason: "outdated: line changed" };
  return { outdated: false, reason: "" };
}

/** Where the commented line is now: the line with the same text on the same side closest to the old number, or null. */
export function findAnchor(c: PendingComment, idx: DiffIndex): number | null {
  const file = idx.get(c.path);
  if (!file || c.anchor.trim() === "") return null;
  let best: number | null = null;
  for (const [n, text] of c.side === "LEFT" ? file.left : file.right) {
    if (text === c.anchor && (best === null || Math.abs(n - c.line) < Math.abs(best - c.line))) best = n;
  }
  return best;
}

// ---- submitting ----

export interface PendingItem {
  comment: PendingComment;
  status: PendingStatus;
}

export const withStatus = (comments: readonly PendingComment[], idx: DiffIndex, head: string): PendingItem[] =>
  comments.map((comment) => ({ comment, status: pendingStatus(comment, idx, head) }));

/** The request body: outdated comments are left out, an empty summary is omitted. */
export function buildSubmit(event: ReviewEvent, body: string, items: readonly PendingItem[]): SubmitPayload {
  const comments = items
    .filter((i) => !i.status.outdated)
    .map(({ comment: c }) => ({
      path: c.path,
      line: c.line,
      side: c.side,
      ...(c.startLine !== undefined && c.startLine !== c.line ? { startLine: c.startLine } : {}),
      body: c.body,
    }));
  const summary = body.trim();
  return { event, ...(summary ? { body: summary } : {}), comments };
}

/** Why the review cannot be submitted as it is ("" when it can). Mirrors the backend's validation. */
export function submitProblem(event: ReviewEvent, body: string, submittable: number, viewerDidAuthor: boolean): string {
  const empty = body.trim() === "";
  if (viewerDidAuthor && event !== "COMMENT") return "You cannot approve or request changes on your own pull request.";
  if (event === "REQUEST_CHANGES" && empty) return "A summary is required when requesting changes.";
  if (event === "COMMENT" && empty && submittable === 0) return "Write a summary or add a comment to the review.";
  if (submittable > 100) return "A review can have at most 100 comments.";
  return "";
}

// ---- persistence ----

export const pendingKey = (repo: string, number: number): string => `breview:pending:${repo}#${number}`;

const isSide = (v: unknown): v is "LEFT" | "RIGHT" => v === "LEFT" || v === "RIGHT";

function isPending(v: unknown): v is PendingComment {
  if (!v || typeof v !== "object") return false;
  const c = v as Record<string, unknown>;
  return (
    typeof c.id === "string" &&
    typeof c.path === "string" &&
    typeof c.line === "number" &&
    isSide(c.side) &&
    (c.startLine === undefined || typeof c.startLine === "number") &&
    typeof c.body === "string" &&
    typeof c.anchor === "string" &&
    typeof c.headSha === "string" &&
    typeof c.createdAt === "string"
  );
}

/** What is stored for a PR; corrupt data or unavailable storage give an empty list. Each comment remembers its own head commit. */
export function loadPending(repo: string, number: number): PendingComment[] {
  const raw = readStorage(pendingKey(repo, number));
  if (!raw) return [];
  try {
    const v: unknown = JSON.parse(raw);
    if (Array.isArray(v)) return v.filter(isPending);
  } catch {
    /* corrupt */
  }
  return [];
}

export function savePending(repo: string, number: number, comments: readonly PendingComment[]): void {
  if (comments.length === 0) removeStorage(pendingKey(repo, number));
  else writeStorage(pendingKey(repo, number), JSON.stringify(comments));
}
