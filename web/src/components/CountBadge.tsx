import type { ViewCount } from "../hooks/usePRSearch";

/** Fixed-width count slot, so numbers arriving later never move the label next to them. */
export function CountBadge({ count }: { count: ViewCount }) {
  if (count.phase === "ready") {
    const text = `${count.count}${count.truncated ? "+" : ""}`;
    return (
      <span className={`badge${count.count === 0 ? " zero" : ""}`} title={`${text} open pull requests`}>
        {text}
      </span>
    );
  }
  if (count.phase === "error") return <span className="badge zero" title="Could not load the count">–</span>;
  return <span className="badge skel" aria-hidden="true" />;
}
