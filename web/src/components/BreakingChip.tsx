import { useEffect, useRef, useState } from "react";
import type { AssetNode } from "../types";
import type { ColumnImpact } from "../types/columns";
import { changeVerb, isBreaking } from "../lib/columns";

interface Props {
  impacts: readonly ColumnImpact[];
  byId: ReadonlyMap<string, AssetNode>;
  onPick: (nodeId: string, column: string) => void;
  /** narrow top bar: "N breaking" instead of "N breaking column changes" */
  short?: boolean;
}

const nameOf = (byId: ReadonlyMap<string, AssetNode>, id: string): string => byId.get(id)?.name ?? id;

/** Targets as "asset.column" (or just the asset when it only filters/joins on the column). */
export function usedBy(i: ColumnImpact, byId: ReadonlyMap<string, AssetNode>): string[] {
  return i.affected.flatMap((a) => (a.columns.length > 0 ? a.columns.map((c) => `${nameOf(byId, a.nodeId)}.${c}`) : [nameOf(byId, a.nodeId)]));
}

/** "N breaking column changes" in the top bar, with the list as a popover. */
export function BreakingChip({ impacts, byId, onPick, short = false }: Props) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return;
    const down = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        setOpen(false);
      }
    };
    document.addEventListener("mousedown", down);
    document.addEventListener("keydown", key, true);
    return () => {
      document.removeEventListener("mousedown", down);
      document.removeEventListener("keydown", key, true);
    };
  }, [open]);
  const breaking = impacts.filter(isBreaking);
  const others = impacts.filter((i) => !isBreaking(i));
  if (impacts.length === 0) return null;
  const item = (i: ColumnImpact) => (
    <button key={`${i.nodeId}:${i.column}`} type="button" className="breaking-item" onClick={() => { setOpen(false); onPick(i.nodeId, i.column); }}>
      <span className="mono">{nameOf(byId, i.nodeId)}.{i.column}</span> {changeVerb(i)}
      {isBreaking(i) ? (
        <span className="via"> → used by <span className="mono">{usedBy(i, byId).join(", ")}</span></span>
      ) : (
        <span className="via"> · no downstream use detected{i.unverified && i.unverified.length > 0 ? `, ${i.unverified.length} asset${i.unverified.length > 1 ? "s" : ""} without column lineage` : ""}</span>
      )}
    </button>
  );
  return (
    <span className="breaking-wrap" ref={ref}>
      {breaking.length > 0 ? (
        <button type="button" className="chip chip-btn chip-breaking" aria-expanded={open} onClick={() => setOpen(!open)} title="Removed, renamed or retyped columns that downstream assets use">
          {short ? `${breaking.length} breaking` : `${breaking.length} breaking column change${breaking.length === 1 ? "" : "s"}`}
        </button>
      ) : (
        <button type="button" className="chip chip-btn" aria-expanded={open} onClick={() => setOpen(!open)} title="Removed, renamed or retyped columns. No downstream use was detected, which is not proof that nothing uses them (assets without column lineage cannot be checked)">
          {short ? `${others.length} col. change${others.length === 1 ? "" : "s"}` : `${others.length} column change${others.length === 1 ? "" : "s"}`}
        </button>
      )}
      {open && (
        <div className={`breaking-pop${short ? " narrow" : ""}`} role="dialog" aria-label="Column changes">
          {breaking.length > 0 && <h5>Breaking (used downstream)</h5>}
          {breaking.map(item)}
          {others.length > 0 && <h5>No downstream use detected</h5>}
          {others.map(item)}
        </div>
      )}
    </span>
  );
}
