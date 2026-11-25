import type { Check, Checks } from "../types/validation";

export type CheckState = "failure" | "pending" | "success" | "skipped";

/** The state a single check row shows. Cancelled and timed out count as failures, like the backend does. */
export function checkState(c: Check): CheckState {
  if (c.status !== "completed") return "pending";
  switch (c.conclusion) {
    case "success":
      return "success";
    case "skipped":
    case "neutral":
      return "skipped";
    default:
      return "failure";
  }
}

export interface Counts {
  failed: number;
  pending: number;
  passed: number;
  skipped: number;
}

export function countChecks(checks: readonly Check[]): Counts {
  const n: Counts = { failed: 0, pending: 0, passed: 0, skipped: 0 };
  for (const c of checks) {
    const s = checkState(c);
    if (s === "failure") n.failed++;
    else if (s === "pending") n.pending++;
    else if (s === "success") n.passed++;
    else n.skipped++;
  }
  return n;
}

export interface Pill {
  tone: "success" | "failure" | "pending" | "neutral" | "none";
  symbol: string;
  label: string;
}

/** The top bar pill: ✓ / ✗ / ● with the number that matters for the overall state. */
export function pillFor(c: Checks): Pill {
  const n = countChecks(c.checks);
  switch (c.overall) {
    case "failure":
      return { tone: "failure", symbol: "✗", label: `${n.failed} failing` };
    case "pending":
      return { tone: "pending", symbol: "●", label: `${n.pending} running` };
    case "success":
      return { tone: "success", symbol: "✓", label: `${n.passed} passed` };
    case "neutral":
      return { tone: "neutral", symbol: "–", label: `${n.skipped} skipped` };
    default:
      return { tone: "none", symbol: "○", label: "No checks" };
  }
}

export interface CheckGroup {
  workflow: string;
  checks: Check[];
  state: CheckState;
}

const rank: Record<CheckState, number> = { failure: 0, pending: 1, skipped: 2, success: 3 };

/** Checks grouped by workflow (checks without one under "Other"); groups with failures first, then running, then the rest. */
export function groupChecks(checks: readonly Check[]): CheckGroup[] {
  const by = new Map<string, Check[]>();
  for (const c of checks) {
    const k = c.workflow && c.workflow.trim() ? c.workflow : "Other";
    by.set(k, [...(by.get(k) ?? []), c]);
  }
  const groups = [...by].map(([workflow, list]) => {
    const sorted = [...list].sort((a, b) => rank[checkState(a)] - rank[checkState(b)] || a.name.localeCompare(b.name));
    const worst = sorted.reduce<CheckState>((w, c) => (rank[checkState(c)] < rank[w] ? checkState(c) : w), "success");
    return { workflow, checks: sorted, state: worst };
  });
  return groups.sort((a, b) => rank[a.state] - rank[b.state] || (a.workflow === "Other" ? 1 : 0) - (b.workflow === "Other" ? 1 : 0) || a.workflow.localeCompare(b.workflow));
}

/** Poll only while something is still running and the tab can be seen. */
export function shouldPoll(overall: Checks["overall"], visible: boolean): boolean {
  return overall === "pending" && visible;
}

export const POLL_MS = 30_000;

/** "1m 12s", "45s", "" when it has not started. A running check counts up to `now`. */
export function formatDuration(c: Pick<Check, "startedAt" | "completedAt">, now: number): string {
  const start = Date.parse(c.startedAt);
  if (!Number.isFinite(start)) return "";
  const endParsed = c.completedAt ? Date.parse(c.completedAt) : now;
  const end = Number.isFinite(endParsed) ? endParsed : now;
  const s = Math.max(0, Math.round((end - start) / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, "0")}s`;
  return `${Math.floor(m / 60)}h ${String(m % 60).padStart(2, "0")}m`;
}

const REVIEW_LABEL: Record<string, string> = {
  APPROVED: "Approved",
  CHANGES_REQUESTED: "Changes requested",
  REVIEW_REQUIRED: "Review required",
};
const MERGE_LABEL: Record<string, string> = { MERGEABLE: "No conflicts", CONFLICTING: "Has conflicts" };

export const reviewDecisionLabel = (d: string | undefined): string | null => (d ? (REVIEW_LABEL[d] ?? d) : null);
export const mergeableLabel = (m: string | undefined): string | null => (m ? (MERGE_LABEL[m] ?? null) : null);
