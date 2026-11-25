import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  Background,
  ControlButton,
  Controls,
  MarkerType,
  MiniMap,
  ReactFlow,
  useReactFlow,
  getViewportForBounds,
  type Edge as FlowEdge,
  type Node as FlowNode,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import type { AssetNode, Edge, Pipeline } from "../types";
import { ancestors, descendants, isChanged, type Adjacency } from "../lib/graph";
import { panTarget } from "../lib/viewport";
import { heightOf, layoutGraph, NODE_H, NODE_W } from "../lib/layout";
import { preserveAnchor } from "../lib/anchor";
import { cardHeight, colKey, isCardExpanded, relatedColumns, type ActiveColumn, type CardState, type ColumnIndex } from "../lib/columns";
import type { ColumnImpact } from "../types/columns";
import type { CardColsData, Highlight } from "./CardColumns";
import { FILE_H, FILE_W, LANE_FOCUS_ID, layoutCanvas, type FileSpecs } from "../lib/fileLayout";
import type { Classified } from "../lib/files";
import type { PipelineIssueInfo } from "../lib/validation";
import { AssetNodeCard, PipelineGroup, visualKind, type AssetFlowNode, type GroupFlowNode } from "./AssetNode";
import { FileCard, FileMoreCard, LaneNode, fileKind, type FileFlowNode, type LaneFlowNode, type MoreFlowNode } from "./FileNode";

const nodeTypes = { asset: AssetNodeCard, pipelineGroup: PipelineGroup, file: FileCard, fileMore: FileMoreCard, lane: LaneNode };

/** Column-level review wiring; omitted when the review has no column data. */
export interface GraphColumns {
  /** the toolbar's "Columns" toggle: expand every card that has columns */
  show: boolean;
  showDocs: boolean;
  impacts: readonly ColumnImpact[];
  index: ColumnIndex;
  /** the column pinned by a click (card or panel) */
  active: ActiveColumn | null;
  onActive: (a: ActiveColumn | null) => void;
}

export interface FocusRequest {
  id: string;
  nonce: number;
}

interface Props {
  nodes: AssetNode[];
  edges: Edge[];
  pipelines: Pipeline[];
  adj: Adjacency;
  visible: ReadonlySet<string>;
  hiddenCounts: ReadonlyMap<string, number>;
  threadCounts: ReadonlyMap<string, { open: number; total: number }>;
  selectedId: string | null;
  viewed: ReadonlySet<string>;
  /** viewed before, changed since */
  updated?: ReadonlySet<string>;
  /** shown only as context of the active filter: drawn dimmed */
  dimmed?: ReadonlySet<string>;
  focus: FocusRequest | null;
  /** changes whenever the user switches scope/pipeline, triggering a fit-view */
  fitKey: string;
  /** file cards: what to draw (see `fileSpecs`) and the classification it came from */
  fileSpecs: FileSpecs;
  classified: Classified;
  /** expand ("more" card) or collapse ("show fewer") a sub-group or a pipeline's file row */
  onToggleKey: (key: string, expanded: boolean) => void;
  onToggleLane: () => void;
  /** a card got keyboard focus: pan it into view (never on a click) */
  onFocusNode: (id: string) => void;
  onSelect: (id: string | null) => void;
  onExpand: (id: string) => void;
  columns?: GraphColumns;
  /** pipeline-level validation issues for the group headers, and how to open the list */
  validation?: { pipelines: ReadonlyMap<string, PipelineIssueInfo>; onOpen: () => void };
}

const NO_COLS: ReadonlySet<string> = new Set();

const MINIMAP_COLOR: Record<string, string> = {
  added: "var(--added)",
  removed: "var(--removed)",
  modified: "var(--modified)",
  impacted: "var(--impacted)",
  rendered: "var(--rendered)",
  unchanged: "var(--minimap-neutral)",
  external: "var(--minimap-neutral)",
};

