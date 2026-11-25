import { isStructured } from "../lib/ai";
import type { AIControls } from "./AIContext";
import { AIText } from "./AIText";
import { AITag, Elapsed, NodeLinks, ProviderPicker, Questions, ResultFooter, RiskBadge, Risks } from "./AIParts";
import type { AISummary } from "../types/ai";

interface Props {
  ai: AIControls;
  /** go to an asset (closes the drawer) */
  onGoToNode: (id: string) => void;
  onClose: () => void;
}

function Result({ ai, result, onGoToNode }: { ai: AIControls; result: AISummary; onGoToNode: (id: string) => void }) {
  const order = result.reviewOrder.map((s) => s.nodeId);
  const stepping = ai.stepIds !== null;
  const warn = result.omitted.length > 0;
  return (
    <>
      <p className="ai-note muted small">Written by an AI model from the title, description and diffs. It can be wrong or miss things: use it to decide where to look, then read the diffs.</p>
      {result.raw && !isStructured(result) && (
        <div className="warn" role="status">
          The model did not answer in the expected structure, so its text is shown as it came.
        </div>
      )}
      {result.raw ? (
        <section aria-label="Summary">
          <AIText text={result.raw} />
        </section>
      ) : (
        <section aria-label="Overview">
          <div className="ai-overview-head">
            <h4>Overview</h4>
            <RiskBadge level={result.riskLevel} />
          </div>
          <AIText text={result.overview} className="ai-overview" />
        </section>
      )}
      {result.risks.length > 0 && (
        <section aria-label="Risks">
          <h4>
            Things to check <span className="count">{result.risks.length}</span>
          </h4>
          <Risks risks={result.risks} name={ai.nodeName} onSelect={onGoToNode} />
        </section>
      )}
      {result.reviewOrder.length > 0 && (
        <section aria-label="Suggested review order">
          <div className="sec-head">
            <h4>
              Suggested review order <span className="count">{result.reviewOrder.length}</span>
            </h4>
            {stepping ? (
              <button type="button" className="btn small-btn" onClick={() => ai.setStepIds(null)}>
                Stop stepping
              </button>
            ) : (
              <button
                type="button"
                className="btn small-btn"
                onClick={() => {
                  ai.setStepIds(order);
                  const first = order.find((id) => ai.nodeName(id) !== undefined);
                  if (first) onGoToNode(first);
                }}
                title="j and k follow this order until you stop"
              >
                Step through in this order
              </button>
            )}
          </div>
          <ol className="ai-list ai-order">
            {result.reviewOrder.map((s) => (
              <li key={s.nodeId}>
                <NodeLinks ids={[s.nodeId]} name={ai.nodeName} onSelect={onGoToNode} />
                <AIText text={s.why} className="small" />
              </li>
            ))}
          </ol>
        </section>
      )}
      {result.questions.length > 0 && (
        <section aria-label="Open questions">
          <h4>
            Questions for the author <span className="count">{result.questions.length}</span>
          </h4>
          <Questions questions={result.questions} name={ai.nodeName} onSelect={onGoToNode} onComment={ai.canComment ? ai.startComment : null} onReview={ai.canReview ? ai.startReviewSummary : null} />
        </section>
      )}
      {warn && (
        <section aria-label="Not seen by the model">
          <h4>Not seen by the model</h4>
          <ul className="ai-omitted small muted">
            {result.omitted.map((o, i) => (
              <li key={i}>{o}</li>
            ))}
          </ul>
        </section>
      )}
      <ResultFooter result={result} providers={ai.providers.providers} provider={ai.provider} onProvider={ai.setProvider} onRegenerate={() => void ai.pr.start(true)} />
    </>
  );
}

export function AIDrawer({ ai, onGoToNode, onClose }: Props) {
  const { state } = ai.pr;
  const name = ai.providers.providers.find((p) => p.id === ai.provider)?.name ?? "the AI agent";
  const cmd = ai.providers.providers.find((p) => p.id === ai.provider)?.command ?? "";
  return (
    <>
      <div className="scrim" onClick={onClose} />
      <aside className="drawer ai-drawer" role="dialog" aria-label="AI summary">
        <div className="drawer-head">
          <h2>
            AI summary <AITag />
          </h2>
          <span className="dh-actions">
            <button type="button" className="btn icon" onClick={onClose} aria-label="Close AI summary (Esc)" title="Close (Esc)">
              ✕
            </button>
          </span>
        </div>
        <div className="drawer-body ai-body">
          {state.phase === "checking" && (
            <div className="conv-status" role="status">
              <div className="spinner" aria-hidden="true" />
              <p className="muted">Looking for an earlier summary…</p>
            </div>
          )}
          {(state.phase === "idle" || state.phase === "cancelled") && (
            <div className="ai-idle">
              {state.phase === "cancelled" && <p className="muted">Cancelled. Nothing was kept.</p>}
              <h3>Summarise this pull request</h3>
              <p>
                {name} reads the title, description, the lineage changes and the diffs, and writes an overview, the risks, a suggested review order and questions for the author. It runs on your machine, only when you ask.
              </p>
              <ProviderPicker providers={ai.providers.providers} value={ai.provider} onChange={ai.setProvider} />
              <button type="button" className="btn primary" onClick={() => void ai.pr.start(false)}>
                Generate summary
              </button>
              <p className="muted small">
                Runs <code>{cmd}</code> with its tools switched off in an empty temporary folder. Takes about 20 to 60 seconds. Large diffs are cut to a size limit and the summary lists what was left out.
              </p>
            </div>
          )}
          {state.phase === "running" && (
            <div className="ai-running" role="status" aria-live="polite">
              <div className="ai-running-head">
                <div className="spinner" aria-hidden="true" />
                <span>
                  Asking <b>{ai.providers.providers.find((p) => p.id === state.provider)?.name ?? state.provider}</b>… <Elapsed since={state.startedAt} />
                </span>
                <button type="button" className="btn" onClick={ai.pr.cancel}>
                  Cancel
                </button>
              </div>
              {state.partial ? <AIText text={state.partial} className="ai-partial" /> : <p className="muted small">Waiting for the first words. This usually takes 10 to 30 seconds.</p>}
            </div>
          )}
          {state.phase === "error" && (
            <div className="ai-error" role="alert">
              <p>
                <b>The summary failed</b>
              </p>
              <p className="mono small error load-error">{state.message}</p>
              <button type="button" className="btn primary" onClick={() => void ai.pr.start(false)}>
                Try again
              </button>
            </div>
          )}
          {state.phase === "done" && <Result ai={ai} result={state.result} onGoToNode={onGoToNode} />}
        </div>
      </aside>
    </>
  );
}
