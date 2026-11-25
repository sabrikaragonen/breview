import type { ViewId } from "../types";

export type LandingTarget = { kind: "view"; view: ViewId } | { kind: "repo"; repo: string } | { kind: "none" };

export type CountPhase = { phase: "idle" | "loading" | "error" } | { phase: "ready"; count: number };

/** How long the landing page waits for "Review requested" before giving up on it. */
export const LANDING_WAIT_MS = 2500;

/**
 * Picks the page shown at "/": Review requested when it has anything, else the configured default repo, else All open PRs.
 * When the review-requested query fails or is too slow, the default repo (or, without one, an empty picker). Returns null while undecided.
 */
export function decideLanding(rr: CountPhase, defaultRepo: string, timedOut: boolean): LandingTarget | null {
  const repo: LandingTarget = defaultRepo ? { kind: "repo", repo: defaultRepo } : { kind: "none" };
  if (rr.phase === "ready") return rr.count > 0 ? { kind: "view", view: "review-requested" } : defaultRepo ? repo : { kind: "view", view: "all" };
  if (rr.phase === "error" || timedOut) return repo;
  return null;
}
