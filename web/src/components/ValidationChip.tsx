import type { Review } from "../types";
import type { PlacedIssue } from "../lib/validation";
import { allIssues, failedPipelines, summaryChip } from "../lib/validation";
import { Popover } from "./Popover";

interface Props {
  review: Review;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** go to the asset (or the pipeline definition) an issue belongs to */
  onJump: (issue: PlacedIssue) => void;
  /** a pipeline that cannot be jumped to (no node) still shows its name */
  pipelineName: (id: string) => string;
}

/** The "2 new errors" chip of the top bar and its popover listing every issue. */
export function ValidationChip({ review, open, onOpenChange, onJump, pipelineName }: Props) {
  const chip = summaryChip(review.summary.validation);
  if (!chip) return null;
  const issues = allIssues(review.validation);
  const failed = failedPipelines(review.validation);
  const nodes = new Map(review.nodes.map((n) => [n.id, n]));
  const label = failed.length > 0 && chip.tone === "clean" ? "Validation failed to run" : chip.label;
  const tone = failed.length > 0 && chip.tone === "clean" ? "existing" : chip.tone;
  return (
    <Popover
      open={open}
      onOpenChange={onOpenChange}
      label="Validation results"
      align="right"
      trigger={(p) => (
        <button type="button" className={`chip chip-btn vchip vchip-${tone}`} title="`bruin validate` results, compared with the base of the PR" {...p}>
          {label}
        </button>
      )}
    >
      <div className="pop-head">
        <b>Validation</b>
        <span className="muted small">bruin validate, new = not present on the base</span>
      </div>
      <div className="pop-body">
        {failed.map((p) => (
          <div key={p.pipelineId} className="vfail" role="alert">
            <b>⚠ Validation could not run for {pipelineName(p.pipelineId)}</b>
            <div className="mono small">{p.error}</div>
          </div>
        ))}
        {issues.length === 0 && failed.length === 0 && <p className="muted small pop-empty">No issues found.</p>}
        <ul className="vlist">
          {issues.map((i, idx) => {
            const node = i.nodeId ? nodes.get(i.nodeId) : undefined;
            const target = node?.name ?? `${pipelineName(i.pipelineId)} (pipeline)`;
            return (
              <li key={idx} className={`vissue v-${i.severity}${i.isNew ? " is-new" : " is-old"}`}>
                <span className="vsev" aria-label={i.severity}>
                  {i.severity === "error" ? "✕" : "▲"}
                </span>
                <button type="button" className="vitem" onClick={() => onJump(i)} title={i.nodeId ? "Show this asset" : "Show the pipeline definition"}>
                  <span className="vtarget mono">{target}</span>
                  <span className="vmsg">{i.message}</span>
                  <span className="vmeta">
                    <span className="mono small">{i.rule}</span>
                    <span className={`vnew${i.isNew ? "" : " old"}`}>{i.isNew ? "New" : "Pre-existing"}</span>
                  </span>
                </button>
              </li>
            );
          })}
        </ul>
      </div>
    </Popover>
  );
}
