import { useState } from "react";
import type { ChecksHandle } from "../hooks/useChecks";
import { checkState, countChecks, formatDuration, groupChecks, mergeableLabel, pillFor, reviewDecisionLabel, type CheckState } from "../lib/checks";
import type { Check } from "../types/validation";
import { Popover } from "./Popover";

const STATE_SYMBOL: Record<CheckState, string> = { success: "✓", failure: "✗", pending: "●", skipped: "–" };

function CheckRow({ c, now }: { c: Check; now: number }) {
  const s = checkState(c);
  const dur = formatDuration(c, now);
  const body = (
    <>
      <span className={`cs cs-${s}`} aria-label={s}>
        {STATE_SYMBOL[s]}
      </span>
      <span className="cname">{c.name}</span>
      {c.isRequired && <span className="creq">required</span>}
      <span className="cdur muted small">{s === "failure" && c.conclusion !== "failure" ? c.conclusion.replace("_", " ") : dur}</span>
    </>
  );
  return <li>{c.url ? <a className="crow" href={c.url} target="_blank" rel="noreferrer" title={`${c.name}: open on GitHub`}>{body}</a> : <div className="crow">{body}</div>}</li>;
}

/** The CI status pill of the top bar (✓ / ✗ / ●) and its popover with the checks grouped by workflow. */
export function ChecksPill({ checks }: { checks: ChecksHandle }) {
  const [open, setOpen] = useState(false);
  const { state } = checks;
  if (state.phase === "loading") return <span className="cpill cpill-none" aria-busy="true">CI …</span>;
  if (state.phase === "error") {
    return (
      <button type="button" className="cpill cpill-error" onClick={checks.refresh} title={`${state.message}. Click to retry`}>
        CI unavailable
      </button>
    );
  }
  const data = state.data;
  const pill = pillFor(data);
  const groups = groupChecks(data.checks);
  const n = countChecks(data.checks);
  const now = Date.now();
  const decision = reviewDecisionLabel(data.reviewDecision);
  const merge = mergeableLabel(data.mergeable);
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      label="CI checks"
      trigger={(p) => (
        <button type="button" className={`cpill cpill-${pill.tone}`} title="CI checks on the head commit" {...p}>
          <span aria-hidden="true" className={pill.tone === "pending" ? "cpulse" : ""}>{pill.symbol}</span> {pill.label}
        </button>
      )}
    >
      <div className="pop-head">
        <b>Checks</b>
        <span className="muted small">
          {data.checks.length === 0 ? "none reported" : [n.failed && `${n.failed} failing`, n.pending && `${n.pending} running`, n.passed && `${n.passed} passed`, n.skipped && `${n.skipped} skipped`].filter(Boolean).join(" · ")}
        </span>
        <button type="button" className="btn icon small-btn" onClick={checks.refresh} disabled={checks.refreshing} title="Refresh from GitHub" aria-label="Refresh checks">
          ↻
        </button>
      </div>
      {(decision || merge) && (
        <div className="pop-sub small muted">
          {decision && <span>{decision}</span>}
          {merge && <span className={data.mergeable === "CONFLICTING" ? "cwarn" : ""}>{merge}</span>}
        </div>
      )}
      <div className="pop-body">
        {data.checks.length === 0 && <p className="muted small pop-empty">No checks ran on this commit.</p>}
        {groups.map((g) => (
          <section key={g.workflow} className="cgroup">
            <h5>
              <span className={`cs cs-${g.state}`}>{STATE_SYMBOL[g.state]}</span> {g.workflow}
            </h5>
            <ul>
              {g.checks.map((c, i) => (
                <CheckRow key={`${c.name}-${i}`} c={c} now={now} />
              ))}
            </ul>
          </section>
        ))}
      </div>
    </Popover>
  );
}
