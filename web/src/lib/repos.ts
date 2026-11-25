import type { RepoSummary } from "../types";

export interface RepoFilter {
  /** free text, matched against "owner/name"; whitespace-separated terms must all match */
  query: string;
  /** "" = every owner */
  owner: string;
  /** hide repositories known to have no open PRs */
  hideEmpty: boolean;
  /** never hidden by `hideEmpty` (the user starred them) */
  pinned?: ReadonlySet<string>;
  /** the repository being viewed: never hidden by `hideEmpty` */
  keep?: string;
}

/** 0 = the term starts the name, 1 = substring, 2 = letters in order (fuzzy), -1 = no match. Case-insensitive; `hay` must already be lower-cased. */
export function matchScore(hay: string, term: string): number {
  if (!term) return 0;
  const i = hay.indexOf(term);
  if (i !== -1) return i === 0 || hay[i - 1] === "/" ? 0 : 1;
  let at = 0;
  for (const ch of term) {
    at = hay.indexOf(ch, at);
    if (at === -1) return -1;
    at++;
  }
  return 2;
}

function terms(query: string): string[] {
  return query.toLowerCase().split(/\s+/).filter(Boolean);
}

/** Total score of a repo for a query (sum over terms, lower is better), or null if any term fails to match. */
export function repoScore(repo: RepoSummary, ts: readonly string[]): number | null {
  if (ts.length === 0) return 0;
  const hay = repo.nameWithOwner.toLowerCase();
  const name = repo.name.toLowerCase();
  let total = 0;
  for (const t of ts) {
    let s = matchScore(hay, t);
    if (s === -1) return null;
    // a hit in the repository name beats one that only matches the owner ("bruin" finds bruin-data/bruin before bruin-data/ingestr)
    if (name === t) s = -1;
    else if (name.startsWith(t)) s -= 0.6;
    else if (name.includes(t)) s -= 0.4;
    total += s;
  }
  return total;
}

/** Filters by owner / text / "has open PRs". With a query, better matches come first; otherwise the input order (most recently pushed) is kept. */
export function filterRepos(repos: readonly RepoSummary[], f: RepoFilter): RepoSummary[] {
  const ts = terms(f.query);
  const out: { r: RepoSummary; s: number; i: number }[] = [];
  repos.forEach((r, i) => {
    if (f.owner && r.owner !== f.owner) return;
    if (f.hideEmpty && r.openPRs === 0 && !f.pinned?.has(r.nameWithOwner) && r.nameWithOwner !== f.keep) return;
    const s = repoScore(r, ts);
    if (s === null) return;
    out.push({ r, s, i });
  });
  if (ts.length > 0) out.sort((a, b) => a.s - b.s || a.i - b.i);
  return out.map((x) => x.r);
}

export interface OwnerCount {
  owner: string;
  count: number;
}

/** Distinct owners with their repository counts: biggest first, then alphabetical. */
export function ownerCounts(repos: readonly RepoSummary[]): OwnerCount[] {
  const m = new Map<string, number>();
  for (const r of repos) m.set(r.owner, (m.get(r.owner) ?? 0) + 1);
  return [...m].map(([owner, count]) => ({ owner, count })).sort((a, b) => b.count - a.count || a.owner.localeCompare(b.owner));
}

export function sortByPushed(repos: readonly RepoSummary[]): RepoSummary[] {
  return [...repos].sort((a, b) => Date.parse(b.pushedAt) - Date.parse(a.pushedAt));
}

export type RepoRowItem = { kind: "header"; id: string; label: string; count: number } | { kind: "repo"; id: string; repo: RepoSummary };

/** Flat list for the sidebar: a "Pinned" group first (only when something is pinned), then the rest. */
export function buildRepoRows(repos: readonly RepoSummary[], pinned: ReadonlySet<string>): RepoRowItem[] {
  const pin = repos.filter((r) => pinned.has(r.nameWithOwner));
  if (pin.length === 0) return repos.map((repo) => ({ kind: "repo", id: repo.nameWithOwner, repo }));
  const rest = repos.filter((r) => !pinned.has(r.nameWithOwner));
  const rows: RepoRowItem[] = [{ kind: "header", id: "h:pinned", label: "Pinned", count: pin.length }];
  for (const repo of pin) rows.push({ kind: "repo", id: repo.nameWithOwner, repo });
  if (rest.length > 0) {
    rows.push({ kind: "header", id: "h:rest", label: "Other repositories", count: rest.length });
    for (const repo of rest) rows.push({ kind: "repo", id: repo.nameWithOwner, repo });
  }
  return rows;
}

/** A repository that is not in the list (typed in by hand or remembered from earlier): shown with an unknown PR count. */
export function externalRepo(nameWithOwner: string): RepoSummary {
  const [owner = "", name = ""] = nameWithOwner.split("/");
  return { nameWithOwner, owner, name, isPrivate: false, isFork: false, isArchived: false, description: "", pushedAt: "", openPRs: -1, viewerPermission: "" };
}

/** The visible window [start, end) of a fixed-row-height list, with `overscan` extra rows on each side. */
export function visibleRange(scrollTop: number, viewport: number, rowHeight: number, total: number, overscan = 6): [number, number] {
  const start = Math.min(total, Math.max(0, Math.floor(scrollTop / rowHeight) - overscan));
  const end = Math.min(total, Math.ceil((scrollTop + viewport) / rowHeight) + overscan);
  return [start, Math.max(start, end)];
}

/** Next selectable (repo) row index from `from` in direction `dir`, clamped; -1 when there is none. */
export function stepSelectable(rows: readonly RepoRowItem[], from: number, dir: 1 | -1): number {
  for (let i = from + dir; i >= 0 && i < rows.length; i += dir) if (rows[i]?.kind === "repo") return i;
  return -1;
}
