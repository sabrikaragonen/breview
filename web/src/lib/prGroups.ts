import type { PRSummary } from "../types";

export interface RepoGroup {
  repo: string;
  prs: PRSummary[];
}

/** Groups a (most recently updated first) PR list by repository. Groups are ordered by their newest PR; PR order inside a group is kept. */
export function groupByRepo(prs: readonly PRSummary[]): RepoGroup[] {
  const groups = new Map<string, RepoGroup>();
  for (const pr of prs) {
    const g = groups.get(pr.repo);
    if (g) g.prs.push(pr);
    else groups.set(pr.repo, { repo: pr.repo, prs: [pr] });
  }
  const newest = (g: RepoGroup) => Math.max(...g.prs.map((p) => Date.parse(p.updatedAt) || 0));
  return [...groups.values()].sort((a, b) => newest(b) - newest(a));
}
