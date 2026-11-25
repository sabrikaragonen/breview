import type { AssetNode } from "../types";
import type { ColumnView } from "../types/columns";
import { cardColumns, type ActiveColumn } from "../lib/columns";

export type Highlight = "active" | "up" | "down";

/** Everything an asset card needs to draw (and drive) its column list. */
export interface CardColsData {
  expanded: boolean;
  showAll: boolean;
  /** this asset is part of a breaking column change (source or consumer) */
  breakingNode: boolean;
  /** lower-cased breaking column names */
  breaking: ReadonlySet<string>;
  /** lower-cased column name -> why it is highlighted */
  highlight: ReadonlyMap<string, Highlight>;
  /** lower-cased column name -> worst documentation finding */
  docs: ReadonlyMap<string, "warning" | "info">;
  onToggle: (id: string) => void;
  onShowAll: (id: string) => void;
  onHover: (a: ActiveColumn | null) => void;
  onPick: (a: ActiveColumn) => void;
}

const MARK: Record<string, string> = { added: "+", removed: "−", modified: "~", unchanged: "" };

export function colTypeLabel(c: ColumnView): { text: string; inferred: boolean } {
  if (c.type) return { text: c.type, inferred: false };
  if (c.inferredType) return { text: c.inferredType.toLowerCase(), inferred: true };
  return { text: "", inferred: false };
}

function Row({ node, c, d }: { node: AssetNode; c: ColumnView; d: CardColsData }) {
  const k = c.name.toLowerCase();
  const hl = d.highlight.get(k);
  const doc = d.docs.get(k);
  const breaking = d.breaking.has(k);
  const type = colTypeLabel(c);
  return (
    <div
      className={`col-row st-${c.status}${breaking ? " is-breaking" : ""}${hl ? ` hl-${hl}` : ""}`}
      data-testid={`col-${node.name}-${c.name}`}
      onMouseEnter={() => d.onHover({ nodeId: node.id, column: c.name })}
      onMouseLeave={() => d.onHover(null)}
      onClick={() => d.onPick({ nodeId: node.id, column: c.name })}
      title={[c.name, type.text && `${type.text}${type.inferred ? " (inferred by bruin from the query, a guess)" : ""}`, breaking && "breaking column change", doc && "has a documentation hint"].filter(Boolean).join(" · ")}
    >
      <span className="col-mark" aria-hidden="true">{MARK[c.status]}</span>
      <span className="col-name">{c.name}</span>
      {type.text && <span className={`col-type${type.inferred ? " inferred" : ""}`}>{type.inferred ? "~" : ""}{type.text}</span>}
      {doc && <span className={`col-doc doc-${doc}`} aria-label="documentation hint" />}
    </div>
  );
}

/** The expanded column list of an asset card. Row height is COL_ROW_H; the layout depends on it. */
export function CardColumns({ node, d }: { node: AssetNode; d: CardColsData }) {
  const cols = node.columns ?? [];
  const { rows, hidden, hasToggle } = cardColumns(cols, d.showAll);
  return (
    <div className="col-list nodrag nopan" aria-label={`Columns of ${node.name}`}>
      {rows.map((c) => (
        <Row key={`${c.status}:${c.name}`} node={node} c={c} d={d} />
      ))}
      {hasToggle && (
        <button
          type="button"
          className="col-more link small nodrag nopan"
          onClick={(e) => {
            e.stopPropagation();
            d.onShowAll(node.id);
          }}
        >
          {hidden > 0 ? `show all ${cols.length}` : "show fewer"}
        </button>
      )}
    </div>
  );
}
