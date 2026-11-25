import { useCallback, useMemo, useState } from "react";
import type { AssetNode, Review } from "../types";
import { buildColumnIndex, type ActiveColumn } from "../lib/columns";
import type { ColumnsToolbar } from "../components/GraphToolbar";
import type { GraphColumns } from "../components/Graph";
import type { ColumnsCtx } from "../components/ColumnsContext";
import { useStoredState } from "./storage";

const isBool = (v: unknown): v is boolean => typeof v === "boolean";

/**
 * All column-level review state of a workspace: the remembered toolbar settings, the pinned column, the
 * "breaking only" filter and the pieces handed to the toolbar, canvas, top bar and detail panel. `enabled` is
 * false for reviews without column data (older cache entries, a bruin without --column-lineage), in which
 * case nothing column-related is drawn.
 */
export function useColumnReview(review: Review, byId: ReadonlyMap<string, AssetNode>) {
  const [showColumns, setShowColumns] = useStoredState<boolean>("breview:columns", false, isBool);
  const [showDocs, setShowDocs] = useStoredState<boolean>("breview:col-docs", true, isBool);
  const [breakingOnly, setBreakingOnly] = useState(false);
  const [active, setActive] = useState<ActiveColumn | null>(null);

  const impacts = useMemo(() => review.columnImpacts ?? [], [review]);
  const index = useMemo(() => buildColumnIndex(impacts), [impacts]);
  const hasColumns = useMemo(() => review.nodes.some((n) => (n.columns?.length ?? 0) > 0), [review]);
  const hasDocs = useMemo(() => review.nodes.some((n) => (n.docIssues?.length ?? 0) > 0), [review]);
  const enabled = hasColumns || impacts.length > 0;

  /** "Breaking only" replaces the scope by the assets involved in a breaking column change; when "Only with issues" is on too, the two intersect. */
  const filterVisible = useCallback(
    (visible: ReadonlySet<string>, intersect: boolean): ReadonlySet<string> => {
      if (!breakingOnly || index.breakingNodes.size === 0) return visible;
      const ids = [...index.breakingNodes].filter((id) => byId.has(id));
      return new Set(intersect ? ids.filter((id) => visible.has(id)) : ids);
    },
    [breakingOnly, index, byId],
  );

  const toolbar: ColumnsToolbar | undefined = enabled
    ? {
        show: showColumns,
        onShow: setShowColumns,
        breakingCount: index.breakingNodes.size,
        breakingOnly: breakingOnly && index.breakingNodes.size > 0,
        onBreakingOnly: setBreakingOnly,
        hasDocs,
        showDocs,
        onShowDocs: setShowDocs,
        ...(review.columnLineage && !review.columnLineage.available ? { lineageNote: review.columnLineage.reason ?? "unavailable" } : {}),
      }
    : undefined;

  const graph: GraphColumns | undefined = enabled ? { show: showColumns, showDocs, impacts, index, active, onActive: setActive } : undefined;

  const context = (onSelect: (id: string) => void): ColumnsCtx => ({ impacts, index, byId, showDocs, active, onActive: setActive, onSelect });

  return { enabled, impacts, index, active, setActive, filterVisible, toolbar, graph, context };
}
