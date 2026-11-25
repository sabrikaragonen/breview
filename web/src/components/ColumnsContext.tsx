import { createContext, useContext } from "react";
import type { AssetNode } from "../types";
import type { ColumnImpact } from "../types/columns";
import { EMPTY_INDEX, type ActiveColumn, type ColumnIndex } from "../lib/columns";

/** Column-level review state shared by the canvas and the detail panel without threading props through both. */
export interface ColumnsCtx {
  impacts: readonly ColumnImpact[];
  index: ColumnIndex;
  byId: ReadonlyMap<string, AssetNode>;
  /** documentation hints are shown (a remembered setting) */
  showDocs: boolean;
  /** the column pinned by a click, in the panel or on a card */
  active: ActiveColumn | null;
  onActive: (a: ActiveColumn | null) => void;
  onSelect: (id: string) => void;
}

const EMPTY: ColumnsCtx = { impacts: [], index: EMPTY_INDEX, byId: new Map(), showDocs: true, active: null, onActive: () => undefined, onSelect: () => undefined };

export const ColumnsContext = createContext<ColumnsCtx>(EMPTY);
export const useColumns = (): ColumnsCtx => useContext(ColumnsContext);
