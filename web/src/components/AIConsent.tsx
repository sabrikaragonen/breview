import { useEffect, useRef, useState } from "react";
import type { AIProvider } from "../types/ai";

interface Props {
  providers: readonly AIProvider[];
  preferred: string;
  /** `remember` is the "Don't ask again" box; provider null = cancelled */
  onResolve: (provider: string | null, remember: boolean) => void;
}

/** The one-time notice before anything is sent: what leaves the machine, and to whom. */
export function AIConsent({ providers, preferred, onResolve }: Props) {
  const installed = providers.filter((p) => p.available);
  const [id, setId] = useState(() => (installed.some((p) => p.id === preferred) ? preferred : (installed[0]?.id ?? "")));
  const [remember, setRemember] = useState(false);
  const chosen = installed.find((p) => p.id === id);
  const okRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    okRef.current?.focus();
    // capture phase, so that the app-wide Esc handler never sees this key
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        e.preventDefault();
        onResolve(null, false);
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [onResolve]);

  return (
    <>
      <div className="scrim ai-scrim" onClick={() => onResolve(null, false)} />
      <div className="ai-consent" role="dialog" aria-modal="true" aria-labelledby="ai-consent-title">
        <h2 id="ai-consent-title">Send this pull request to an AI agent?</h2>
        {installed.length > 1 && (
          <div className="ai-provider-choice" role="radiogroup" aria-label="Provider">
            {installed.map((p) => (
              <label key={p.id} className={`ai-radio${p.id === id ? " on" : ""}`}>
                <input type="radio" name="ai-provider" value={p.id} checked={p.id === id} onChange={() => setId(p.id)} />
                <span>
                  <b>{p.name}</b>
                  <span className="muted small mono"> {p.command}</span>
                </span>
              </label>
            ))}
          </div>
        )}
        {chosen && (
          <p>
            This sends this PR&apos;s title, description and diffs to <b>{chosen.name}</b> through the <code>{chosen.command}</code> installed on your machine, using your account there.
          </p>
        )}
        <p className="muted small">
          breview starts the CLI in an empty temporary folder with its tools switched off, so it can only answer with text. Nothing is posted to GitHub. The summary can be wrong: read the diffs yourself.
        </p>
        <label className="ai-remember">
          <input type="checkbox" checked={remember} onChange={(e) => setRemember(e.target.checked)} /> Don&apos;t ask again{chosen ? ` for ${chosen.name}` : ""}
        </label>
        <div className="ai-consent-actions">
          <button type="button" className="btn" onClick={() => onResolve(null, false)}>
            Cancel
          </button>
          <button ref={okRef} type="button" className="btn primary" disabled={!chosen} onClick={() => chosen && onResolve(chosen.id, remember)}>
            Send to {chosen?.name ?? "…"}
          </button>
        </div>
      </div>
    </>
  );
}
