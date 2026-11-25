import type { AssetInfo, AssetNode, FieldChange } from "../types";
import { formatValue } from "../lib/format";

interface Props {
  node: AssetNode;
  onSelect: (id: string) => void;
  knownIds: ReadonlySet<string>;
}

function NodeLink({ id, onSelect, known }: { id: string; onSelect: (id: string) => void; known: boolean }) {
  return known ? (
    <button type="button" className="link mono" onClick={() => onSelect(id)}>
      {id}
    </button>
  ) : (
    <span className="mono">{id}</span>
  );
}

function FieldRows({ fields }: { fields: FieldChange[] }) {
  return (
    <table className="kv">
      <tbody>
        {fields.map((f) => (
          <tr key={f.field}>
            <th scope="row" className="mono">{f.field}</th>
            <td>
              <span className="before mono">{formatValue(f.before)}</span>
              <span className="arrow" aria-label="changed to"> → </span>
              <span className="after mono">{formatValue(f.after)}</span>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function InfoSummary({ info, title, onSelect, knownIds }: { info: AssetInfo; title: string; onSelect: (id: string) => void; knownIds: ReadonlySet<string> }) {
  return (
    <div>
      <h4>{title}</h4>
      <table className="kv">
        <tbody>
          {info.description && (<tr><th scope="row">description</th><td>{info.description}</td></tr>)}
          {info.connection && (<tr><th scope="row">connection</th><td className="mono">{info.connection}</td></tr>)}
          {info.owner && (<tr><th scope="row">owner</th><td className="mono">{info.owner}</td></tr>)}
          {info.materialization && (<tr><th scope="row">materialization</th><td className="mono">{info.materialization}</td></tr>)}
          <tr><th scope="row">columns</th><td>{info.columns}</td></tr>
          <tr><th scope="row">checks</th><td>{info.checks}</td></tr>
          <tr>
            <th scope="row">upstreams</th>
            <td>
              {info.upstreams.length === 0 ? <span className="muted">none</span> : info.upstreams.map((u) => (
                <span key={u} className="inline-item"><NodeLink id={u} onSelect={onSelect} known={knownIds.has(u)} /></span>
              ))}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  );
}

export function ChangeSummary({ node, onSelect, knownIds }: Props) {
  if (node.status === "added" && node.after) return <InfoSummary info={node.after} title="New asset" onSelect={onSelect} knownIds={knownIds} />;
  if (node.status === "removed" && node.before) return <InfoSummary info={node.before} title="Removed asset" onSelect={onSelect} knownIds={knownIds} />;
  const c = node.changes;
  if (node.status !== "modified" || !c) return null;

  const colCount = c.columns.added.length + c.columns.removed.length + c.columns.modified.length;
  const checkCount = c.customChecks.added.length + c.customChecks.removed.length + c.customChecks.modified.length;
  const upCount = c.upstreams.added.length + c.upstreams.removed.length;
  if (!c.fields.length && !colCount && !checkCount && !upCount) {
    return <p className="muted">No structured metadata changes; see the file diff below.</p>;
  }
  return (
    <div className="changes">
      {c.fields.length > 0 && (
        <div>
          <h4>Fields</h4>
          <FieldRows fields={c.fields} />
        </div>
      )}
      {colCount > 0 && !node.columns?.length && (
        <div>
          <h4>Columns <span className="count">{colCount}</span></h4>
          <table className="grid">
            <thead><tr><th></th><th>Column</th><th>Type</th><th>Details</th></tr></thead>
            <tbody>
              {c.columns.added.map((col) => (
                <tr key={`a-${col.name}`} className="row-added">
                  <td><span className="tag tag-added">+ added</span></td>
                  <td className="mono">{col.name}</td>
                  <td className="mono">{col.type}</td>
                  <td>{[col.description, col.checks.length ? `checks: ${col.checks.join(", ")}` : ""].filter(Boolean).join(" · ")}</td>
                </tr>
              ))}
              {c.columns.removed.map((col) => (
                <tr key={`r-${col.name}`} className="row-removed">
                  <td><span className="tag tag-removed">− removed</span></td>
                  <td className="mono strike">{col.name}</td>
                  <td className="mono">{col.type}</td>
                  <td>{[col.description, col.checks.length ? `checks: ${col.checks.join(", ")}` : ""].filter(Boolean).join(" · ")}</td>
                </tr>
              ))}
              {c.columns.modified.map((col) => (
                <tr key={`m-${col.name}`} className="row-modified">
                  <td><span className="tag tag-modified">~ changed</span></td>
                  <td className="mono">{col.name}</td>
                  <td colSpan={2}>
                    {col.fields.map((f) => (
                      <div key={f.field} className="fieldline">
                        <span className="mono muted">{f.field}:</span> <span className="before mono">{formatValue(f.before)}</span>
                        <span className="arrow"> → </span>
                        <span className="after mono">{formatValue(f.after)}</span>
                      </div>
                    ))}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {checkCount > 0 && (
        <div>
          <h4>Custom checks <span className="count">{checkCount}</span></h4>
          <ul className="plain">
            {c.customChecks.added.map((x) => (<li key={`a${x}`}><span className="tag tag-added">+ added</span> {x}</li>))}
            {c.customChecks.removed.map((x) => (<li key={`r${x}`}><span className="tag tag-removed">− removed</span> <span className="strike">{x}</span></li>))}
            {c.customChecks.modified.map((x) => (<li key={`m${x}`}><span className="tag tag-modified">~ changed</span> {x}</li>))}
          </ul>
        </div>
      )}
      {upCount > 0 && (
        <div>
          <h4>Upstreams <span className="count">{upCount}</span></h4>
          <ul className="plain">
            {c.upstreams.added.map((x) => (<li key={`a${x}`}><span className="tag tag-added">+ added</span> <NodeLink id={x} onSelect={onSelect} known={knownIds.has(x)} /></li>))}
            {c.upstreams.removed.map((x) => (<li key={`r${x}`}><span className="tag tag-removed">− removed</span> <NodeLink id={x} onSelect={onSelect} known={knownIds.has(x)} /></li>))}
          </ul>
        </div>
      )}
    </div>
  );
}
