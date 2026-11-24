import { useCallback, useEffect, useMemo, useRef } from "react";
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
import { ancestors, descendants, type Adjacency } from "../lib/graph";
import { panTarget } from "../lib/viewport";
import { layoutGraph, NODE_H, NODE_W } from "../lib/layout";
import { AssetNodeCard, PipelineGroup, visualKind, type AssetFlowNode, type GroupFlowNode } from "./AssetNode";

const nodeTypes = { asset: AssetNodeCard, pipelineGroup: PipelineGroup };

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
  focus: FocusRequest | null;
  /** changes whenever the user switches scope/pipeline, triggering a fit-view */
  fitKey: string;
  onSelect: (id: string | null) => void;
  onExpand: (id: string) => void;
}

const MINIMAP_COLOR: Record<string, string> = {
  added: "var(--added)",
  removed: "var(--removed)",
  modified: "var(--modified)",
  impacted: "var(--impacted)",
  unchanged: "var(--minimap-neutral)",
  external: "var(--minimap-neutral)",
};

export function Graph(props: Props) {
  const { nodes, edges, pipelines, adj, visible, hiddenCounts, threadCounts, selectedId, viewed, focus, fitKey, onSelect, onExpand } = props;
  const rf = useReactFlow();

  const visibleNodes = useMemo(() => nodes.filter((n) => visible.has(n.id)), [nodes, visible]);
  const visibleEdges = useMemo(() => edges.filter((e) => visible.has(e.source) && visible.has(e.target)), [edges, visible]);
  const groupMode = useMemo(() => new Set(visibleNodes.map((n) => n.pipelineId).filter(Boolean)).size > 1, [visibleNodes]);

  // Only re-layout when the visible set (or its edges) changes, not on selection/viewed changes.
  const layout = useMemo(() => layoutGraph(visibleNodes, visibleEdges, groupMode), [visibleNodes, visibleEdges, groupMode]);
  const posById = useMemo(() => new Map(layout.nodes.map((l) => [l.id, l])), [layout]);

  const pathSet = useMemo(() => {
    if (!selectedId || !adj.up.has(selectedId)) return null;
    const s = new Set<string>([selectedId]);
    for (const a of ancestors(selectedId, adj)) s.add(a);
    for (const d of descendants(selectedId, adj)) s.add(d);
    return s;
  }, [selectedId, adj]);

  const flowNodes = useMemo<FlowNode[]>(() => {
    const out: FlowNode[] = [];
    const groupById = new Map(layout.groups.map((g) => [g.id, g]));
    const pipeById = new Map(pipelines.map((p) => [p.id, p]));
    for (const g of layout.groups) {
      const p = pipeById.get(g.id);
      const changed = visibleNodes.filter((n) => n.pipelineId === g.id && n.status !== "unchanged").length;
      const gn: GroupFlowNode = {
        id: `pipeline:${g.id}`,
        type: "pipelineGroup",
        position: { x: g.x, y: g.y },
        data: { label: p?.name ?? g.id, changed, hasError: Boolean(p?.parseErrors) },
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
          dim: pathSet !== null && !pathSet.has(n.id),
          viewed: viewed.has(n.id),
          hiddenCount: hiddenCounts.get(n.id) ?? 0,
          threads: threadCounts.get(n.id),
          onExpand,
        },
        selected: n.id === selectedId,
        draggable: false,
        width: NODE_W,
        height: NODE_H,
        ariaLabel: `${n.name}, ${visualKind(n)}`,
      };
      out.push(an);
    }
    return out;
  }, [layout, visibleNodes, posById, groupMode, pipelines, pathSet, viewed, hiddenCounts, threadCounts, selectedId, onExpand]);

  const flowEdges = useMemo<FlowEdge[]>(
    () =>
      visibleEdges.map((e) => {
        const inPath = pathSet !== null && pathSet.has(e.source) && pathSet.has(e.target);
        const dim = pathSet !== null && !inPath;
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
    [visibleEdges, pathSet],
  );

  // Geometry is fully known from the pure layout, so fit to it directly instead of
  // relying on React Flow's measurement timing.
  const bounds = useMemo(() => {
    let minX = Infinity;
    let minY = Infinity;
    let maxX = -Infinity;
    let maxY = -Infinity;
    for (const l of layout.nodes) {
      minX = Math.min(minX, l.x);
      minY = Math.min(minY, l.y);
      maxX = Math.max(maxX, l.x + NODE_W);
      maxY = Math.max(maxY, l.y + NODE_H);
    }
    for (const g of layout.groups) {
      minX = Math.min(minX, g.x);
      minY = Math.min(minY, g.y);
      maxX = Math.max(maxX, g.x + g.width);
      maxY = Math.max(maxY, g.y + g.height);
    }
    return Number.isFinite(minX) ? { x: minX, y: minY, width: maxX - minX, height: maxY - minY } : null;
  }, [layout]);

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
      const p = posById.get(focus.id);
      const host = hostRef.current;
      if (!p || !host) return;
      // Only navigation that starts outside the graph gets here, and it never zooms or moves a node that is already fully visible.
      const target = panTarget({ x: p.x, y: p.y, width: NODE_W, height: NODE_H }, rf.getViewport(), { width: host.clientWidth, height: host.clientHeight });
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
        if (n.type === "asset") onSelect(n.id);
      }}
      onPaneClick={() => onSelect(null)}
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
        nodeColor={(n) => (n.type === "asset" ? MINIMAP_COLOR[visualKind((n.data as { asset: AssetNode }).asset)] ?? "gray" : "transparent")}
        nodeStrokeWidth={0}
        maskColor="var(--minimap-mask)"
      />
    </ReactFlow>
    </div>
  );
}
