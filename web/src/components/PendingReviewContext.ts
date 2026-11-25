import { createContext, useContext } from "react";
import type { Conversation } from "../types";
import type { ReviewEvent } from "../types/review";
import type { PendingItem } from "../lib/pendingReview";

export interface PendingReveal {
  id: string;
  nonce: number;
  /** when it was asked for; a card that mounts much later ignores it */
  at: number;
}

/** The reviewer's pending review: inline comments collected locally until the review is submitted. Absent (null) in local mode. */
export interface PendingReview {
  /** every pending comment with its outdated state, in the order they were added */
  items: readonly PendingItem[];
  /** how many would be sent (not outdated) */
  submittable: number;
  outdated: number;
  viewerDidAuthor: boolean;
  /** the viewer's latest submitted review of this PR */
  latest: Conversation["viewerLatestReview"];
  add: (target: { path: string; line: number; side: "LEFT" | "RIGHT" }, body: string) => void;
  edit: (id: string, body: string) => void;
  remove: (id: string) => void;
  /** moves an outdated comment to where its line went; false when the line cannot be found */
  reanchor: (id: string) => boolean;
  /** Submits the review. Resolves when GitHub accepted it and the UI is updated; rejects with the backend's message and leaves everything as it was. */
  submit: (event: ReviewEvent, body: string) => Promise<void>;
  reveal: PendingReveal | null;
  /** scroll to a pending card (the asset must be open for it to be in the DOM) */
  revealPending: (id: string) => void;
}

export const PendingReviewContext = createContext<PendingReview | null>(null);
export const usePendingReview = (): PendingReview | null => useContext(PendingReviewContext);
