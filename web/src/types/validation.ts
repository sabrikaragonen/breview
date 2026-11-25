/** `bruin validate` results, additive fields of the Review (absent in older cached reviews). */

export type IssueSeverity = "error" | "warning";

export interface ValidationIssue {
  severity: IssueSeverity;
  rule: string;
  message: string;
  /** the asset it belongs to; null for a pipeline-level issue */
  nodeId: string | null;
  path?: string;
  /** present on the head side but not on the base side */
  isNew: boolean;
}

export interface PipelineValidation {
  pipelineId: string;
  ranMs: number;
  /** validating the head side failed (crash, timeout, a pipeline that cannot be loaded) */
  error?: string;
  /** validating the base side failed: nothing could be called new */
  baseError?: string;
  issues: ValidationIssue[];
}

export interface Validation {
  pipelines: PipelineValidation[];
}

export interface NodeIssues {
  errors: number;
  warnings: number;
  newErrors: number;
  newWarnings: number;
}

export type ValidationSummary = NodeIssues;

/** GET /api/checks */
export type ChecksOverall = "success" | "failure" | "pending" | "neutral" | "none";

export interface Check {
  name: string;
  /** completed | in_progress | queued | waiting | requested | pending */
  status: string;
  /** empty until completed, then success | failure | cancelled | skipped | neutral | timed_out | ... */
  conclusion: string;
  url: string;
  startedAt: string;
  completedAt: string;
  workflow?: string;
  isRequired?: boolean;
}

export interface Checks {
  overall: ChecksOverall;
  checks: Check[];
  mergeable?: string;
  reviewDecision?: string;
}
