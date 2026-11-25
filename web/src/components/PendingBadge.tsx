import { createContext, useContext } from "react";
import type { PendingCount } from "../lib/pendingGroups";

/** Pending comments per card id; provided by the workspace, empty elsewhere. */
export const PendingCountsContext = createContext<ReadonlyMap<string, PendingCount>>(new Map());

/** The dashed bubble on the corner of a card: comments of the pending review (not on GitHub yet). Distinct from review-thread badges. */
export function PendingBadge({ id }: { id: string }) {
  const n = useContext(PendingCountsContext).get(id);
  if (!n || n.total === 0) return null;
  const title = `${n.total} pending review comment${n.total > 1 ? "s" : ""}${n.outdated ? `, ${n.outdated} outdated` : ""}`;
  return (
    <span className={`cbadge pending${n.outdated ? " has-outdated" : ""}`} title={title} aria-label={title}>
      <svg viewBox="0 0 16 16" width="11" height="11" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.5" strokeDasharray="2.2 1.6">
        <path d="M1.75 1.75h12.5v8.5H8.06l-2.9 2.9V10.25H1.75Z" />
      </svg>
      {n.total}
    </span>
  );
}
