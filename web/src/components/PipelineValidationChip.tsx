import type { PipelineIssueInfo } from "../lib/validation";

/** In a pipeline group header: pipeline-level validation issues (no asset), or a validation that could not run. */
export function PipelineValidationChip({ info, onOpen }: { info: PipelineIssueInfo; onOpen?: (() => void) | undefined }) {
  const failed = Boolean(info.error);
  const issues = info.issues;
  const errors = issues.filter((i) => i.severity === "error").length;
  const fresh = issues.some((i) => i.isNew);
  const label = failed ? "⚠ validation failed" : `${errors > 0 ? "✕" : "▲"} ${issues.length} pipeline issue${issues.length === 1 ? "" : "s"}`;
  const title = failed ? `Validation could not run: ${info.error}` : issues.map((i) => `${i.severity}: ${i.message}`).join("\n");
  const tone = failed ? "v-warning is-new" : `${errors > 0 ? "v-error" : "v-warning"} ${fresh ? "is-new" : "is-old"}`;
  return (
    <button type="button" className={`pgroup-val nodrag nopan nokey ${tone}`} title={title} onMouseDown={(e) => e.preventDefault()} onClick={(e) => { e.stopPropagation(); onOpen?.(); }}>
      {label}
    </button>
  );
}
