import { useState } from "react";
import type { AssetNode } from "../types";
import type { ColumnImpact, ColumnView } from "../types/columns";
import { changeVerb, docYaml, impactLabel, isBreaking, orderColumns } from "../lib/columns";
import { formatValue } from "../lib/format";
import { useColumns } from "./ColumnsContext";
import { colTypeLabel } from "./CardColumns";

function NodeButton({ id, label }: { id: string; label?: string }) {
  const { byId, onSelect } = useColumns();
  const n = byId.get(id);
  if (!n) return <span className="mono">{label ?? id}</span>;
  return (
    <button type="button" className="link mono" onClick={() => onSelect(id)}>
      {label ?? n.name}
    </button>
  );
}

function ImpactLine({ i }: { i: ColumnImpact }) {
  const { byId, onActive } = useColumns();
  return (
    <li>
      <button type="button" className="link mono" onClick={() => onActive({ nodeId: i.nodeId, column: i.column })} title="Highlight this column on the canvas">
        {i.column}
      </button>{" "}
      {changeVerb(i)}
      {i.change === "renamed" && i.probable && <span className="tag tag-probable" title="Inferred: the removed and the added column derive from the same upstream columns">probable</span>}
      {isBreaking(i) ? (
        <>
          {" "}
          → used by{" "}
          {i.affected.map((a, k) => (
            <span key={a.nodeId} className="col-item">
              <NodeButton id={a.nodeId} />
              {a.columns.length > 0 && <span className="mono muted">.{a.columns.length > 1 ? `{${a.columns.join(", ")}}` : a.columns[0]}</span>}
              {!a.direct && <span className="muted small"> (indirect)</span>}
              {k < i.affected.length - 1 && ", "}
            </span>
          ))}
        </>
      ) : (
        <span className="muted"> · no downstream use detected</span>
      )}
      {i.unverified && i.unverified.length > 0 && (
        <div className="muted small">
          Cannot tell for {i.unverified.map((id) => byId.get(id)?.name ?? id).join(", ")}: no column lineage (Python, ingestr or an unparsable query).
        </div>
      )}
    </li>
  );
}

