import { useState } from "react";
import { useAIRun } from "../hooks/useAIRun";
import type { AssetNode } from "../types";
import { useAI } from "./AIContext";
import { AIText } from "./AIText";
import { AITag, Elapsed, Questions, ResultFooter, RiskBadge, Risks } from "./AIParts";

/** "Explain this change" in the asset panel: what changed, what to check, next to the diff. Runs only on click. */
export function NodeExplain({ node, onSelect }: { node: AssetNode; onSelect: (id: string) => void }) {
  const ai = useAI();
  if (!ai || node.external || node.status === "unchanged") return null;
  return <Explain key={node.id} node={node} onSelect={onSelect} ai={ai} />;
}

function Explain({ node, onSelect, ai }: { node: AssetNode; onSelect: (id: string) => void; ai: NonNullable<ReturnType<typeof useAI>> }) {
  const run = useAIRun({ ref: ai.prRef, scope: "node", nodeId: node.id, provider: ai.provider, version: ai.version, confirm: ai.confirm, onProvider: ai.setProvider });
  const [hidden, setHidden] = useState(false);
  const { state } = run;
  const name = (p: string) => ai.providers.providers.find((x) => x.id === p)?.name ?? p;
  if (state.phase === "checking") return null;
  if (state.phase === "idle" || state.phase === "cancelled") {
    return (
      <div className="ai-node ai-node-idle">
        <button type="button" className="btn" onClick={() => void run.start(false)} title={`Ask ${name(ai.provider)} to explain this asset's change. Runs on your machine, only when you click.`}>
          ✦ Explain this change
        </button>
        {state.phase === "cancelled" && <span className="muted small">Cancelled.</span>}
      </div>
    );
  }
  return (
    <section className="ai-node" aria-label="AI explanation">
      <div className="ai-node-head">
        <h4>
          Explanation <AITag />
        </h4>
        {state.phase === "done" && (
          <span className="ai-node-tools">
            <RiskBadge level={state.result.riskLevel} />
            <button type="button" className="link small" onClick={() => setHidden((v) => !v)} aria-expanded={!hidden}>
              {hidden ? "Show" : "Hide"}
            </button>
          </span>
        )}
      </div>
      {state.phase === "running" && (
        <div className="ai-running" role="status" aria-live="polite">
          <div className="ai-running-head">
            <div className="spinner" aria-hidden="true" />
            <span>
              Asking <b>{name(state.provider)}</b>… <Elapsed since={state.startedAt} />
            </span>
            <button type="button" className="btn" onClick={run.cancel}>
              Cancel
            </button>
          </div>
          {state.partial && <AIText text={state.partial} className="ai-partial" />}
        </div>
      )}
      {state.phase === "error" && (
        <div className="ai-error" role="alert">
          <p className="mono small error load-error">{state.message}</p>
          <button type="button" className="btn" onClick={() => void run.start(false)}>
            Try again
          </button>
        </div>
      )}
      {state.phase === "done" && !hidden && (
        <>
          <AIText text={state.result.raw ?? state.result.overview} className="ai-overview" />
          {state.result.risks.length > 0 && (
            <>
              <h4>What to check</h4>
              <Risks risks={state.result.risks} name={ai.nodeName} onSelect={onSelect} />
            </>
          )}
          {state.result.questions.length > 0 && (
            <>
              <h4>Questions</h4>
              <Questions questions={state.result.questions} name={ai.nodeName} onSelect={onSelect} onComment={ai.canComment ? ai.startComment : null} onReview={ai.canReview ? ai.startReviewSummary : null} />
            </>
          )}
          {state.result.omitted.length > 0 && <p className="muted small">Not seen by the model: {state.result.omitted.join("; ")}</p>}
          <ResultFooter result={state.result} providers={ai.providers.providers} provider={ai.provider} onProvider={ai.setProvider} onRegenerate={() => void run.start(true)} />
        </>
      )}
    </section>
  );
}
