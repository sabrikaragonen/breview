import type { AssetNode, Review } from "../types";
import type { NodeIssues, PipelineValidation, ValidationIssue, ValidationSummary } from "../types/validation";

const plural = (n: number, word: string): string => `${n} ${word}${n === 1 ? "" : "s"}`;

export type ChipTone = "new-error" | "new-warning" | "existing" | "clean";

export interface SummaryChip {
  tone: ChipTone;
  label: string;
}

/** The top bar chip: new errors first, then new warnings, then what was already there; "OK" when nothing was found. */
export function summaryChip(s: ValidationSummary | undefined): SummaryChip | null {
  if (!s) return null;
  if (s.newErrors > 0) return { tone: "new-error", label: plural(s.newErrors, "new error") };
  if (s.newWarnings > 0) return { tone: "new-warning", label: plural(s.newWarnings, "new warning") };
  const existing = s.errors + s.warnings;
  if (existing > 0) return { tone: "existing", label: `${plural(existing, "existing issue")}` };
  return { tone: "clean", label: "Validation OK" };
}

export interface BadgePart {
  kind: "error" | "warning";
  count: number;
  /** how many of them are new on this PR */
  newCount: number;
}

/** What a graph card shows: one part per severity present. Empty when the asset has no issues. */
export function badgeParts(i: NodeIssues | undefined): BadgePart[] {
  if (!i) return [];
  const out: BadgePart[] = [];
  if (i.errors > 0) out.push({ kind: "error", count: i.errors, newCount: i.newErrors });
  if (i.warnings > 0) out.push({ kind: "warning", count: i.warnings, newCount: i.newWarnings });
  return out;
}

export function badgeTitle(parts: BadgePart[]): string {
  return parts
    .map((p) => {
      const base = plural(p.count, p.kind);
      if (p.newCount === 0) return `${base}, already present before this PR`;
      return p.newCount === p.count ? `${base}, new in this PR` : `${base}, ${p.newCount} new in this PR`;
    })
    .join("; ");
}

export const hasIssues = (n: AssetNode): boolean => (n.issues?.errors ?? 0) + (n.issues?.warnings ?? 0) > 0;

export function countWithIssues(nodes: readonly AssetNode[]): number {
  return nodes.filter(hasIssues).length;
}

export type PlacedIssue = ValidationIssue & { pipelineId: string };

/** Issues of one asset, in the order the backend sent them (new first, errors first). */
export function issuesForNode(v: Review["validation"], nodeId: string): ValidationIssue[] {
  if (!v) return [];
  return v.pipelines.flatMap((p) => p.issues.filter((i) => i.nodeId === nodeId));
}

export interface PipelineIssueInfo {
  /** issues that belong to no asset */
  issues: ValidationIssue[];
  error?: string;
  baseError?: string;
  /** every issue of the pipeline, for the header counts */
  total: NodeIssues;
}

export function pipelineInfo(p: PipelineValidation): PipelineIssueInfo {
  const total: NodeIssues = { errors: 0, warnings: 0, newErrors: 0, newWarnings: 0 };
  for (const i of p.issues) {
    if (i.severity === "error") {
      total.errors++;
      if (i.isNew) total.newErrors++;
    } else {
      total.warnings++;
      if (i.isNew) total.newWarnings++;
    }
  }
  return { issues: p.issues.filter((i) => i.nodeId === null), ...(p.error ? { error: p.error } : {}), ...(p.baseError ? { baseError: p.baseError } : {}), total };
}

/** Pipeline id -> what the pipeline group header shows. Only pipelines with something to say are present. */
export function pipelineHeaders(v: Review["validation"]): Map<string, PipelineIssueInfo> {
  const m = new Map<string, PipelineIssueInfo>();
  for (const p of v?.pipelines ?? []) {
    const info = pipelineInfo(p);
    if (info.issues.length > 0 || info.error) m.set(p.pipelineId, info);
  }
  return m;
}

/** Every issue for the top bar popover: new before existing, errors before warnings, grouped by pipeline order. */
export function allIssues(v: Review["validation"]): PlacedIssue[] {
  const out = (v?.pipelines ?? []).flatMap((p) => p.issues.map((i) => ({ ...i, pipelineId: p.pipelineId })));
  const rank = (i: ValidationIssue): number => (i.isNew ? 0 : 2) + (i.severity === "error" ? 0 : 1);
  return out.map((i, idx) => ({ i, idx })).sort((a, b) => rank(a.i) - rank(b.i) || a.idx - b.idx).map((x) => x.i);
}

export function failedPipelines(v: Review["validation"]): PipelineValidation[] {
  return (v?.pipelines ?? []).filter((p) => p.error);
}

/** The "Only with issues" filter: ids of every asset with an issue, optionally within one pipeline. */
export function nodesWithIssues(nodes: readonly AssetNode[], pipelineId: string | null): Set<string> {
  return new Set(nodes.filter((n) => hasIssues(n) && (pipelineId === null || n.pipelineId === pipelineId)).map((n) => n.id));
}
