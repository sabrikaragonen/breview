import { useMemo, useRef, useState } from "react";
import type { AssetNode, ScopeMode } from "../types";
import type { PipelineStat } from "../lib/graph";
import { baseName, searchFiles, type ChangedFile } from "../lib/files";

interface Hit {
  id: string;
  label: string;
  tag: string;
  file: boolean;
}

const MODES: { id: ScopeMode; label: string }[] = [
  { id: "neighbours", label: "Changed + neighbours" },
  { id: "changed", label: "Changed only" },
  { id: "full", label: "Full lineage" },
];

/** Column-level controls; absent when the review has no column data. */
export interface ColumnsToolbar {
  show: boolean;
  onShow: (v: boolean) => void;
  /** number of assets involved in a breaking column change; the filter is offered when > 0 */
  breakingCount: number;
  breakingOnly: boolean;
  onBreakingOnly: (v: boolean) => void;
  /** some asset carries documentation findings; the setting is offered */
  hasDocs: boolean;
  showDocs: boolean;
  onShowDocs: (v: boolean) => void;
  /** why column lineage is missing, when it is */
  lineageNote?: string;
}

interface Props {
  columns?: ColumnsToolbar;
  mode: ScopeMode;
  onMode: (m: ScopeMode) => void;
  pipelines: PipelineStat[];
  pipelineId: string | null;
  onPipeline: (id: string | null) => void;
  nodes: AssetNode[];
  /** every changed file that is not an asset, for search */
  files: ChangedFile[];
  showFiles: boolean;
  onShowFiles: (v: boolean) => void;
  hasFiles: boolean;
  visibleCount: number;
  onPick: (id: string) => void;
  searchRef: React.RefObject<HTMLInputElement | null>;
  /** "Only with issues": shown when validation found something; `count` assets have issues */
  issueFilter?: { on: boolean; count: number; onChange: (on: boolean) => void };
  /** the All / Unreviewed / Updated filter (and its status text) */
  itemFilter?: React.ReactNode;
}

