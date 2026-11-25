import type { ViewedEntry } from "../types/since";
import { relativeTime } from "../lib/time";

export const shortSha = (sha: string): string => sha.slice(0, 7);

/** The pill shown on a node or card whose content changed after the reviewer viewed it. */
export function UpdatedBadge({ entry }: { entry?: ViewedEntry | null }) {
  const title = entry ? `Updated since you viewed it at ${shortSha(entry.headSha)}` : "Updated since you viewed it";
  return (
    <span className="updated-mark" title={title} aria-label="Updated since viewed">
      Updated
    </span>
  );
}

/** "Viewed at abc1234 · 2h ago" for the detail header of an updated item. */
export function UpdatedNote({ entry }: { entry: ViewedEntry }) {
  return (
    <div className="updated-note">
      <UpdatedBadge entry={entry} />
      <span className="muted small">
        Changed since you viewed it · Viewed at <span className="mono">{shortSha(entry.headSha)}</span> · {relativeTime(new Date(entry.viewedAt).toISOString())}
      </span>
    </div>
  );
}
