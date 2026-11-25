/** Column-level review data (additive and optional; older cached reviews lack all of it). */

export interface ColumnSource {
  nodeId: string | null;
  asset: string;
  column: string;
}

export interface ColumnFieldChange {
  field: string;
  before: unknown;
  after: unknown;
}

export type ColumnStatus = "added" | "removed" | "modified" | "unchanged";

export interface ColumnView {
  name: string;
  type: string;
  description: string;
  primaryKey: boolean;
  checks: string[];
  status: ColumnStatus;
  changes?: ColumnFieldChange[];
  /** present in the asset's `columns:` block */
  declared: boolean;
  /** known output of the query, when lineage can tell */
  produced?: boolean;
  /** bruin's guess from the query; only set when `type` is empty */
  inferredType?: string;
  sources?: ColumnSource[];
  /** heuristic: same name, one upstream source (a same-name transformation is not detectable) */
  passthrough?: boolean;
  renamedFrom?: string;
  renamedTo?: string;
}

export type ColumnChangeKind = "removed" | "type-changed" | "renamed";

export interface ColumnAffected {
  nodeId: string;
  columns: string[];
  direct: boolean;
}

export interface ColumnImpact {
  nodeId: string;
  column: string;
  change: ColumnChangeKind;
  before?: string;
  after?: string;
  /** renames are inferred */
  probable?: boolean;
  affected: ColumnAffected[];
  /** downstream assets without column lineage: they may use the column too */
  unverified?: string[];
}

export interface BreakingReason {
  fromNodeId: string;
  column: string;
  change: ColumnChangeKind;
}

export interface DocIssue {
  column: string;
  kind: "undeclared" | "missing-description" | "missing-type";
  severity: "warning" | "info";
  reason: string;
  suggestion?: string;
  suggestedType?: string;
}

export type ImpactLevel = "column" | "none-detected" | "unknown";

/** Fields added to AssetNode. */
export interface NodeColumns {
  columns?: ColumnView[];
  columnLineage?: "known" | "unknown";
  breaking?: { reasons: BreakingReason[] };
  impactLevel?: ImpactLevel;
  docIssues?: DocIssue[];
  preExistingUndocumented?: number;
}

/** Fields added to Review. */
export interface ReviewColumns {
  columnImpacts?: ColumnImpact[];
  columnLineage?: { available: boolean; reason?: string };
}
