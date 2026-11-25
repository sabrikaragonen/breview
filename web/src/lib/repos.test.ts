import { describe, expect, it } from "vitest";
import type { RepoSummary } from "../types";
import { buildRepoRows, externalRepo, filterRepos, matchScore, ownerCounts, sortByPushed, stepSelectable, visibleRange } from "./repos";

const mk = (nameWithOwner: string, openPRs: number, pushedAt = "2026-01-01T00:00:00Z"): RepoSummary => {
  const [owner = "", name = ""] = nameWithOwner.split("/");
  return { nameWithOwner, owner, name, isPrivate: false, isFork: false, isArchived: false, description: "", pushedAt, openPRs, viewerPermission: "WRITE" };
};
const repos = [mk("acme/data-platform", 7), mk("acme/web", 0), mk("bruin-data/bruin", 12), mk("bruin-data/ingestr", 3), mk("mkaya/dotfiles", 0)];
const base = { query: "", owner: "", hideEmpty: false };

describe("matchScore", () => {
  it("ranks name-start, substring and fuzzy matches", () => {
    expect(matchScore("acme/data-platform", "data")).toBe(0);
    expect(matchScore("acme/data-platform", "plat")).toBe(1);
    expect(matchScore("acme/data-platform", "dtpl")).toBe(2);
    expect(matchScore("acme/data-platform", "zzz")).toBe(-1);
    expect(matchScore("acme/data-platform", "")).toBe(0);
  });
});

describe("filterRepos", () => {
  it("keeps the input order without a query", () => {
    expect(filterRepos(repos, base).map((r) => r.name)).toEqual(["data-platform", "web", "bruin", "ingestr", "dotfiles"]);
  });
  it("filters by owner or name, case-insensitively, best match first", () => {
    expect(filterRepos(repos, { ...base, query: "BRUIN" }).map((r) => r.nameWithOwner)).toEqual(["bruin-data/bruin", "bruin-data/ingestr"]);
    expect(filterRepos(repos, { ...base, query: "ingestr" }).map((r) => r.name)).toEqual(["ingestr"]);
    // "a" starts acme (score 0) before being a mere substring elsewhere
    expect(filterRepos(repos, { ...base, query: "dot" })[0]?.name).toBe("dotfiles");
  });
  it("ranks a name hit above an owner-only hit", () => {
    const r = [mk("bruin-data/ingestr", 1), mk("x/bruin-cloud", 1), mk("bruin-data/bruin", 1)];
    expect(filterRepos(r, { ...base, query: "bruin" }).map((x) => x.nameWithOwner)).toEqual(["bruin-data/bruin", "x/bruin-cloud", "bruin-data/ingestr"]);
  });
  it("requires every term", () => {
    expect(filterRepos(repos, { ...base, query: "acme web" }).map((r) => r.name)).toEqual(["web"]);
    expect(filterRepos(repos, { ...base, query: "acme bruin" })).toEqual([]);
  });
  it("filters by owner", () => {
    expect(filterRepos(repos, { ...base, owner: "bruin-data" }).map((r) => r.name)).toEqual(["bruin", "ingestr"]);
  });
  it("hides repos without open PRs, except pinned, the current one and unknown counts", () => {
    expect(filterRepos(repos, { ...base, hideEmpty: true }).map((r) => r.name)).toEqual(["data-platform", "bruin", "ingestr"]);
    expect(filterRepos(repos, { ...base, hideEmpty: true, pinned: new Set(["mkaya/dotfiles"]), keep: "acme/web" }).map((r) => r.name)).toEqual(["data-platform", "web", "bruin", "ingestr", "dotfiles"]);
    expect(filterRepos([externalRepo("x/y")], { ...base, hideEmpty: true })).toHaveLength(1);
  });
});

describe("ownerCounts", () => {
  it("counts distinct owners, biggest first then alphabetical", () => {
    expect(ownerCounts(repos)).toEqual([
      { owner: "acme", count: 2 },
      { owner: "bruin-data", count: 2 },
      { owner: "mkaya", count: 1 },
    ]);
  });
});

describe("sortByPushed", () => {
  it("puts the newest push first without mutating", () => {
    const a = [mk("a/old", 1, "2020-01-01T00:00:00Z"), mk("a/new", 1, "2026-01-01T00:00:00Z")];
    expect(sortByPushed(a).map((r) => r.name)).toEqual(["new", "old"]);
    expect(a[0]?.name).toBe("old");
  });
});

describe("buildRepoRows", () => {
  it("has no headers without pins", () => {
    expect(buildRepoRows(repos, new Set()).every((r) => r.kind === "repo")).toBe(true);
  });
  it("puts pinned first under headers", () => {
    const rows = buildRepoRows(repos, new Set(["bruin-data/bruin"]));
    expect(rows.map((r) => (r.kind === "header" ? `#${r.label}` : r.repo.name))).toEqual(["#Pinned", "bruin", "#Other repositories", "data-platform", "web", "ingestr", "dotfiles"]);
  });
  it("omits the second header when everything is pinned", () => {
    const rows = buildRepoRows([repos[0] as RepoSummary], new Set(["acme/data-platform"]));
    expect(rows.map((r) => r.kind)).toEqual(["header", "repo"]);
  });
});

describe("windowing", () => {
  it("computes the visible range with overscan and clamps", () => {
    expect(visibleRange(0, 300, 30, 1000, 2)).toEqual([0, 12]);
    expect(visibleRange(3000, 300, 30, 1000, 2)).toEqual([98, 112]);
    expect(visibleRange(99_999, 300, 30, 10, 2)).toEqual([10, 10]);
    expect(visibleRange(0, 300, 30, 0)).toEqual([0, 0]);
  });
  it("steps over headers", () => {
    const rows = buildRepoRows(repos, new Set(["acme/web"]));
    expect(stepSelectable(rows, 1, 1)).toBe(3);
    expect(stepSelectable(rows, 3, -1)).toBe(1);
    expect(stepSelectable(rows, 1, -1)).toBe(-1);
    expect(stepSelectable(rows, rows.length - 1, 1)).toBe(-1);
  });
});
