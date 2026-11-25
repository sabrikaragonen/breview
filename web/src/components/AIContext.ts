import { createContext, useContext } from "react";
import type { AIRun } from "../hooks/useAIRun";
import type { PRRef } from "../types";
import type { AIProviders, AIQuestion } from "../types/ai";

/** Everything the AI summary UI shares: which CLIs exist, the consent step, the whole-PR run and the review-order stepping. */
export interface AIControls {
  providers: AIProviders;
  /** at least one agent CLI is installed */
  available: boolean;
  /** the provider used for the next run */
  provider: string;
  setProvider: (id: string) => void;
  /** Asks for consent when this provider has none yet; resolves with the provider to use or null when the user backed out. */
  confirm: (preferred: string) => Promise<string | null>;
  consentOpen: boolean;
  prRef: PRRef | null;
  /** head commit of the PR the runs belong to */
  version: string;
  /** the whole-PR summary */
  pr: AIRun;
  drawerOpen: boolean;
  setDrawerOpen: (open: boolean) => void;
  /** while set, j/k step through these node ids instead of the default order */
  stepIds: string[] | null;
  setStepIds: (ids: string[] | null) => void;
  nodeName: (id: string) => string | undefined;
  /** the PR comment box can be used (a GitHub PR with its conversation loaded) */
  canComment: boolean;
  /** Pre-fills the PR comment draft with the question (never posts); `commentRequests` counts the calls so the workspace can open the box. */
  startComment: (q: AIQuestion) => void;
  commentRequests: number;
  /** The review dialog exists (a GitHub PR): offer to add a question to its summary. */
  canReview: boolean;
  /** Appends the question to the review dialog's summary draft (never submits); `reviewRequests` counts the calls so the workspace can open the dialog. */
  startReviewSummary: (q: AIQuestion) => void;
  reviewRequests: number;
}

export const AIContext = createContext<AIControls | null>(null);

/** Null when the AI summary feature is not mounted or no agent CLI is installed. */
export const useAI = (): AIControls | null => {
  const ctx = useContext(AIContext);
  return ctx && ctx.available ? ctx : null;
};

/** Always the raw context, even when no CLI is installed (the keyboard hint explains how to enable it then). */
export const useAIRaw = (): AIControls | null => useContext(AIContext);