/** Top of the panel: this asset's breaking column changes, or the changed columns it uses. */
export function ColumnBreaking({ node }: { node: AssetNode }) {
  const { index, byId } = useColumns();
  const mine = index.impactsByNode.get(node.id) ?? [];
  const hits = index.hitsByNode.get(node.id) ?? [];
  const level = node.impacted && node.status === "unchanged" ? node.impactLevel : undefined;
  if (mine.length === 0 && hits.length === 0 && !level) return null;
  return (
    <>
      {mine.length > 0 && (
        <section className={`colblock${mine.some(isBreaking) ? " breaking" : ""}`} aria-label="Breaking changes">
          <header>{mine.some(isBreaking) ? "Breaking changes" : "Column changes"}<span className="count">{mine.length}</span></header>
          <ul>{mine.map((i) => <ImpactLine key={`${i.column}:${i.change}`} i={i} />)}</ul>
        </section>
      )}
      {hits.length > 0 && (
        <section className="colblock uses" aria-label="Uses changed columns">
          <header>Uses changed columns<span className="count">{hits.length}</span></header>
          <ul>
            {hits.map((h) => (
              <li key={`${h.impact.nodeId}:${h.impact.column}`}>
                <NodeButton id={h.impact.nodeId} />
                <span className="mono">.{h.impact.column}</span> {changeVerb(h.impact)}
                {h.columns.length > 0 ? (
                  <span> → feeds <span className="mono">{h.columns.join(", ")}</span></span>
                ) : (
                  <span className="muted"> → referenced in the query, no output column derives from it</span>
                )}
                {!h.direct && <span className="muted small"> (indirect, through {byId.get(h.impact.nodeId)?.name ?? h.impact.nodeId}'s consumers)</span>}
              </li>
            ))}
          </ul>
        </section>
      )}
      {level && mine.length === 0 && hits.length === 0 && (
        <p className={`colnote il-${level}`}>
          <b>{impactLabel(level)}.</b>{" "}
          {level === "none-detected"
            ? "Downstream of a changed asset, but its column lineage shows no use of a removed, renamed or retyped column. A change to how a column is computed is not covered."
            : "Column lineage is unavailable for this asset (Python, ingestr or a query that could not be analysed), so use of changed columns cannot be ruled out."}
        </p>
      )}
    </>
  );
}

function Sources({ c }: { c: ColumnView }) {
  const srcs = c.sources ?? [];
  return (
    <td className="sources">
      {srcs.map((s) => (
        <span key={`${s.asset}.${s.column}`} className="src mono" title={`${s.asset}.${s.column}`}>
          {s.nodeId ? <NodeButton id={s.nodeId} label={`${s.asset}.${s.column}`} /> : `${s.asset}.${s.column}`}
        </span>
      ))}
      {c.passthrough === true && <span className="tag tag-inferred" title="Same name, single upstream source. A transformation that keeps the name (upper(x) as x) cannot be told apart, so this is a heuristic.">likely passthrough</span>}
      {c.passthrough === false && srcs.length > 0 && <span className="muted small">derived</span>}
      {c.renamedTo && <span className="tag tag-probable" title="Probable rename: same upstream sources">→ {c.renamedTo}</span>}
      {c.renamedFrom && <span className="tag tag-probable" title="Probable rename: same upstream sources">← {c.renamedFrom}</span>}
    </td>
  );
}

const STATUS_TAG: Record<string, [string, string]> = {
  added: ["tag-added", "+ added"],
  removed: ["tag-removed", "− removed"],
  modified: ["tag-modified", "~ changed"],
  unchanged: ["", ""],
};

const VISIBLE_ROWS = 14;

/** The full column table plus documentation findings. */
export function ColumnSection({ node }: { node: AssetNode }) {
  const { index, active, onActive, showDocs } = useColumns();
  const [all, setAll] = useState(false);
  const [copied, setCopied] = useState(false);
  const cols = node.columns ?? [];
  if (cols.length === 0 && node.columnLineage !== "unknown") return null;
  const ordered = orderColumns(cols);
  const changed = ordered.filter((c) => c.status !== "unchanged").length;
  const rows = all || ordered.length <= VISIBLE_ROWS ? ordered : ordered.slice(0, Math.max(VISIBLE_ROWS, changed));
  const breaking = index.breakingColumns.get(node.id);
  const issues = showDocs ? node.docIssues ?? [] : [];
  const yaml = docYaml(issues, cols);
  const docByCol = new Map(issues.map((i) => [i.column.toLowerCase(), i.severity] as const));
  const copy = () => {
    if (!yaml) return;
    navigator.clipboard
      .writeText(yaml)
      .then(() => {
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1400);
      })
      .catch(() => undefined);
  };
  return (
    <>
      <div>
        <div className="sec-head">
          <h4>Columns <span className="count">{cols.length}</span>{changed > 0 && <span className="count" title="changed columns">{changed} changed</span>}</h4>
          {node.columnLineage === "unknown" && <span className="tag tag-inferred" title="No column lineage for this asset">lineage unknown</span>}
        </div>
        {node.columnLineage === "unknown" && (
          <p className="colnote muted">
            Column lineage is not available for this asset (Python, ingestr, or a query bruin could not analyse). Only the declared columns are listed; sources, produced columns and passthrough are unknown, not absent.
          </p>
        )}
        {cols.length > 0 && (
          <table className="col-table">
            <thead>
              <tr><th>Status</th><th>Column</th><th>Description</th><th>Derives from</th></tr>
            </thead>
            <tbody>
              {rows.map((c) => {
                const [cls, label] = STATUS_TAG[c.status] ?? ["", ""];
                const t = colTypeLabel(c);
                const isActive = active?.nodeId === node.id && active.column.toLowerCase() === c.name.toLowerCase();
                const sev = docByCol.get(c.name.toLowerCase());
                return (
                  <tr key={`${c.status}:${c.name}`} className={`ccrow${isActive ? " is-active" : ""}${breaking?.has(c.name.toLowerCase()) ? " is-breaking" : ""}`} onClick={() => onActive(isActive ? null : { nodeId: node.id, column: c.name })} data-testid={`panelcol-${c.name}`}>
                    <td>
                      {label && <span className={`tag ${cls}`}>{label}</span>}
                      {c.changes?.map((ch) => (
                        <div key={ch.field} className="muted small">
                          {ch.field}: <span className="before mono">{formatValue(ch.before)}</span> → <span className="after mono">{formatValue(ch.after)}</span>
                        </div>
                      ))}
                    </td>
                    <td className={`mono${c.status === "removed" ? " strike" : ""}`}>
                      {c.name}
                      <div className={`small${t.inferred ? " inferred" : " muted"}`} title={t.inferred ? "Inferred by bruin from the query: a guess" : undefined}>{t.text ? `${t.inferred ? "~" : ""}${t.text}` : "no type"}</div>
                      {c.primaryKey && <span className="muted small"> pk</span>}
                      {!c.declared && c.status !== "removed" && <span className="tag tag-inferred" title="Produced by the query but missing from the columns: block">undeclared</span>}
                      {sev && <span className={`tag tag-doc-${sev}`} title="Documentation hint">doc</span>}
                    </td>
                    <td className="desc">
                      {c.description}
                      {c.checks.length > 0 && <div className="mono small muted">checks: {c.checks.join(", ")}</div>}
                    </td>
                    <Sources c={c} />
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
        {ordered.length > rows.length && (
          <button type="button" className="link small" onClick={() => setAll(true)}>
            Show all {ordered.length} columns
          </button>
        )}
        {all && ordered.length > VISIBLE_ROWS && (
          <button type="button" className="link small" onClick={() => setAll(false)}>
            Show fewer
          </button>
        )}
      </div>
      {issues.length > 0 && (
        <section className="colblock" aria-label="Documentation">
          <header>
            Documentation<span className="count">{issues.length}</span>
            <span className="muted small" style={{ fontWeight: 400 }}>advisory</span>
            {yaml && (
              <button type="button" className="btn" style={{ marginLeft: "auto", height: 24 }} onClick={copy} title="Copy a columns: entry for these columns to paste into the asset's definition">
                {copied ? "Copied" : "Copy YAML snippet"}
              </button>
            )}
          </header>
          {issues.map((i, k) => (
            <div key={`${i.column}:${i.kind}:${k}`} className="doc-issue">
              <span className={`tag tag-doc-${i.severity}`}>{i.severity}</span> <span className="mono">{i.column}</span>{" "}
              <span className="muted small">{i.kind}</span>
              <div>{i.reason}</div>
              {i.suggestion && <div className="sugg">Suggested description: <i>{i.suggestion}</i></div>}
              {i.suggestedType && <div className="muted small">Suggested type: <span className="mono">{i.suggestedType.toLowerCase()}</span> (inferred, verify)</div>}
            </div>
          ))}
          {(node.preExistingUndocumented ?? 0) > 0 && (
            <p className="why-note muted small">{node.preExistingUndocumented} older column{node.preExistingUndocumented === 1 ? " was" : "s were"} already undocumented and unchanged here; not flagged.</p>
          )}
        </section>
      )}
      {issues.length === 0 && (node.preExistingUndocumented ?? 0) > 0 && showDocs && (
        <p className="muted small">{node.preExistingUndocumented} older column{node.preExistingUndocumented === 1 ? " was" : "s were"} already undocumented and unchanged here; not flagged.</p>
      )}
    </>
  );
}
