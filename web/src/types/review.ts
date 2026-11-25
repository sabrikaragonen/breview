import type { Thread } from "../types";

export type ReviewEvent = "APPROVE" | "REQUEST_CHANGES" | "COMMENT";

/** An inline comment kept locally until the review is submitted. */
export interface PendingComment {
  id: string;
  path: string;
  line: number;
  side: "LEFT" | "RIGHT";
  /** first line of a multi-line comment (`line` is the last) */
  startLine?: number;
  body: string;
  /** the text of the commented line when it was written; how a moved line is found again after the PR changed */
  anchor: string;
  /** the PR head commit the comment was written against */
  headSha: string;
  createdAt: string;
}

/** One inline comment of the POST /api/review/submit body. */
export interface SubmitComment {
  path: string;
  line: number;
  side: "LEFT" | "RIGHT";
  startLine?: number;
  body: string;
}

export interface SubmitPayload {
  event: ReviewEvent;
  body?: string;
  comments: SubmitComment[];
}

/** The answer of POST /api/review/submit. */
export interface ReviewResult {
  url: string;
  state: "APPROVED" | "CHANGES_REQUESTED" | "COMMENTED";
  threads: Thread[];
}
