import { describe, expect, it } from "vitest";
import type { PRSummary } from "../types";
import { groupByRepo } from "./prGroups";

const pr = (repo: string, number: number, updatedAt: string): PRSummary => ({
  repo, number, title: "t", url: "", author: "a", state: "OPEN", isDraft: false, baseRef: "main", headRef: "h", updatedAt, additions: 0, deletions: 0, changedFiles: 1, reviewDecision: "", labels: [],
});

describe("groupByRepo", () => {
  it("groups, orders groups by newest PR and keeps the order inside", () => {
    const g = groupByRepo([pr("a/x", 1, "2026-01-03T00:00:00Z"), pr("b/y", 2, "2026-01-04T00:00:00Z"), pr("a/x", 3, "2026-01-02T00:00:00Z")]);
    expect(g.map((x) => x.repo)).toEqual(["b/y", "a/x"]);
    expect(g[1]?.prs.map((p) => p.number)).toEqual([1, 3]);
  });
  it("is empty for no PRs", () => expect(groupByRepo([])).toEqual([]));
});
