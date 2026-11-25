import type { NodeIssues } from "../types/validation";
import { badgeParts, badgeTitle } from "../lib/validation";

const GLYPH = { error: "✕", warning: "▲" } as const;

/**
 * The validation badge on the lower left corner of a card (it overlaps the border, so the card keeps its size).
 * Issues that are new on this PR are filled; pre-existing ones are muted.
 */
export function ValidationBadge({ issues }: { issues: NodeIssues | undefined }) {
  const parts = badgeParts(issues);
  if (parts.length === 0) return null;
  const title = badgeTitle(parts);
  return (
    <span className="vbadges" title={title} aria-label={`Validation: ${title}`} role="img">
      {parts.map((p) => (
        <span key={p.kind} className={`vbadge v-${p.kind}${p.newCount > 0 ? " is-new" : " is-old"}`}>
          <span aria-hidden="true">{GLYPH[p.kind]}</span>
          {p.count}
          {p.newCount > 0 && p.newCount < p.count && <span className="vbadge-new">{p.newCount} new</span>}
        </span>
      ))}
    </span>
  );
}