export function Graph(props: Props) {
  const { nodes, edges, pipelines, adj, visible, hiddenCounts, threadCounts, selectedId, viewed, updated, dimmed, focus, fitKey, fileSpecs, classified, onToggleKey, onToggleLane, onFocusNode, onSelect, onExpand, validation } = props;
  const rf = useReactFlow();
  const colCtx = props.columns;

  // Card expansion: the toolbar toggle is the default, the chevron overrides it per card.
  const [override, setOverride] = useState<ReadonlyMap<string, boolean>>(new Map());
  const [showAll, setShowAll] = useState<ReadonlySet<string>>(new Set());
  const [hover, setHover] = useState<ActiveColumn | null>(null);
  const cardState = useMemo<CardState>(() => ({ global: colCtx?.show ?? false, override, showAll }), [colCtx?.show, override, showAll]);

  const visibleNodes = useMemo(() => nodes.filter((n) => visible.has(n.id)), [nodes, visible]);
  const visibleEdges = useMemo(() => edges.filter((e) => visible.has(e.source) && visible.has(e.target)), [edges, visible]);
  // a pipeline that hosts file cards needs its box even when it is the only one on the canvas
  const groupMode = useMemo(() => new Set(visibleNodes.map((n) => n.pipelineId).filter(Boolean)).size > 1 || fileSpecs.groups.length > 0, [visibleNodes, fileSpecs.groups.length]);

  // Only re-layout when the visible set (or its edges) changes, not on selection/viewed changes.
  // (and when a card expands: the only input that changes a card's height)
  const lineage = useMemo(() => layoutGraph(visibleNodes, visibleEdges, groupMode, (n) => cardHeight(n, cardState, NODE_H)), [visibleNodes, visibleEdges, groupMode, cardState]);
  const layout = useMemo(() => layoutCanvas(lineage, fileSpecs.groups, fileSpecs.lane), [lineage, fileSpecs]);
  const posById = useMemo(() => new Map(layout.nodes.map((l) => [l.id, l])), [layout]);
  const itemById = useMemo(() => new Map(layout.items.flatMap((i) => (i.kind === "file" ? [[i.id, i] as const] : []))), [layout]);


  // Keep the card the user just expanded/collapsed (or the selected one, when the toolbar toggle flips) where it is on screen.
  const anchorId = useRef<string | null>(null);
  const prevPos = useRef(posById);
  const prevShow = useRef(colCtx?.show);
  useLayoutEffect(() => {
    const before = prevPos.current;
    prevPos.current = posById;
    let id = anchorId.current;
    anchorId.current = null;
    if (!id && prevShow.current !== colCtx?.show && selectedId) id = selectedId;
    prevShow.current = colCtx?.show;
    if (!id) return;
    const b = before.get(id);
    const a = posById.get(id);
    if (!b || !a) return;
    const vp = rf.getViewport();
    const next = preserveAnchor(vp, b, a);
    if (next !== vp) void rf.setViewport(next);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [posById]);

  const onToggleCard = useCallback(
    (id: string) => {
      const n = nodes.find((x) => x.id === id);
      if (!n) return;
      anchorId.current = id;
      const open = isCardExpanded(n, { global: colCtx?.show ?? false, override, showAll });
      setOverride((m) => new Map(m).set(id, !open));
    },
    [nodes, colCtx?.show, override, showAll],
  );
  const onShowAll = useCallback((id: string) => {
    anchorId.current = id;
    setShowAll((s) => {
      const next = new Set(s);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  }, []);
  const onPickColumn = useCallback(
    (a: ActiveColumn) => {
      const cur = colCtx?.active;
      colCtx?.onActive(cur && cur.nodeId === a.nodeId && cur.column.toLowerCase() === a.column.toLowerCase() ? null : a);
    },
    [colCtx],
  );

  // Hovering or pinning a column highlights the columns it derives from and feeds, and dims everything else.
  const activeCol = colCtx ? hover ?? colCtx.active : null;
  const related = useMemo(() => (activeCol && colCtx ? relatedColumns(nodes, colCtx.impacts, activeCol) : null), [activeCol, colCtx, nodes]);

  const pathSet = useMemo(() => {
    if (!selectedId || !adj.up.has(selectedId)) return null;
    const s = new Set<string>([selectedId]);
    for (const a of ancestors(selectedId, adj)) s.add(a);
    for (const d of descendants(selectedId, adj)) s.add(d);
    return s;
  }, [selectedId, adj]);

  const cardCols = useCallback(
    (n: AssetNode): CardColsData => {
      const highlight = new Map<string, Highlight>();
      if (related && activeCol) {
        for (const c of n.columns ?? []) {
          const k = colKey(n.id, c.name);
          if (n.id === activeCol.nodeId && c.name.toLowerCase() === activeCol.column.toLowerCase()) highlight.set(c.name.toLowerCase(), "active");
          else if (related.up.has(k)) highlight.set(c.name.toLowerCase(), "up");
          else if (related.down.has(k)) highlight.set(c.name.toLowerCase(), "down");
        }
      }
      const docs = new Map<string, "warning" | "info">();
      if (colCtx?.showDocs) for (const i of n.docIssues ?? []) if (docs.get(i.column.toLowerCase()) !== "warning") docs.set(i.column.toLowerCase(), i.severity);
      return {
        expanded: isCardExpanded(n, cardState),
        showAll: showAll.has(n.id),
        breakingNode: colCtx?.index.breakingNodes.has(n.id) ?? false,
        breaking: colCtx?.index.breakingColumns.get(n.id) ?? NO_COLS,
        highlight,
        docs,
        onToggle: onToggleCard,
        onShowAll,
        onHover: setHover,
        onPick: onPickColumn,
      };
    },
    [related, activeCol, colCtx, cardState, showAll, onToggleCard, onShowAll, onPickColumn],
  );

  const flowNodes = useMemo<FlowNode[]>(() => {
    const out: FlowNode[] = [];
    const groupById = new Map(layout.groups.map((g) => [g.id, g]));
    const pipeById = new Map(pipelines.map((p) => [p.id, p]));
    for (const g of layout.groups) {
      const p = pipeById.get(g.id);
      const changed = visibleNodes.filter((n) => n.pipelineId === g.id && isChanged(n)).length;
      const def = fileSpecs.groups.find((x) => x.pipelineId === g.id)?.hasDefinition ? classified.definitions.get(g.id) : undefined;
      const gn: GroupFlowNode = {
        id: `pipeline:${g.id}`,
        type: "pipelineGroup",
        position: { x: g.x, y: g.y },
        data: {
          label: p?.name ?? g.id,
          changed,
          hasError: Boolean(p?.parseErrors),
          pipelineId: g.id,
          orphan: g.orphan,
          row: g.row ? { ...g.row, x: g.row.x - g.x, y: g.row.y - g.y } : null,
          onToggleKey,
          onSelectFile: onSelect,
          ...(validation?.pipelines.has(g.id) ? { validation: validation.pipelines.get(g.id), onOpenValidation: validation.onOpen } : {}),
          ...(def ? { definition: { file: def, viewed: viewed.has(def.id), updated: updated?.has(def.id), selected: def.id === selectedId, threads: threadCounts.get(def.id) } } : {}),
        },
        style: { width: g.width, height: g.height },
        width: g.width,
        height: g.height,
        draggable: false,
        selectable: false,
        focusable: false,
        zIndex: -1,
      };
      out.push(gn);
    }
    for (const n of visibleNodes) {
      const pos = posById.get(n.id);
      if (!pos) continue;
      const g = groupMode && n.pipelineId ? groupById.get(n.pipelineId) : undefined;
      const an: AssetFlowNode = {
        id: n.id,
        type: "asset",
        position: g ? { x: pos.x - g.x, y: pos.y - g.y } : { x: pos.x, y: pos.y },
        ...(g ? { parentId: `pipeline:${g.id}` } : {}),
        data: {
          asset: n,
          dim: related ? !related.nodes.has(n.id) : (pathSet !== null && !pathSet.has(n.id)) || (dimmed?.has(n.id) ?? false),
          viewed: viewed.has(n.id),
          updated: updated?.has(n.id),
          hiddenCount: hiddenCounts.get(n.id) ?? 0,
          threads: threadCounts.get(n.id),
          onExpand,
          ...(colCtx ? { cols: cardCols(n) } : {}),
        },
        selected: n.id === selectedId,
        draggable: false,
        width: NODE_W,
        height: heightOf(pos),
        ariaLabel: `${n.name}, ${visualKind(n)}`,
      };
      out.push(an);
    }
    // a child must come after its parent
    if (layout.lane) {
      const l = layout.lane;
      const ln: LaneFlowNode = {
        id: "lane",
        type: "lane",
        position: { x: l.x, y: l.y },
        data: { collapsed: l.collapsed, total: l.total, sections: l.sections, onToggleLane, onToggleKey },
        style: { width: l.width, height: l.height },
        width: l.width,
        height: l.height,
        draggable: false,
        selectable: false,
        focusable: false,
        zIndex: -1,
      };
      out.unshift(ln);
    }
    for (const it of layout.items) {
      const parent = it.parent === "lane" ? layout.lane : groupById.get(it.parent.replace(/^pipeline:/, ""));
      if (!parent) continue;
      const position = { x: it.x - parent.x, y: it.y - parent.y };
      if (it.kind === "more") {
        const mn: MoreFlowNode = { id: `more:${it.key}`, type: "fileMore", position, parentId: it.parent, data: { expandKey: it.key, count: it.count, onToggleKey }, draggable: false, selectable: false, focusable: false, width: FILE_W, height: FILE_H };
        out.push(mn);
        continue;
      }
      const cf = classified.byId.get(it.id);
      if (!cf) continue;
      const fnode: FileFlowNode = {
        id: it.id,
        type: "file",
        position,
        parentId: it.parent,
        data: { file: cf, viewed: viewed.has(it.id), updated: updated?.has(it.id), dim: dimmed?.has(it.id), threads: threadCounts.get(it.id), onKeyboardFocus: onFocusNode },
        selected: it.id === selectedId,
        draggable: false,
        focusable: false,
        width: FILE_W,
        height: FILE_H,
      };
      out.push(fnode);
    }
    return out;
  }, [layout, visibleNodes, posById, groupMode, pipelines, pathSet, related, cardCols, colCtx, viewed, updated, dimmed, hiddenCounts, threadCounts, selectedId, onExpand, onSelect, onToggleKey, onToggleLane, onFocusNode, classified, fileSpecs.groups, validation]);

  const flowEdges = useMemo<FlowEdge[]>(
    () =>
      visibleEdges.map((e) => {
        const set = related?.nodes ?? pathSet;
        const inPath = set !== null && set.has(e.source) && set.has(e.target);
        const dim = set !== null && !inPath;
        return {
          id: e.id,
          source: e.source,
          target: e.target,
          className: `edge-${e.status}${dim ? " edge-dim" : ""}${inPath ? " edge-hl" : ""}`,
          markerEnd: { type: MarkerType.ArrowClosed, width: 14, height: 14, color: `var(--edge-${e.status})` },
          focusable: false,
          selectable: false,
          zIndex: inPath ? 5 : 0,
        };
      }),
    [visibleEdges, pathSet, related],
  );

  // Geometry is fully known from the pure layout, so fit to it directly instead of
  // relying on React Flow's measurement timing. The bounds include the file lane.
  const bounds = layout.bounds;

  const hostRef = useRef<HTMLDivElement>(null);
  const viewportFor = useCallback((b: { x: number; y: number; width: number; height: number }) => {
    const w = hostRef.current?.clientWidth || 1000;
    const h = hostRef.current?.clientHeight || 700;
    // pad the bounds ourselves: the `padding` argument's units differ between versions
    const padX = Math.max(40, b.width * 0.05);
    const padY = Math.max(40, b.height * 0.05);
    const padded = { x: b.x - padX, y: b.y - padY, width: b.width + padX * 2, height: b.height + padY * 2 };
    return getViewportForBounds(padded, w, h, 0.03, 1.1, 0);
  }, []);

  const boundsRef = useRef(bounds);
  boundsRef.current = bounds;
  const lastFitKey = useRef<string | null>(null);
  useEffect(() => {
    if (lastFitKey.current === fitKey) return;
    const first = lastFitKey.current === null;
    const t = window.setTimeout(() => {
      lastFitKey.current = fitKey;
      const b = boundsRef.current;
      if (b) void rf.setViewport(viewportFor(b), { duration: first ? 0 : 250 });
    }, 30);
    return () => window.clearTimeout(t);
  }, [fitKey, rf, viewportFor]);

  const fitAll = useCallback(() => {
    if (boundsRef.current) void rf.setViewport(viewportFor(boundsRef.current), { duration: 250 });
  }, [rf, viewportFor]);

  useEffect(() => {
    if (!focus) return;
    const t = window.setTimeout(() => {
      const host = hostRef.current;
      if (!host) return;
      if (focus.id === LANE_FOCUS_ID) {
        // explicit navigation to the lane: bring its title bar and the first rows to the top of the canvas
        const l = layout.lane;
        if (!l) return;
        const top = { x: l.x, y: l.y, width: l.width, height: Math.min(l.height, Math.max(l.width / 2.2, 120)) };
        void rf.setViewport(viewportFor(top), { duration: 300 });
        return;
      }
      const card = itemById.get(focus.id);
      const p = card ? { x: card.x, y: card.y } : posById.get(focus.id);
      if (!p) return;
      const size = card ? { width: FILE_W, height: FILE_H } : { width: NODE_W, height: NODE_H };
      // Only navigation that starts outside the graph gets here, and it never zooms or moves a node that is already fully visible.
      const target = panTarget({ x: p.x, y: p.y, ...size }, rf.getViewport(), { width: host.clientWidth, height: host.clientHeight });
      if (target) void rf.setViewport(target, { duration: 300 });
    }, 40);
    return () => window.clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focus]);

  return (
    <div ref={hostRef} className="rf-host">
    <ReactFlow
      nodes={flowNodes}
      edges={flowEdges}
      nodeTypes={nodeTypes}
      onNodeClick={(_, n) => {
        if (n.type === "asset" || n.type === "file") onSelect(n.id);
      }}
      onPaneClick={() => {
        onSelect(null);
        colCtx?.onActive(null);
      }}
      autoPanOnNodeFocus={false}
      nodesDraggable={false}
      nodesConnectable={false}
      minZoom={0.05}
      maxZoom={2}
      onlyRenderVisibleElements={flowNodes.length > 150}
      proOptions={{ hideAttribution: true }}
      deleteKeyCode={null}
    >
      <Background gap={20} size={1} />
      <Controls showInteractive={false} showFitView={false} position="bottom-left">
        <ControlButton onClick={fitAll} title="Fit view" aria-label="Fit view">
          <span aria-hidden="true">⤢</span>
        </ControlButton>
      </Controls>
      <MiniMap
        pannable
        zoomable
        position="bottom-right"
        nodeColor={(n) => {
          if (n.type === "asset") return MINIMAP_COLOR[visualKind((n.data as { asset: AssetNode }).asset)] ?? "gray";
          if (n.type === "file") return MINIMAP_COLOR[fileKind((n.data as { file: Classified["all"][number] }).file)] ?? "gray";
          return "transparent";
        }}
        nodeStrokeWidth={0}
        maskColor="var(--minimap-mask)"
      />
    </ReactFlow>
    </div>
  );
}
