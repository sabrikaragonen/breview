/** What the reviewer has marked as viewed, per item (asset node id or file card id). */
export interface ViewedEntry {
  /** the item's fingerprint when it was marked viewed */
  fingerprint: string;
  /** epoch ms */
  viewedAt: number;
  /** the PR head commit that was open when it was marked viewed */
  headSha: string;
}
export type ViewedMap = Record<string, ViewedEntry>;

/** viewed: seen and unchanged since; updated: seen, but its fingerprint differs now; new: never marked. */
export type ItemState = "viewed" | "updated" | "new";

/** The toolbar filter: everything, new + updated, or what changed since the last visit. */
export type ItemFilter = "all" | "unreviewed" | "updated";

/** The PR as the reviewer last left it. */
export interface VisitRecord {
  headSha: string;
  /** epoch ms of the visit */
  at: number;
  /** item id -> fingerprint at that head, for every changed item */
  fingerprints: Record<string, string>;
}

/** One commit of GET /api/commits. */
export interface CommitInfo {
  sha: string;
  shortSha: string;
  message: string;
  author: string;
  committedAt: string;
}

/** Why an interdiff or commit listing is unavailable: the old commit is gone, or the branch history no longer contains it. */
export type HistoryProblem = "commit_not_found" | "history_rewritten";
