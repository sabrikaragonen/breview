import { describe, expect, it } from "vitest";
import type { AssetNode } from "../types";
import type { PipelineValidation, ValidationIssue } from "../types/validation";
import { allIssues, badgeParts, badgeTitle, countWithIssues, failedPipelines, issuesForNode, nodesWithIssues, pipelineHeaders, pipelineInfo, summaryChip } from "./validation";

const issue = (o: Partial<ValidationIssue> & Pick<ValidationIssue, "severity" | "isNew">): ValidationIssue => ({ rule: "r", message: "m", nodeId: "p::a", ...o });
const node = (id: string, pipelineId: string, issues?: AssetNode["issues"]): AssetNode => ({
  id, name: id, pipelineId, type: "", status: "unchanged", impacted: false, external: false, files: [], ...(issues ? { issues } : {}),
});

describe("summaryChip", () => {
  it("is null when validation did not run", () => expect(summaryChip(undefined)).toBeNull());
  it("puts new errors first (warnings are in the popover)", () => {
    expect(summaryChip({ errors: 3, warnings: 2, newErrors: 2, newWarnings: 1 })).toEqual({ tone: "new-error", label: "2 new errors" });
    expect(summaryChip({ errors: 1, warnings: 0, newErrors: 1, newWarnings: 0 })?.label).toBe("1 new error");
  });
  it("falls back to new warnings, then to what already existed, then to OK", () => {
    expect(summaryChip({ errors: 1, warnings: 2, newErrors: 0, newWarnings: 2 })).toEqual({ tone: "new-warning", label: "2 new warnings" });
    expect(summaryChip({ errors: 1, warnings: 2, newErrors: 0, newWarnings: 0 })).toEqual({ tone: "existing", label: "3 existing issues" });
    expect(summaryChip({ errors: 0, warnings: 1, newErrors: 0, newWarnings: 0 })?.label).toBe("1 existing issue");
    expect(summaryChip({ errors: 0, warnings: 0, newErrors: 0, newWarnings: 0 })).toEqual({ tone: "clean", label: "Validation OK" });
  });
});

describe("badgeParts", () => {
  it("has one part per severity present", () => {
    expect(badgeParts(undefined)).toEqual([]);
    expect(badgeParts({ errors: 0, warnings: 0, newErrors: 0, newWarnings: 0 })).toEqual([]);
    expect(badgeParts({ errors: 2, warnings: 1, newErrors: 1, newWarnings: 0 })).toEqual([
      { kind: "error", count: 2, newCount: 1 },
      { kind: "warning", count: 1, newCount: 0 },
    ]);
  });
  it("describes which issues are new", () => {
    expect(badgeTitle(badgeParts({ errors: 2, warnings: 1, newErrors: 2, newWarnings: 0 }))).toBe("2 errors, new in this PR; 1 warning, already present before this PR");
    expect(badgeTitle(badgeParts({ errors: 3, warnings: 0, newErrors: 1, newWarnings: 0 }))).toBe("3 errors, 1 new in this PR");
  });
});

describe("per-asset and per-pipeline derivation", () => {
  const pipelines: PipelineValidation[] = [
    { pipelineId: "p", ranMs: 1, issues: [issue({ severity: "warning", isNew: false }), issue({ severity: "error", isNew: true, nodeId: null, message: "cycle" }), issue({ severity: "error", isNew: true, nodeId: "p::b" })] },
    { pipelineId: "q", ranMs: 1, error: "timed out", issues: [] },
  ];
  const v = { pipelines };
  it("lists an asset's issues", () => {
    expect(issuesForNode(v, "p::a")).toHaveLength(1);
    expect(issuesForNode(v, "p::zzz")).toEqual([]);
    expect(issuesForNode(undefined, "p::a")).toEqual([]);
  });
  it("counts a pipeline and isolates its pipeline-level issues", () => {
    const info = pipelineInfo(pipelines[0] as PipelineValidation);
    expect(info.total).toEqual({ errors: 2, warnings: 1, newErrors: 2, newWarnings: 0 });
    expect(info.issues.map((i) => i.message)).toEqual(["cycle"]);
  });
  it("only gives headers to pipelines with a pipeline-level issue or a crash", () => {
    const h = pipelineHeaders(v);
    expect([...h.keys()]).toEqual(["p", "q"]);
    expect(h.get("q")?.error).toBe("timed out");
    expect(pipelineHeaders({ pipelines: [{ pipelineId: "x", ranMs: 1, issues: [issue({ severity: "error", isNew: true })] }] }).size).toBe(0);
    expect(pipelineHeaders(undefined).size).toBe(0);
  });
  it("lists crashed pipelines", () => expect(failedPipelines(v).map((p) => p.pipelineId)).toEqual(["q"]));
  it("orders the popover: new errors, new warnings, old errors, old warnings, stable within a class", () => {
    const list = allIssues({
      pipelines: [
        { pipelineId: "p", ranMs: 1, issues: [
          issue({ severity: "warning", isNew: false, message: "old-w" }),
          issue({ severity: "error", isNew: false, message: "old-e" }),
          issue({ severity: "warning", isNew: true, message: "new-w" }),
          issue({ severity: "error", isNew: true, message: "new-e1" }),
        ] },
        { pipelineId: "q", ranMs: 1, issues: [issue({ severity: "error", isNew: true, message: "new-e2" })] },
      ],
    });
    expect(list.map((i) => i.message)).toEqual(["new-e1", "new-e2", "new-w", "old-e", "old-w"]);
    expect(list[1]?.pipelineId).toBe("q");
  });
});

describe("Only with issues", () => {
  const nodes = [
    node("p::a", "p", { errors: 1, warnings: 0, newErrors: 0, newWarnings: 0 }),
    node("p::b", "p"),
    node("q::c", "q", { errors: 0, warnings: 2, newErrors: 0, newWarnings: 2 }),
    node("q::d", "q", { errors: 0, warnings: 0, newErrors: 0, newWarnings: 0 }),
  ];
  it("counts assets with at least one issue", () => expect(countWithIssues(nodes)).toBe(2));
  it("selects them, optionally within a pipeline", () => {
    expect([...nodesWithIssues(nodes, null)]).toEqual(["p::a", "q::c"]);
    expect([...nodesWithIssues(nodes, "q")]).toEqual(["q::c"]);
  });
});
