import type { ValidationIssue } from "../types/validation";

/** The "Validation" section of the asset detail panel: this asset's issues, new ones first. */
export function ValidationSection({ issues }: { issues: ValidationIssue[] }) {
  if (issues.length === 0) return null;
  const fresh = issues.filter((i) => i.isNew).length;
  return (
    <div className="vsection">
      <div className="sec-head">
        <h4>
          Validation <span className="count">{issues.length}</span>
        </h4>
        <span className="muted small">{fresh > 0 ? `${fresh} new in this PR` : "all present before this PR"}</span>
      </div>
      <ul className="vlist">
        {issues.map((i, idx) => (
          <li key={idx} className={`vissue v-${i.severity}${i.isNew ? " is-new" : " is-old"}`}>
            <span className="vsev" aria-label={i.severity}>
              {i.severity === "error" ? "✕" : "▲"}
            </span>
            <div className="vbody">
              <div className="vmsg">{i.message}</div>
              <div className="vmeta">
                <span className="mono small">{i.rule}</span>
                <span className={`vnew${i.isNew ? "" : " old"}`}>{i.isNew ? "New" : "Pre-existing"}</span>
              </div>
            </div>
          </li>
        ))}
      </ul>
    </div>
  );
}
