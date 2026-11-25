import type { Review } from "../types";
import type { NodeIssues, PipelineValidation, ValidationIssue } from "../types/validation";

type Spec = Omit<ValidationIssue, "nodeId" | "path"> & { asset: string | null };

const err = (asset: string | null, rule: string, message: string, isNew: boolean): Spec => ({ severity: "error", rule, message, asset, isNew });
const warn = (asset: string | null, rule: string, message: string, isNew: boolean): Spec => ({ severity: "warning", rule, message, asset, isNew });

const ECOMMERCE: Spec[] = [
  err("raw.refunds", "dependency-exists", "Dependency 'raw.refund_events' does not exist", true),
  warn("raw.refunds", "used-tables-in-depends", "There are some tables that are referenced in the query but not included in the 'depends' list. (staging.orders)", true),
  err("marts.daily_revenue", "dependency-exists", "Dependency 'marts.fx_rates_daily' does not exist", true),
  err("marts.daily_revenue", "valid-time-interval", "start date 2026-11-25 00:00:00 +0000 UTC is after end date 2026-11-23 23:59:59 +0000 UTC for asset marts.daily_revenue", false),
  warn("staging.orders", "used-tables-in-depends", "There are some tables that are referenced in the query but not included in the 'depends' list. (raw.customers)", false),
  warn("staging.orders", "validate", "failed to get missing dependencies: failed to render the query before parsing the SQL", true),
  err("staging.sessions", "dependency-exists", "Dependency 'ga4.sessions_v1' does not exist", false),
  warn("marts.customer_ltv", "script-hooks-unsupported", "Hooks are currently supported only for SQL assets. Hooks defined on Python assets are ignored during execution.", false),
  err(null, "acyclic-pipeline", "The pipeline has a cycle with dependencies, make sure there are no cyclic dependencies (marts.refund_rate ➜ staging.refunds, staging.refunds ➜ marts.refund_rate)", true),
];

function counts(issues: ValidationIssue[]): NodeIssues {
  const c: NodeIssues = { errors: 0, warnings: 0, newErrors: 0, newWarnings: 0 };
  for (const i of issues) {
    if (i.severity === "error") {
      c.errors++;
      if (i.isNew) c.newErrors++;
    } else {
      c.warnings++;
      if (i.isNew) c.newWarnings++;
    }
  }
  return c;
}

/**
 * Adds `bruin validate` results to a mock review: new and pre-existing errors and warnings on assets, a
 * pipeline-level issue, and a pipeline whose validation crashed. `?mockvalidation=clean` reports no issues,
 * `?mockvalidation=none` leaves the review as an older backend would (no validation fields).
 */
export function withMockValidation(review: Review, mode: string | null): Review {
  if (mode === "none" || review.pipelines.length === 0) return review;
  const byName = new Map(review.nodes.map((n) => [n.name, n]));
  const specs = mode === "clean" ? [] : ECOMMERCE;
  const placed: ValidationIssue[] = specs.flatMap((s) => {
    const node = s.asset ? byName.get(s.asset) : undefined;
    if (s.asset && !node) return [];
    return [{ severity: s.severity, rule: s.rule, message: s.message, nodeId: node?.id ?? null, ...(node?.path ? { path: node.path } : {}), isNew: s.isNew }];
  });
  const rank = (i: ValidationIssue): number => (i.isNew ? 0 : 2) + (i.severity === "error" ? 0 : 1);
  placed.sort((a, b) => rank(a) - rank(b));

  const first = review.pipelines[0];
  const pipelines: PipelineValidation[] = first ? [{ pipelineId: first.id, ranMs: 240, issues: placed }] : [];
  const second = review.pipelines[1];
  if (second && mode !== "clean") pipelines.push({ pipelineId: second.id, ranMs: 30_004, error: "bruin validate timed out after 30s", issues: [] });
  else if (second) pipelines.push({ pipelineId: second.id, ranMs: 90, issues: [] });

  const perNode = new Map<string, ValidationIssue[]>();
  for (const i of placed) if (i.nodeId) perNode.set(i.nodeId, [...(perNode.get(i.nodeId) ?? []), i]);
  return {
    ...review,
    nodes: review.nodes.map((n) => (perNode.has(n.id) ? { ...n, issues: counts(perNode.get(n.id) ?? []) } : n)),
    summary: { ...review.summary, validation: counts(placed) },
    validation: { pipelines },
  };
}
