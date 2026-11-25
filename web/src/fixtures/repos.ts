import type { PRSummary, PRState, RepoSummary, ViewId } from "../types";
import repoJson from "./repos.json";

/** Stable small hash, so the mock data is identical on every load. */
export function hash(s: string): number {
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619);
  return h >>> 0;
}

const HOUR = 3_600_000;

/** The ~40 fixture repositories, with pushed times moved so the newest push is ~10 minutes ago. */
export function fixtureRepos(): RepoSummary[] {
  const raw = repoJson as RepoSummary[];
  const newest = Math.max(...raw.map((r) => Date.parse(r.pushedAt)));
  const shift = Date.now() - 10 * 60_000 - newest;
  return raw.map((r) => ({ ...r, pushedAt: new Date(Date.parse(r.pushedAt) + shift).toISOString() }));
}

/** Deterministic synthetic repository list for performance testing (?mock=manyrepos). The first entry is the default mock repo. */
export function createManyRepos(count: number): RepoSummary[] {
  let seed = 11;
  const rnd = () => ((seed = (seed * 1664525 + 1013904223) % 4294967296) / 4294967296);
  const owners = ["acme", "acme-labs", "bruin-data", "mkaya", "northwind", "globex", "initech", "umbrella-data", "hooli", "stark-analytics", "wayne-ent", "tyrell"];
  const a = ["data", "web", "ml", "etl", "billing", "growth", "events", "ads", "crm", "fx", "orders", "infra", "mobile", "search", "audit"];
  const b = ["platform", "service", "pipeline", "models", "dashboards", "ingest", "warehouse", "tools", "sandbox", "api", "jobs", "contracts"];
  const pick = <T,>(xs: readonly T[]): T => xs[Math.floor(rnd() * xs.length)] as T;
  const now = Date.now();
  const seen = new Set<string>(["acme/data-platform"]);
  const repos: RepoSummary[] = [
    { nameWithOwner: "acme/data-platform", owner: "acme", name: "data-platform", isPrivate: true, isFork: false, isArchived: false, description: "Core Bruin pipelines", pushedAt: new Date(now - 10 * 60_000).toISOString(), openPRs: 7, viewerPermission: "WRITE" },
  ];
  let pushed = now - 30 * 60_000;
  while (repos.length < count) {
    const owner = pick(owners);
    let name = `${pick(a)}-${pick(b)}`;
    if (seen.has(`${owner}/${name}`)) name = `${name}-${repos.length}`;
    seen.add(`${owner}/${name}`);
    pushed -= Math.floor(rnd() * 3 * HOUR) + 60_000;
    repos.push({
      nameWithOwner: `${owner}/${name}`,
      owner,
      name,
      isPrivate: rnd() < 0.6,
      isFork: rnd() < 0.08,
      isArchived: rnd() < 0.05,
      description: rnd() < 0.7 ? `${name} for ${owner}` : "",
      pushedAt: new Date(pushed).toISOString(),
      openPRs: rnd() < 0.55 ? 0 : 1 + Math.floor(rnd() * 12),
      viewerPermission: pick(["READ", "WRITE", "WRITE", "ADMIN"]),
    });
  }
  return repos;
}

/** Which cross-repo views a mock PR belongs to. */
export function mockMembership(repo: string, number: number): { mine: boolean; requested: boolean; involved: boolean } {
  const h = hash(`${repo}#${number}`);
  const mine = h % 7 === 1;
  const requested = !mine && h % 4 === 0;
  return { mine, requested, involved: mine || requested || h % 5 === 2 };
}

export function inScope(scope: ViewId, pr: PRSummary): boolean {
  if (scope === "all") return true;
  const m = mockMembership(pr.repo, pr.number);
  return scope === "authored" ? m.mine : scope === "review-requested" ? m.requested : m.involved;
}

/**
 * Spreads the base mock PR list over every repository: each repo gets exactly `openPRs` open PRs (so sidebar badges and lists agree)
 * plus a few merged/closed ones. The acme/data-platform repo keeps the original list untouched.
 */
export function mockRepoPRs(repo: RepoSummary, base: readonly PRSummary[], viewer: string): PRSummary[] {
  const name = repo.nameWithOwner;
  const retarget = (p: PRSummary, number: number, ageHours: number, state: PRState = p.state): PRSummary => ({
    ...p,
    repo: name,
    number,
    state,
    url: `https://github.com/${name}/pull/${number}`,
    updatedAt: new Date(Date.parse(p.updatedAt) - ageHours * HOUR).toISOString(),
  });
  let prs: PRSummary[];
  if (name === "acme/data-platform") {
    prs = base.map((p) => ({ ...p, repo: name }));
  } else {
    const open = base.filter((p) => p.state === "OPEN");
    const rest = base.filter((p) => p.state !== "OPEN");
    const h = hash(name);
    prs = [];
    for (let j = 0; j < Math.max(0, repo.openPRs); j++) {
      const b = open[(j + h) % open.length] as PRSummary;
      prs.push(retarget(b, 100 + (h % 400) + j * 3, (h + j * 7) % 90));
    }
    for (let j = 0; j < 3; j++) {
      const b = rest[(j + h) % rest.length] as PRSummary;
      prs.push(retarget(b, 20 + (h % 70) + j * 5, 100 + ((h >> 3) % 300)));
    }
  }
  return prs.map((p) => (mockMembership(p.repo, p.number).mine ? { ...p, author: viewer } : p)).sort((x, y) => Date.parse(y.updatedAt) - Date.parse(x.updatedAt));
}
