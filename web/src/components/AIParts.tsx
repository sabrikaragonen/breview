import { useEffect, useState } from "react";
import { formatDuration, formatElapsed, RISK_LABEL } from "../lib/ai";
import { relativeTime } from "../lib/time";
import type { AIProvider, AIQuestion, AIRiskLevel, AISummary } from "../types/ai";
import { AIText } from "./AIText";

/** Marks everything a model wrote. */
export function AITag() {
  return (
    <span className="ai-tag" title="Written by an AI model: it can be wrong or miss things">
      AI-generated
    </span>
  );
}

export function RiskBadge({ level }: { level: AIRiskLevel }) {
  if (!level) return null;
  return <span className={`ai-risk ai-risk-${level}`}>{RISK_LABEL[level]}</span>;
}

/** m:ss since `since` (ms), ticking every second. */
export function Elapsed({ since }: { since: number }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = window.setInterval(() => setNow(Date.now()), 500);
    return () => window.clearInterval(t);
  }, []);
  return <span className="mono ai-elapsed" aria-label="elapsed time">{formatElapsed(now - since)}</span>;
}

export function NodeLinks({ ids, name, onSelect }: { ids: readonly string[]; name: (id: string) => string | undefined; onSelect: (id: string) => void }) {
  if (!ids.length) return null;
  return (
    <span className="ai-nodes">
      {ids.map((id) => (
        <button key={id} type="button" className="link mono small" onClick={() => onSelect(id)} title={id}>
          {name(id) ?? id}
        </button>
      ))}
    </span>
  );
}

export function Risks({ risks, name, onSelect }: { risks: AISummary["risks"]; name: (id: string) => string | undefined; onSelect: (id: string) => void }) {
  if (!risks.length) return null;
  return (
    <ul className="ai-list ai-risks">
      {risks.map((r, i) => (
        <li key={i}>
          <div className="ai-item-title">{r.title}</div>
          <AIText text={r.detail} className="small" />
          <NodeLinks ids={r.nodeIds} name={name} onSelect={onSelect} />
        </li>
      ))}
    </ul>
  );
}

export function Questions({ questions, name, onSelect, onComment, onReview }: { questions: readonly AIQuestion[]; name: (id: string) => string | undefined; onSelect: (id: string) => void; onComment: ((q: AIQuestion) => void) | null; onReview?: ((q: AIQuestion) => void) | null }) {
  if (!questions.length) return null;
  return (
    <ul className="ai-list ai-questions">
      {questions.map((q, i) => (
        <li key={i}>
          <AIText text={q.text} />
          <div className="ai-item-foot">
            {q.nodeId && <NodeLinks ids={[q.nodeId]} name={name} onSelect={onSelect} />}
            {onComment && (
              <button type="button" className="link small" onClick={() => onComment(q)} title="Puts the question in the comment box on the pull request. Nothing is posted until you press Comment.">
                Start a comment with this
              </button>
            )}
            {onReview && (
              <button type="button" className="link small" onClick={() => onReview(q)} title="Adds the question to the summary of your review. Nothing is submitted until you submit the review.">
                Add to review summary
              </button>
            )}
          </div>
        </li>
      ))}
    </ul>
  );
}

/** Who made it, how long it took, what it cost; with the provider switch and Regenerate. */
export function ResultFooter({ result, providers, provider, onProvider, onRegenerate }: { result: AISummary; providers: readonly AIProvider[]; provider: string; onProvider: (id: string) => void; onRegenerate: () => void }) {
  const name = providers.find((p) => p.id === result.provider)?.name ?? result.provider;
  const tokens = result.usage && (result.usage.inputTokens || result.usage.outputTokens) ? `${(result.usage.inputTokens ?? 0).toLocaleString()} in / ${(result.usage.outputTokens ?? 0).toLocaleString()} out tokens` : "";
  const installed = providers.filter((p) => p.available);
  return (
    <footer className="ai-foot">
      <div className="ai-foot-meta muted small">
        <AITag /> by <b>{name}</b>
        {result.model ? <span className="mono"> {result.model}</span> : null} · {result.cached ? "cached, " : ""}
        {relativeTime(result.generatedAt)}
        {result.durationMs > 0 && !result.cached ? ` · took ${formatDuration(result.durationMs)}` : ""}
        {tokens ? ` · ${tokens}` : ""}
        {result.usage?.costUsd ? ` · $${result.usage.costUsd.toFixed(2)} at API prices` : ""}
      </div>
      <div className="ai-foot-actions">
        {installed.length > 1 && (
          <select className="ai-select" value={provider} onChange={(e) => onProvider(e.target.value)} aria-label="Provider">
            {installed.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        )}
        <button type="button" className="btn" onClick={onRegenerate}>
          Regenerate
        </button>
      </div>
    </footer>
  );
}

export function ProviderPicker({ providers, value, onChange }: { providers: readonly AIProvider[]; value: string; onChange: (id: string) => void }) {
  const installed = providers.filter((p) => p.available);
  if (installed.length < 2) return null;
  return (
    <div className="segmented ai-provider-seg" role="radiogroup" aria-label="Provider">
      {installed.map((p) => (
        <button key={p.id} type="button" role="radio" aria-checked={p.id === value} className={p.id === value ? "on" : ""} onClick={() => onChange(p.id)}>
          {p.name}
        </button>
      ))}
    </div>
  );
}