export function GraphToolbar(p: Props) {
  const [q, setQ] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const listId = "search-results";
  const results = useMemo<Hit[]>(() => {
    const s = q.trim().toLowerCase();
    if (!s) return [];
    const assets: Hit[] = p.nodes
      .filter((n) => n.name.toLowerCase().includes(s))
      .sort((a, b) => Number(b.name.toLowerCase().startsWith(s)) - Number(a.name.toLowerCase().startsWith(s)) || a.name.localeCompare(b.name))
      .slice(0, 8)
      .map((n) => ({ id: n.id, label: n.name, tag: n.external ? "external" : n.status === "unchanged" && n.renderedOnly ? "rendered" : n.status === "unchanged" && n.impacted ? "impacted" : n.status, file: false }));
    const files: Hit[] = searchFiles(p.files, q, 8).map((f) => ({ id: f.id, label: f.path, tag: f.file.status === "renamed" ? "modified" : f.file.status, file: true }));
    // keep room for both kinds
    return [...assets.slice(0, files.length > 0 ? 5 : 8), ...files.slice(0, assets.length > 0 ? 3 : 8)];
  }, [q, p.nodes, p.files]);
  const blurTimer = useRef<number | undefined>(undefined);

  const pick = (id: string) => {
    p.onPick(id);
    setQ("");
    setOpen(false);
    p.searchRef.current?.blur();
  };

  // A repo can hold hundreds of pipelines; only offer the ones this PR touches.
  const visiblePipes = p.pipelines.filter((s) => s.hasChanges || s.id === p.pipelineId);
  const showTabs = visiblePipes.length > 1;

  return (
    <div className="gtoolbar">
      <div className="segmented" role="radiogroup" aria-label="Graph scope">
        {MODES.map((m) => (
          <button
            key={m.id}
            type="button"
            role="radio"
            aria-checked={p.mode === m.id}
            className={p.mode === m.id ? "on" : ""}
            onClick={() => p.onMode(m.id)}
          >
            {m.label}
          </button>
        ))}
      </div>
      {showTabs && (
        <div className="pipetabs" role="tablist" aria-label="Pipeline filter">
          <button type="button" role="tab" aria-selected={p.pipelineId === null} className={p.pipelineId === null ? "on" : ""} onClick={() => p.onPipeline(null)}>
            All
          </button>
          {visiblePipes.map((s) => (
            <button
              key={s.id}
              type="button"
              role="tab"
              aria-selected={p.pipelineId === s.id}
              className={p.pipelineId === s.id ? "on" : ""}
              onClick={() => p.onPipeline(s.id)}
              title={s.id}
            >
              {s.name}
              {s.changed > 0 && <span className="count">{s.changed}</span>}
            </button>
          ))}
        </div>
      )}
      {p.hasFiles && (
        <button type="button" className={`btn toggle${p.showFiles ? " on" : ""}`} aria-pressed={p.showFiles} onClick={() => p.onShowFiles(!p.showFiles)} title="Show the changed files that are not assets as cards on the canvas">
          Files
        </button>
      )}
      {p.issueFilter && (
        <button type="button" className={`btn toggle${p.issueFilter.on ? " on" : ""}`} aria-pressed={p.issueFilter.on} onClick={() => p.issueFilter?.onChange(!p.issueFilter.on)} title="Show only the assets with validation issues">
          Only with issues<span className="count">{p.issueFilter.count}</span>
        </button>
      )}
      {p.itemFilter}
      {p.columns && <ColumnControls c={p.columns} />}
      <span className="muted small nodecount">{p.visibleCount} shown</span>
      <div className="search">
        <input
          ref={p.searchRef}
          type="search"
          placeholder={p.hasFiles ? "Search assets and files  ( / )" : "Search assets  ( / )"}
          aria-label={p.hasFiles ? "Search assets and files" : "Search assets"}
          role="combobox"
          aria-expanded={open && results.length > 0}
          aria-controls={listId}
          value={q}
          onChange={(e) => {
            setQ(e.target.value);
            setOpen(true);
            setActive(0);
          }}
          onFocus={() => {
            window.clearTimeout(blurTimer.current);
            setOpen(true);
          }}
          onBlur={() => {
            blurTimer.current = window.setTimeout(() => setOpen(false), 120);
          }}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setActive((a) => Math.min(a + 1, results.length - 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setActive((a) => Math.max(a - 1, 0));
            } else if (e.key === "Enter") {
              const r = results[active];
              if (r) pick(r.id);
            } else if (e.key === "Escape") {
              setQ("");
              setOpen(false);
              e.currentTarget.blur();
              e.stopPropagation();
            }
          }}
        />
        {open && results.length > 0 && (
          <ul id={listId} className="search-results" role="listbox">
            {results.map((n, i) => (
              <li key={n.id} role="option" aria-selected={i === active} className={i === active ? "on" : ""} onMouseDown={() => pick(n.id)} onMouseEnter={() => setActive(i)} title={n.label}>
                <span className="mono sr-name">{n.file ? <><span className="muted">{n.label.slice(0, n.label.length - baseName(n.label).length)}</span>{baseName(n.label)}</> : n.label}</span>
                <span className={`tag tag-${n.tag}`}>{n.file ? "file · " : ""}{n.tag}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}

function ColumnControls({ c }: { c: ColumnsToolbar }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" className={`btn toggle${c.show ? " on" : ""}`} aria-pressed={c.show} onClick={() => c.onShow(!c.show)} title="List the columns on every asset card (changed ones first)">
        Columns
      </button>
      {c.breakingCount > 0 && (
        <button type="button" className={`btn toggle danger${c.breakingOnly ? " on" : ""}`} aria-pressed={c.breakingOnly} onClick={() => c.onBreakingOnly(!c.breakingOnly)} title="Show only the assets involved in a breaking column change">
          Breaking only
          <span className="count">{c.breakingCount}</span>
        </button>
      )}
      <div className="col-settings">
        <button type="button" className={`btn icon${open ? " on" : ""}`} aria-label="Column review settings" aria-expanded={open} title="Column review settings" onClick={() => setOpen(!open)}>
          ⚙
        </button>
        {open && (
          <div className="col-settings-pop" role="dialog" aria-label="Column review settings">
            <label>
              <input type="checkbox" checked={c.showDocs} onChange={(e) => c.onShowDocs(e.target.checked)} />
              <span>
                Show documentation hints
                <span className="muted small"> (advisory, never errors){c.hasDocs ? "" : "; none in this PR"}</span>
              </span>
            </label>
            {c.lineageNote && <p className="muted small">Column lineage: {c.lineageNote}</p>}
          </div>
        )}
      </div>
    </>
  );
}
