import type { ItemFilter } from "../types/since";
import { FILTER_LABEL } from "../lib/viewedState";

interface Props {
  value: ItemFilter;
  onChange: (f: ItemFilter) => void;
  counts: Record<ItemFilter, number>;
  /** there is no earlier visit to compare with: "Updated since last visit" cannot match anything */
  noVisit: boolean;
}

const ORDER: ItemFilter[] = ["all", "unreviewed", "updated"];

/** All / Unreviewed (new + updated) / Updated since last visit. */
export function ItemFilterControl({ value, onChange, counts, noVisit }: Props) {
  return (
    <span className="itemfilter-wrap">
    <span className="muted small">Show</span>
    <div className="segmented itemfilter" role="radiogroup" aria-label="Review filter">
      {ORDER.map((f) => (
        <button
          key={f}
          type="button"
          role="radio"
          aria-checked={value === f}
          className={value === f ? "on" : ""}
          disabled={f === "updated" && noVisit}
          title={
            f === "all"
              ? "Every changed asset and file"
              : f === "unreviewed"
                ? "Items you have not viewed, plus those that changed after you viewed them"
                : noVisit
                  ? "You have not visited this PR before"
                  : "Items that changed since you last had this PR open"
          }
          onClick={() => onChange(f)}
        >
          {FILTER_LABEL[f]}
          {f !== "all" && <span className="count">{counts[f]}</span>}
        </button>
      ))}
    </div>
    </span>
  );
}
