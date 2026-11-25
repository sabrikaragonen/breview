import type { NodeColumns, ReviewColumns } from "./types/columns";
import type { Rendered } from "./types/rendered";
import type { NodeIssues, Validation, ValidationSummary } from "./types/validation";

export type Status = "added" | "removed" | "modified" | "unchanged";

export interface PRInfo {
  number: number;
  title: string;
  url: string;
  author: string;
  repo: string;
  state: string;
  body: string;
  baseRef: string;
  headRef: string;
  baseSha: string;
  headSha: string;
  mergeBaseSha: string;
}

export interface Summary {
  assets: { added: number; removed: number; modified: number; impacted: number; renderedOnly?: number };
  filesChanged: number;
  validation?: ValidationSummary;
}

export interface FileDiff {
  path: string;
  oldPath?: string;
  status: "added" | "removed" | "modified" | "renamed";
  patch: string;
  binary: boolean;
  additions: number;
  deletions: number;
  /** Only for asset files with an embedded @bruin block: order is code first, then definition; a section is present only if it has changes. */
  sections?: DiffSection[];
  /** short hash of the change that stays the same while this item's diff does (absent in reviews cached by older versions) */
  fingerprint?: string;
}

export interface DiffSection {
  kind: "definition" | "code";
  /** A complete, valid unified diff for the same file containing only this section's changes. */
  patch: string;
  additions: number;
  deletions: number;
}

export interface Pipeline {
  id: string;
  name: string;
  path: string;
  status: Status;
  definitionFile?: FileDiff;
  parseErrors?: { base?: string; head?: string };
}

export interface AssetInfo {
  description: string;
  connection: string;
  owner: string;
  materialization: string;
  columns: number;
  checks: number;
  upstreams: string[];
}

export interface FieldChange {
  field: string;
  before: unknown;
  after: unknown;
}

export interface ColumnInfo {
  name: string;
  type: string;
  description: string;
  checks: string[];
}

export interface AssetChanges {
  fields: FieldChange[];
  columns: {
    added: ColumnInfo[];
    removed: ColumnInfo[];
    modified: { name: string; fields: FieldChange[] }[];
  };
  customChecks: { added: string[]; removed: string[]; modified: string[] };
  upstreams: { added: string[]; removed: string[] };
}

export interface AssetNode extends NodeColumns {
  id: string;
  name: string;
  pipelineId: string | null;
  type: string;
  status: Status;
  impacted: boolean;
  external: boolean;
  path?: string;
  files: FileDiff[];
  changes?: AssetChanges;
  before?: AssetInfo;
  after?: AssetInfo;
  /** rendered-SQL diff; absent for older cached reviews and for assets that needed no rendering */
  rendered?: Rendered;
  /** the asset file did not change (status stays "unchanged") but its rendered query did */
  renderedOnly?: boolean;
  /** `bruin validate` counts for this asset */
  issues?: NodeIssues;
  /** changed and impacted assets only; see FileDiff.fingerprint */
  fingerprint?: string;
}

export interface Edge {
  id: string;
  source: string;
  target: string;
  status: "added" | "removed" | "unchanged";
}

export interface Review extends ReviewColumns {
  pr: PRInfo;
  summary: Summary;
  pipelines: Pipeline[];
  nodes: AssetNode[];
  edges: Edge[];
  otherFiles: FileDiff[];
  validation?: Validation;
}

export type ScopeMode = "neighbours" | "changed" | "full";

export interface PRRef {
  repo: string;
  number: number;
}

export type PRState = "OPEN" | "MERGED" | "CLOSED";
export type PRStateFilter = "open" | "merged" | "closed" | "all";

export interface PRSummary {
  /** "owner/name"; every PR list response carries it */
  repo: string;
  number: number;
  title: string;
  url: string;
  author: string;
  state: PRState;
  isDraft: boolean;
  baseRef: string;
  headRef: string;
  updatedAt: string;
  additions: number;
  deletions: number;
  changedFiles: number;
  reviewDecision: string;
  labels: string[];
}

/** Cross-repository PR views. The value is also the `scope` of GET /api/search/prs. */
export type ViewId = "review-requested" | "authored" | "involved" | "all";

/** One repository from GET /api/repos. `openPRs` is -1 for a repository that is not in the list (typed in by hand), i.e. unknown. */
export interface RepoSummary {
  nameWithOwner: string;
  owner: string;
  name: string;
  isPrivate: boolean;
  isFork: boolean;
  isArchived: boolean;
  description: string;
  pushedAt: string;
  openPRs: number;
  viewerPermission: string;
}

export interface ReposResult {
  viewer: string;
  repos: RepoSummary[];
  truncated: boolean;
  /** when the list was read from GitHub */
  fetchedAt?: string;
  /** an older saved list, served while the server reads a fresh one */
  stale?: boolean;
}

export interface SearchParams {
  scope: ViewId;
  state: PRStateFilter;
  q: string;
  limit: number;
}

export interface SearchResult {
  prs: PRSummary[];
  truncated: boolean;
  scope: string;
}

export interface AppConfig {
  defaultRepo: string;
  local: boolean;
  initial?: PRRef;
  /** GitHub login of the current user; "" or absent when unknown */
  viewer?: string;
  /** breview build version; absent on older backends */
  version?: string;
}

export interface ReviewStatus {
  state: "idle" | "running" | "done" | "error";
  message: string;
  log: string[];
}

// ---- conversation (PR description, timeline comments, inline review threads) ----

export type ReviewVerdict = "APPROVED" | "CHANGES_REQUESTED" | "COMMENTED" | "DISMISSED" | "PENDING";

export interface Comment {
  id: string;
  kind: "comment" | "review" | "inline";
  author: string;
  isBot: boolean;
  avatarUrl: string;
  createdAt: string;
  url: string;
  /** GitHub-rendered HTML; may be "" for a bare approval. Always sanitise before rendering. */
  html: string;
  reviewState?: ReviewVerdict;
}

export interface Thread {
  id: string;
  path: string;
  line: number | null;
  startLine: number | null;
  side: "LEFT" | "RIGHT";
  isResolved: boolean;
  isOutdated: boolean;
  diffHunk: string;
  /** never empty */
  comments: Comment[];
}

export interface Conversation {
  description: { html: string; author: string; createdAt: string };
  comments: Comment[];
  threads: Thread[];
  truncated: boolean;
  /** the signed-in user wrote the PR: GitHub refuses their approval or change request (additive; older backends omit it) */
  viewerDidAuthor?: boolean;
  /** the signed-in user's latest submitted review of the PR, if any (additive) */
  viewerLatestReview?: { state: ReviewVerdict; submittedAt: string; url: string };
}
