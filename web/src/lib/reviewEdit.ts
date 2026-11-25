import type { Conversation } from "../types";
import type { ReviewResult } from "../types/review";
import { addThread } from "./conversationEdit";

/** Splices a submitted review into the loaded conversation: its threads, and the viewer's latest review state. */
export function applyReview(c: Conversation, result: ReviewResult, submittedAt: string): Conversation {
  const withThreads = result.threads.reduce(addThread, c);
  return { ...withThreads, viewerLatestReview: { state: result.state, submittedAt, url: result.url } };
}

/** "You approved" and friends; null for a state that is not shown (dismissed, pending). */
export function viewerReviewLabel(state: string): string | null {
  switch (state) {
    case "APPROVED":
      return "You approved";
    case "CHANGES_REQUESTED":
      return "You requested changes";
    case "COMMENTED":
      return "You commented";
    default:
      return null;
  }
}
