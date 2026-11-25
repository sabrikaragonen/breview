/** Diff of the query an asset actually runs (after Jinja), base to head. See internal/model/rendered.go. */
export type RenderedStatus = "changed" | "same" | "error" | "skipped";

export interface RenderedStatement {
  status: "changed" | "same";
  /** unified diff, valid for diff2html */
  patch?: string;
  additions?: number;
  deletions?: number;
}

export interface Rendered {
  status: RenderedStatus;
  /** the rendered user query, unified diff base to head */
  patch?: string;
  additions?: number;
  deletions?: number;
  /** the final statement (query wrapped in materialization boilerplate); absent when it was not rendered */
  statement?: RenderedStatement;
  error?: { base?: string; head?: string };
  /** the asset's own files or definition changed */
  sourceChanged: boolean;
  /** changed non-asset files of the pipeline that can affect rendering (set for assets whose source did not change) */
  causes?: string[];
  /** why a "skipped" node was not rendered */
  note?: string;
  startDate?: string;
  endDate?: string;
}
