import type { PRsState } from "../hooks/usePRs";
import type { SearchState } from "../hooks/usePRSearch";
import type { PRStateFilter } from "../types";

const STATE_WORD: Record<PRStateFilter, string> = { open: "open ", merged: "merged ", closed: "closed ", all: "" };

/** Shared loading / empty / error messages for a PR list. `where` completes the sentence ("in acme/web", "for Review requested"). Renders nothing when there is a list to show. */
export function PRStatus({ state, where, filter, q, onRetry }: { state: PRsState | SearchState; where: string; filter: PRStateFilter; q: string; onRetry: () => void }) {
  if (state.phase === "error") {
    return (
      <div className="pr-status" role="alert">
        <p className="error mono small">{state.message}</p>
        <button type="button" className="btn" onClick={onRetry}>Retry</button>
      </div>
    );
  }
  if (state.phase === "loading" && state.prs.length === 0) {
    return (
      <div className="pr-status" role="status">
        <div className="spinner" aria-hidden="true" />
        <span className="muted">Loading pull requests…</span>
      </div>
    );
  }
  if (state.phase === "ready" && state.prs.length === 0) {
    return (
      <div className="pr-status">
        <p className="muted">{q.trim() ? `No ${STATE_WORD[filter]}PRs matching “${q.trim()}” ${where}` : `No ${STATE_WORD[filter]}PRs ${where}`}</p>
      </div>
    );
  }
  return null;
}

export const STATE_FILTERS: { id: PRStateFilter; label: string }[] = [
  { id: "open", label: "Open" },
  { id: "merged", label: "Merged" },
  { id: "closed", label: "Closed" },
  { id: "all", label: "All" },
];

export function StateSegmented({ value, onChange, small }: { value: PRStateFilter; onChange: (v: PRStateFilter) => void; small?: boolean }) {
  return (
    <div className={`segmented${small ? " small" : ""}`} role="group" aria-label="PR state">
      {STATE_FILTERS.map((f) => (
        <button key={f.id} type="button" className={value === f.id ? "on" : ""} aria-pressed={value === f.id} onClick={() => onChange(f.id)}>
          {f.label}
        </button>
      ))}
    </div>
  );
}
