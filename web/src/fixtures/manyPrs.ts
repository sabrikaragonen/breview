import type { PRState, PRSummary } from "../types";

/** Deterministic synthetic PR list used for performance testing (?mock=many). */
export function createManyPRs(repo: string, count: number): PRSummary[] {
  let seed = 7;
  const rnd = () => ((seed = (seed * 1664525 + 1013904223) % 4294967296) / 4294967296);
  const authors = ["mkaya", "jlin", "sozturk", "dpatel", "akaya", "rgomez"];
  const verbs = ["Add", "Fix", "Refactor", "Backfill", "Drop", "Rename", "Document", "Optimise"];
  const things = ["revenue mart", "events ingestion", "customer dimension", "ad spend pipeline", "orders staging", "growth funnel", "fx rates"];
  const labels = ["bug", "data-quality", "growth", "finance", "refactor"];
  const states: PRState[] = ["OPEN", "OPEN", "OPEN", "MERGED", "CLOSED"];
  const decisions = ["", "APPROVED", "CHANGES_REQUESTED", "REVIEW_REQUIRED"];
  const pick = <T,>(xs: readonly T[]): T => xs[Math.floor(rnd() * xs.length)] as T;
  return Array.from({ length: count }, (_, i) => {
    const number = 2000 - i;
    return {
      repo,
      number,
      title: `${pick(verbs)} ${pick(things)} (${repo.split("/")[1]} #${number})`,
      url: `https://github.com/${repo}/pull/${number}`,
      author: pick(authors),
      state: pick(states),
      isDraft: rnd() < 0.1,
      baseRef: "main",
      headRef: `feat/branch-${number}`,
      updatedAt: new Date(Date.now() - (i + 1) * 3_600_000 * (1 + rnd() * 3)).toISOString(),
      additions: Math.floor(rnd() * 400),
      deletions: Math.floor(rnd() * 200),
      changedFiles: 1 + Math.floor(rnd() * 20),
      reviewDecision: pick(decisions),
      labels: rnd() < 0.5 ? [] : [pick(labels)],
    };
  });
}
