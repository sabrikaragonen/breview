import { createContext, useContext } from "react";
import type { PRRef, Thread } from "../types";

export interface Reveal {
  id: string;
  nonce: number;
  /** when it was asked for; a thread that mounts much later ignores it */
  at: number;
}

/** What the UI needs to write to the PR. Absent (null) in local mode and while the conversation is not loaded: no write affordance is shown then. */
export interface Commenting {
  ref: PRRef;
  /** GitHub login of the current user, "" when unknown */
  viewer: string;
  prUrl: string;
  /** every inline thread of the PR, for the gutter markers */
  threads: readonly Thread[];
  /** threads whose resolve/unresolve is in flight */
  busy: ReadonlySet<string>;
  reveal: Reveal | null;
  /** scroll to and expand a thread (opens the Conversation drawer when the asset panel does not show it) */
  revealThread: (threadId: string) => void;
  /** Each resolves once the comment is on GitHub and in the UI, and rejects with the backend's message. */
  postComment: (body: string) => Promise<void>;
  postThread: (target: { path: string; line: number; side: "LEFT" | "RIGHT" }, body: string) => Promise<void>;
  postReply: (threadId: string, body: string) => Promise<void>;
  /** shows a toast (the same one the writes use) */
  notify: (toast: { tone: "ok" | "error"; text: string; link?: { href: string; label: string } }, ms?: number) => void;
  /** optimistic: flips at once, rolls back with a toast if GitHub refuses */
  setResolved: (threadId: string, resolved: boolean) => void;
}

export const CommentingContext = createContext<Commenting | null>(null);
export const useCommenting = (): Commenting | null => useContext(CommentingContext);

/** The Files tab of the PR on GitHub: where a pending review can be submitted or discarded. */
export const filesTabUrl = (prUrl: string): string => `${prUrl.replace(/\/+$/, "")}/files`;
