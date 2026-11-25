import { readStorage, removeStorage, writeStorage } from "../hooks/storage";
import type { PRRef } from "../types";

/** Where a composer's unsent text is kept: per PR and per target (the PR itself, one thread's reply, one diff line). */
export type DraftTarget = { kind: "pr" } | { kind: "reply"; threadId: string } | { kind: "line"; path: string; side: "LEFT" | "RIGHT"; line: number };

export function draftKey(ref: PRRef, t: DraftTarget): string {
  const target = t.kind === "pr" ? "pr" : t.kind === "reply" ? `reply:${t.threadId}` : `line:${t.path}:${t.side}:${t.line}`;
  return `breview:draft:${ref.repo}#${ref.number}:${target}`;
}

/** The summary box of the review dialog. */
export const reviewDraftKey = (ref: PRRef): string => `breview:draft:${ref.repo}#${ref.number}:review`;

export const readDraft = (key: string): string => readStorage(key) ?? "";

/** An empty draft is removed rather than stored. */
export function writeDraft(key: string, text: string): void {
  if (text.trim() === "") removeStorage(key);
  else writeStorage(key, text);
}

export const clearDraft = (key: string): void => removeStorage(key);
