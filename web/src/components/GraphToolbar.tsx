import { useMemo, useRef, useState } from "react";
import type { AssetNode, ScopeMode } from "../types";
import type { PipelineStat } from "../lib/graph";

const MODES: { id: ScopeMode; label: string }[] = [
  { id: "neighbours", label: "Changed + neighbours" },
  { id: "changed", label: "Changed only" },
  { id: "full", label: "Full lineage" },
];

interface Props {
  mode: ScopeMode;
  onMode: (m: ScopeMode) => void;
  pipelines: PipelineStat[];
  pipelineId: string | null;
  onPipeline: (id: string | null) => void;
  nodes: AssetNode[];
  visibleCount: number;
  onPick: (id: string) => void;
  searchRef: React.RefObject<HTMLInputElement | null>;
}

export function GraphToolbar(p: Props) {
  const [q, setQ] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const listId = "search-results";
  const results = useMemo(() => {
    const s = q.trim().toLowerCase();
    if (!s) return [];
    return p.nodes
      .filter((n) => n.name.toLowerCase().includes(s))
      .sort((a, b) => Number(b.name.toLowerCase().startsWith(s)) - Number(a.name.toLowerCase().startsWith(s)) || a.name.localeCompare(b.name))
      .slice(0, 8);
  }, [q, p.nodes]);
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
      <span className="muted small nodecount">{p.visibleCount} shown</span>
      <div className="search">
        <input
          ref={p.searchRef}
          type="search"
          placeholder="Search assets  ( / )"
          aria-label="Search assets"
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
              <li key={n.id} role="option" aria-selected={i === active} className={i === active ? "on" : ""} onMouseDown={() => pick(n.id)} onMouseEnter={() => setActive(i)}>
                <span className="mono">{n.name}</span>
                <span className={`tag tag-${n.external ? "external" : n.status === "unchanged" && n.impacted ? "impacted" : n.status}`}>
                  {n.external ? "external" : n.status === "unchanged" && n.impacted ? "impacted" : n.status}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}
