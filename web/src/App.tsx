import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { fetchConfig, mockReason } from "./api";
import type { AppConfig, PRRef, Review, ScopeMode, Thread, ViewId } from "./types";
import { buildAdjacency, changedAncestors, changedOrder, computeScope, hiddenNeighbourCounts, isChanged, pipelineStats } from "./lib/graph";
import { useHashSelection } from "./hooks/useHashSelection";
import { useViewed } from "./hooks/useViewed";
import { useTheme } from "./hooks/useTheme";
import { readStorage, useStoredState, writeStorage } from "./hooks/storage";
import { useRoute } from "./hooks/useRoute";
import { browseRoute } from "./lib/route";
import { useReview, refKey } from "./hooks/useReview";
import { useConversation, type ConversationHandle } from "./hooks/useConversation";
import { buildPathIndex, conversationBadge, sortThreads, threadsByNode } from "./lib/conversation";
import { classifyFiles, isFileId, laneKey, pipeKey, threadsByFile } from "./lib/files";
import { fileSpecs, LANE_FOCUS_ID } from "./lib/fileLayout";
import { writeProgress } from "./lib/progress";
import { TopBar, type TopBarNav } from "./components/TopBar";
import { PRBrowser } from "./components/PRBrowser";
import { ReviewLoading } from "./components/ReviewLoading";
import { ReviewRefContext } from "./components/ReviewRefContext";
import { CommentingProvider } from "./components/CommentingProvider";
import { useCommenting } from "./components/CommentingContext";
import { Graph, type FocusRequest } from "./components/Graph";
import { GraphToolbar } from "./components/GraphToolbar";
import { DetailPanel } from "./components/DetailPanel";
import { FileDetailPanel } from "./components/FileDetailPanel";
import { ConversationDrawer } from "./components/ConversationDrawer";
import { FilesDrawer, FilesList, filesCount, type FilesContent } from "./components/FilesDrawer";
import { AIProvider } from "./components/AIProvider";
import { useAI, useAIRaw } from "./components/AIContext";
import { AIDrawer } from "./components/AIDrawer";
import { stepOrder, stepPosition } from "./lib/ai";

type ConfigState = { phase: "loading" } | { phase: "error"; message: string } | { phase: "ready"; config: AppConfig };

export default function App() {
  const [cfg, setCfg] = useState<ConfigState>({ phase: "loading" });
  const theme = useTheme();
  const { route, navigate } = useRoute();

  const loadConfig = useCallback(() => {
    setCfg({ phase: "loading" });
    fetchConfig()
      .then((r) => setCfg({ phase: "ready", config: r.config }))
      .catch((e: unknown) => setCfg({ phase: "error", message: e instanceof Error ? e.message : String(e) }));
  }, []);
  useEffect(loadConfig, [loadConfig]);

  const config = cfg.phase === "ready" ? cfg.config : null;
  const initial = config && !config.local ? config.initial : undefined;
  const landing = route.repo === "" && route.pr === null && route.view === null;
  useEffect(() => {
    if (initial && landing) navigate({ repo: initial.repo, pr: initial.number, view: null }, { replace: true });
  }, [initial, landing, navigate]);

  if (cfg.phase === "loading") {
    return (
      <div className="center-state" role="status">
        <div className="spinner" aria-hidden="true" />
        <p>Starting…</p>
      </div>
    );
  }
  if (cfg.phase === "error") {
    return (
      <div className="center-state" role="alert">
        <h2>Could not reach the breview server</h2>
        <p className="mono small error">{cfg.message}</p>
        <button type="button" className="btn primary" onClick={loadConfig}>Retry</button>
      </div>
    );
  }
  if (cfg.config.local) return <ReviewScreen pr={null} viewer="" theme={theme} />;

  const repo = route.repo || cfg.config.defaultRepo;
  if (route.pr !== null && repo) {
    return <ReviewScreen pr={{ repo, number: route.pr }} origin={route.view} viewer={cfg.config.viewer ?? ""} theme={theme} navigate={navigate} />;
  }
  if (initial && landing) return <div className="center-state" role="status"><div className="spinner" aria-hidden="true" /></div>;
  return (
    <PRBrowser
      route={route}
      defaultRepo={cfg.config.defaultRepo}
      banner={route.pr !== null ? `Pull request #${route.pr} needs a repository: pick one below.` : undefined}
      navigate={navigate}
      theme={theme.pref}
      onTheme={theme.cycle}
      version={cfg.config.version}
    />
  );
}

type ReviewNav = Omit<TopBarNav, "switcherOpen" | "onSwitcherOpen">;
type Nav = ReturnType<typeof useRoute>["navigate"];

/** One PR (or the single local review when `pr` is null): load, show progress, errors, then the workspace. */
function ReviewScreen({ pr, origin = null, viewer, theme, navigate }: { pr: PRRef | null; /** the cross-repo view this review was opened from */ origin?: ViewId | null; viewer: string; theme: ReturnType<typeof useTheme>; navigate?: Nav }) {
  const { state, reload, notice } = useReview(pr);
  const conversation = useConversation(pr); // in parallel with the review; never blocks the graph
  const key = refKey(pr);
  const allRoute = pr ? browseRoute(origin, pr.repo) : null;
  const back = navigate && allRoute ? () => navigate(allRoute) : undefined;

  useEffect(() => {
    if (state.phase === "ready") document.title = `${state.result.review.pr.title} · breview`;
    else document.title = pr ? `${pr.repo}#${pr.number} · breview` : "breview";
  }, [state, pr]);

  if (state.phase === "loading") return state.quiet ? <div className="center-state" aria-busy="true" /> : <ReviewLoading key={key} pr={pr} onBack={back} />;
  if (state.phase === "error") {
    return (
      <div className="center-state" role="alert">
        <h2>Could not load the review{pr ? ` for ${pr.repo}#${pr.number}` : ""}</h2>
        <p className="mono small error load-error">{state.message}</p>
        <div className="row">
          <button type="button" className="btn primary" onClick={() => reload(false)}>Retry</button>
          {back && <button type="button" className="btn" onClick={back}>Back to pull requests</button>}
        </div>
      </div>
    );
  }
  const nav: ReviewNav | null =
    navigate && pr && allRoute
      ? {
          // a PR picked from a cross-repo scope remembers that view as where "back" goes; one from the repo list keeps the current origin
          onOpenPR: (ref, from) => navigate({ repo: ref.repo, pr: ref.number, view: from ?? origin }),
          onAll: () => navigate(allRoute),
          allRoute,
          onRefresh: () => reload(true),
        }
      : null;
  return (
    <ReviewRefContext.Provider value={pr}>
      <CommentingProvider key={key} pr={pr} conversation={conversation} viewer={viewer} prUrl={state.result.review.pr.url}>
        <AIProvider key={key} pr={pr} review={state.result.review}>
          <Workspace review={state.result.review} banner={state.result.mock ? state.result.mockReason ?? mockReason() : undefined} theme={theme} nav={nav} conversation={conversation} />
        </AIProvider>
      </CommentingProvider>
      {notice && <div className="toast" role="status">{notice}</div>}
    </ReviewRefContext.Provider>
  );
}

const PANEL_KEY = "breview:panel-width";

function Workspace({ review, banner, theme, nav, conversation }: { review: Review; banner: string | undefined; theme: ReturnType<typeof useTheme>; nav: ReviewNav | null; conversation: ConversationHandle | null }) {
  const [mode, setMode] = useState<ScopeMode>("neighbours");
  const [pipelineId, setPipelineId] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const [selectedId, setSelectedId] = useHashSelection();
  const [filesOpen, setFilesOpen] = useState(false);
  const [convOpen, setConvOpen] = useState(false);
  const [switcherOpen, setSwitcherOpen] = useState(false);
  const [focus, setFocus] = useState<FocusRequest | null>(null);
  const [panelWidth, setPanelWidth] = useState(() => {
    const v = Number(readStorage(PANEL_KEY));
    return Number.isFinite(v) && v >= 320 ? v : 560;
  });
  const { viewed, toggle } = useViewed(review.pr);
  const [showFiles, setShowFiles] = useStoredState<boolean>("breview:show-files", true, (v): v is boolean => typeof v === "boolean");
  const [laneCollapsed, setLaneCollapsed] = useStoredState<boolean>("breview:files-lane-collapsed", false, (v): v is boolean => typeof v === "boolean");
  // the lane was opened for a selection or a "go to" without touching the remembered preference
  const [laneRevealed, setLaneRevealed] = useState(false);
  // "+N more" expansions of this PR; in memory only
  const [fileExpanded, setFileExpanded] = useState<ReadonlySet<string>>(new Set());
  const searchRef = useRef<HTMLInputElement>(null);
  const reveal = useCommenting()?.reveal ?? null;
  const ai = useAI();
  const aiRaw = useAIRaw();

  const adj = useMemo(() => buildAdjacency(review.nodes, review.edges), [review]);
  const byId = useMemo(() => new Map(review.nodes.map((n) => [n.id, n])), [review]);
  const pipeById = useMemo(() => new Map(review.pipelines.map((p) => [p.id, p])), [review]);
  const stats = useMemo(() => pipelineStats(review.pipelines, review.nodes), [review]);
  const order = useMemo(() => changedOrder(review.nodes, review.edges), [review]);
  const visible = useMemo(() => computeScope(review.nodes, adj, { mode, expanded, pipelineId }), [review, adj, mode, expanded, pipelineId]);
  const hiddenCounts = useMemo(() => hiddenNeighbourCounts(visible, adj), [visible, adj]);

  const convData = conversation?.state.phase === "ready" ? conversation.state.data : null;
  const pathIndex = useMemo(() => buildPathIndex(review.nodes), [review]);
  const nodeThreads = useMemo(() => {
    const m = threadsByNode(review.nodes, convData?.threads ?? []);
    for (const [id, list] of m) m.set(id, sortThreads(list));
    return m;
  }, [review, convData]);
  const threadCounts = useMemo(() => {
    const m = new Map<string, { open: number; total: number }>();
    for (const [id, list] of nodeThreads) m.set(id, { open: list.filter((t) => !t.isResolved).length, total: list.length });
    return m;
  }, [nodeThreads]);

  const fileThreadsRef = useRef<ReadonlyMap<string, Thread[]>>(new Map());
  // a thread marker in a diff was clicked: the asset panel shows threads of its own files; anything else lives in the Conversation drawer
  useEffect(() => {
    if (!reveal) return;
    const inPanel = selectedId !== null && ((nodeThreads.get(selectedId) ?? []).some((t) => t.id === reveal.id) || (fileThreadsRef.current.get(selectedId) ?? []).some((t) => t.id === reveal.id));
    if (inPanel) return;
    setFilesOpen(false);
    setConvOpen(true);
  }, [reveal]);

  const classified = useMemo(() => classifyFiles(review.pipelines, review.otherFiles), [review]);
  const noAssetChanges = review.nodes.every((n) => !isChanged(n));
  const filesShown = showFiles || noAssetChanges;
  const specs = useMemo(
    () => fileSpecs(classified, { show: filesShown, pipelineId, expanded: fileExpanded, laneCollapsed: laneCollapsed && !laneRevealed }),
    [classified, filesShown, pipelineId, fileExpanded, laneCollapsed, laneRevealed],
  );
  const fileThreads = useMemo(() => {
    const m = threadsByFile(classified.all, review.nodes, convData?.threads ?? []);
    for (const [id, list] of m) m.set(id, sortThreads(list));
    return m;
  }, [classified, review, convData]);
  const allThreads = useMemo(() => new Map([...nodeThreads, ...fileThreads]), [nodeThreads, fileThreads]);
  const allThreadCounts = useMemo(() => {
    const m = new Map(threadCounts);
    for (const [id, list] of fileThreads) m.set(id, { open: list.filter((t) => !t.isResolved).length, total: list.length });
    return m;
  }, [threadCounts, fileThreads]);

  const changedIds = useMemo(() => [...order, ...classified.all.map((f) => f.id)], [order, classified]);
  const reviewedCount = useMemo(() => changedIds.filter((id) => viewed.has(id)).length, [changedIds, viewed]);

  // lets the PR picker show "4 / 12 reviewed" for PRs you have started
  useEffect(() => {
    if (nav && changedIds.length > 0) writeProgress(review.pr.repo, review.pr.number, { reviewed: reviewedCount, total: changedIds.length });
  }, [nav, review.pr.repo, review.pr.number, reviewedCount, changedIds.length]);

  const filesContent = useMemo<FilesContent>(
    () => ({ pipelines: review.pipelines.filter((p) => p.definitionFile || (p.parseErrors && p.parseErrors.base !== p.parseErrors.head)), otherFiles: review.otherFiles }),
    [review],
  );
  const parseErrorPipes = review.pipelines.filter(
    // Broken the same way before and after the PR is not this PR's problem.
    (p) => p.parseErrors && p.parseErrors.base !== p.parseErrors.head,
  );
  fileThreadsRef.current = fileThreads;
  const selected = selectedId ? byId.get(selectedId) : undefined;
  const selectedFile = selectedId && isFileId(selectedId) ? classified.byId.get(selectedId) : undefined;

  const focusNode = useCallback((id: string) => setFocus((f) => ({ id, nonce: (f?.nonce ?? 0) + 1 })), []);

  /** Makes the card of a file visible (toggle on, lane open, group expanded, pipeline filter cleared) and pans to it. */
  const revealFile = useCallback(
    (id: string) => {
      const cf = classified.byId.get(id);
      if (!cf) return;
      setShowFiles(true);
      if (pipelineId !== null && (cf.placement.kind === "lane" || cf.placement.pipelineId !== pipelineId)) setPipelineId(null);
      const key = cf.placement.kind === "lane" ? laneKey(cf.placement.groupKey) : cf.placement.kind === "pipeline" ? pipeKey(cf.placement.pipelineId) : null;
      if (cf.placement.kind === "lane") setLaneRevealed(true);
      if (key) {
        const list = cf.placement.kind === "lane" ? classified.lane.find((g) => g.key === (cf.placement as { groupKey: string }).groupKey)?.files : classified.inPipeline.get((cf.placement as { pipelineId: string }).pipelineId);
        if (list && list.indexOf(cf) >= 11) setFileExpanded((prev) => new Set(prev).add(key));
      }
      focusNode(id);
    },
    [classified, pipelineId, setShowFiles, focusNode],
  );

  const toggleKey = useCallback((key: string, expanded: boolean) => {
    setFileExpanded((prev) => {
      const next = new Set(prev);
      if (expanded) next.add(key);
      else next.delete(key);
      return next;
    });
  }, []);
  const toggleLane = useCallback(() => {
    setLaneRevealed(false);
    setLaneCollapsed(!(laneCollapsed && !laneRevealed));
  }, [laneCollapsed, laneRevealed, setLaneCollapsed]);
  const goToLane = useCallback(() => {
    setShowFiles(true);
    setLaneRevealed(true);
    setPipelineId(null);
    setFocus((f) => ({ id: LANE_FOCUS_ID, nonce: (f?.nonce ?? 0) + 1 }));
  }, [setShowFiles]);

  const select = useCallback(
    (id: string | null, opts?: { focus?: boolean }) => {
      setSelectedId(id);
      if (id && opts?.focus && isFileId(id)) {
        revealFile(id);
        return;
      }
      if (id && opts?.focus) {
        const n = byId.get(id);
        if (n && !visible.has(id)) {
          setExpanded((prev) => new Set(prev).add(id));
        }
        if (n && pipelineId !== null && n.pipelineId !== pipelineId) setPipelineId(null);
        focusNode(id);
      }
    },
    [setSelectedId, byId, visible, pipelineId, focusNode, revealFile],
  );

  const expand = useCallback((id: string) => setExpanded((prev) => new Set(prev).add(id)), []);
  const changeMode = (m: ScopeMode) => {
    setMode(m);
    setExpanded(new Set());
  };

  // an id from a stale URL hash (or removed from scope) should not leave a ghost panel
  const selectedValid = selected !== undefined || selectedFile !== undefined;

  const aiStepIds = ai?.stepIds ?? null;
  const step = useCallback(
    (dir: 1 | -1) => {
      if (aiStepIds) {
        // the AI's suggested review order, until the reviewer stops it
        const next = stepOrder(aiStepIds, selectedId, dir, (id) => byId.has(id));
        if (next) select(next, { focus: true });
        return;
      }
      const list = [...order.filter((id) => visible.has(id)), ...specs.visible.map((f) => f.id)];
      if (!list.length) return;
      const i = selectedId ? list.indexOf(selectedId) : -1;
      const next = i === -1 ? (dir === 1 ? 0 : list.length - 1) : (i + dir + list.length) % list.length;
      const id = list[next];
      if (id) select(id, { focus: true });
    },
    [order, visible, specs, selectedId, select, aiStepIds, byId],
  );

  const openAI = useCallback(
    (open: boolean) => {
      if (!ai) return;
      if (open) {
        setConvOpen(false);
        setFilesOpen(false);
        setSwitcherOpen(false);
      }
      ai.setDrawerOpen(open);
    },
    [ai],
  );

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      const typing = t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.isContentEditable);
      if (ai?.consentOpen) return; // the consent dialog owns the keyboard
      if (e.key === "Escape") {
        if (switcherOpen) setSwitcherOpen(false);
        else if (ai?.drawerOpen) ai.setDrawerOpen(false);
        else if (convOpen) setConvOpen(false);
        else if (filesOpen) setFilesOpen(false);
        else if (selectedId) setSelectedId(null);
        return;
      }
      if (typing || e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.key === "j" || e.key === "n") step(1);
      else if (e.key === "k" || e.key === "p") step(-1);
      else if (e.key === "c" && conversation) {
        e.preventDefault();
        setFilesOpen(false);
        ai?.setDrawerOpen(false);
        setConvOpen((v) => !v);
      } else if (e.key === "a" && ai) {
        e.preventDefault();
        openAI(!ai.drawerOpen);
      } else if (e.key === "o" && nav) {
        e.preventDefault();
        setSwitcherOpen((v) => !v);
      } else if (e.key === "/") {
        e.preventDefault();
        searchRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [step, filesOpen, convOpen, conversation, selectedId, setSelectedId, switcherOpen, nav, ai, openAI]);

  // "Start a comment with this" on an AI question: the draft is already written, show the box it is in
  const commentRequests = ai?.commentRequests ?? 0;
  const seenCommentRequests = useRef(commentRequests);
  useEffect(() => {
    if (commentRequests === seenCommentRequests.current) return;
    seenCommentRequests.current = commentRequests;
    ai?.setDrawerOpen(false);
    setFilesOpen(false);
    if (!conversation) return;
    setConvOpen(true);
    // the box is far down the drawer: bring it into view once the drawer is there
    window.setTimeout(() => {
      const box = document.querySelector<HTMLTextAreaElement>(".add-comment .composer-input");
      box?.scrollIntoView({ block: "center" });
      box?.focus({ preventScroll: true });
    }, 80);
  }, [commentRequests, ai, conversation]);

  // keep focus on a freshly deep-linked node
  const didInitialFocus = useRef(false);
  useEffect(() => {
    // Only a node selected by the URL on load counts; a later first click must not pan.
    if (didInitialFocus.current) return;
    didInitialFocus.current = true;
    if (selected) {
      if (!visible.has(selected.id)) setExpanded((prev) => new Set(prev).add(selected.id));
      focusNode(selected.id);
    } else if (selectedFile) {
      revealFile(selectedFile.id);
    }
  }, [selected, selectedFile, visible, focusNode, revealFile]);

  const startResize = (e: React.PointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    const startX = e.clientX;
    const startW = panelWidth;
    let w = startW;
    const move = (ev: PointerEvent) => {
      w = Math.min(Math.max(startW + (startX - ev.clientX), 320), Math.max(window.innerWidth - 360, 320));
      setPanelWidth(w);
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      writeStorage(PANEL_KEY, String(Math.round(w)));
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  };

  const upstream = selected ? adj.up.get(selected.id) ?? [] : [];
  const downstream = selected ? adj.down.get(selected.id) ?? [] : [];
  const whyAncestors = useMemo(() => (selected && selected.impacted ? changedAncestors(selected.id, review.nodes, review.edges, adj) : []), [selected, review, adj]);

  return (
    <div className="app">
      <TopBar
        review={review}
        reviewed={reviewedCount}
        total={changedIds.length}
        otherFiles={classified.lane.reduce((n, g) => n + g.files.length, 0)}
        onGoToLane={goToLane}
        filesCount={filesCount(filesContent)}
        conversation={conversation && { count: convData ? conversationBadge(convData) : null, onOpen: () => { setFilesOpen(false); ai?.setDrawerOpen(false); setConvOpen(true); } }}
        onOpenFiles={() => { setConvOpen(false); ai?.setDrawerOpen(false); setFilesOpen(true); }}
        ai={ai && { onOpen: () => openAI(!ai.drawerOpen), running: ai.pr.state.phase === "running", ready: ai.pr.state.phase === "done" }}
        theme={theme.pref}
        onTheme={theme.cycle}
        nav={
          nav && {
            ...nav,
            switcherOpen,
            onSwitcherOpen: setSwitcherOpen,
            onOpenPR: (ref, from) => {
              setSwitcherOpen(false);
              if (ref.repo === review.pr.repo && ref.number === review.pr.number) return;
              nav.onOpenPR(ref, from);
            },
            onAll: () => {
              setSwitcherOpen(false);
              nav.onAll();
            },
          }
        }
      />
      {banner && <div className="banner">{banner}</div>}
      {parseErrorPipes.length > 0 && (
        <div className="warn-banner" role="alert">
          {parseErrorPipes.map((p) => (
            <div key={p.id}>
              <b>⚠ Parse error in pipeline {p.name}:</b>{" "}
              <span className="mono small">{[p.parseErrors?.base && `base: ${p.parseErrors.base}`, p.parseErrors?.head && `head: ${p.parseErrors.head}`].filter(Boolean).join("  |  ")}</span>
            </div>
          ))}
        </div>
      )}
      <div className="main">
        <div className="graph-col">
          {noAssetChanges && classified.all.length === 0 ? (
            <div className="empty">
              <h2>No asset changes in this PR</h2>
              <p className="muted">No Bruin assets were added, removed or modified. The changed files are listed below.</p>
              <FilesList content={filesContent} />
            </div>
          ) : (
            <>
              {noAssetChanges ? (
                <div className="gnote muted small">No Bruin assets changed in this PR. The changed files are below.</div>
              ) : (
                <GraphToolbar
                  mode={mode}
                  onMode={changeMode}
                  pipelines={stats}
                  pipelineId={pipelineId}
                  onPipeline={(id) => setPipelineId(id)}
                  nodes={review.nodes}
                  files={classified.all}
                  showFiles={showFiles}
                  onShowFiles={setShowFiles}
                  hasFiles={classified.all.length > 0}
                  visibleCount={visible.size}
                  onPick={(id) => select(id, { focus: true })}
                  searchRef={searchRef}
                />
              )}
              <div className="graph-wrap">
                <Graph
                  nodes={review.nodes}
                  edges={review.edges}
                  pipelines={review.pipelines}
                  adj={adj}
                  visible={visible}
                  hiddenCounts={hiddenCounts}
                  threadCounts={allThreadCounts}
                  selectedId={selectedValid ? selectedId : null}
                  viewed={viewed}
                  focus={focus}
                  fitKey={`${mode}|${pipelineId ?? ""}|${filesShown}`}
                  fileSpecs={specs}
                  classified={classified}
                  onToggleKey={toggleKey}
                  onToggleLane={toggleLane}
                  onFocusNode={focusNode}
                  onSelect={(id) => select(id)}
                  onExpand={expand}
                />
                {ai && aiStepIds && (
                  <div className="ai-step-pill" role="status">
                    <span>AI review order: step {stepPosition(aiStepIds, selectedId) || "–"} of {aiStepIds.length}</span>
                    <span className="muted small">j/k</span>
                    <button type="button" className="link small" onClick={() => openAI(true)}>Summary</button>
                    <button type="button" className="link small" onClick={() => ai.setStepIds(null)}>Stop</button>
                  </div>
                )}
                <div className="kbd-hint muted small">
                  j/k step through changes · / search{conversation ? " · c conversation" : ""}
                  {ai ? " · a AI summary" : aiRaw ? " · AI summary: install the claude or codex CLI and sign in, then reload" : ""}
                  {nav ? " · o switch PR" : ""} · Esc close
                </div>
              </div>
            </>
          )}
        </div>
        {selectedFile && (
          <>
            <div className="resizer" role="separator" aria-orientation="vertical" aria-label="Resize detail panel" onPointerDown={startResize} />
            <aside className="panel" style={{ width: panelWidth }} aria-label="File details">
              <FileDetailPanel
                key={selectedFile.id}
                item={selectedFile}
                prUrl={review.pr.url}
                threads={allThreads.get(selectedFile.id) ?? []}
                viewed={viewed.has(selectedFile.id)}
                onToggleViewed={() => toggle(selectedFile.id)}
                onClose={() => setSelectedId(null)}
                onToggleWide={() => {
                  const w = panelWidth > window.innerWidth * 0.6 ? 560 : Math.round(window.innerWidth * 0.7);
                  setPanelWidth(w);
                  writeStorage(PANEL_KEY, String(w));
                }}
              />
            </aside>
          </>
        )}
        {selected && (
          <>
            <div className="resizer" role="separator" aria-orientation="vertical" aria-label="Resize detail panel" onPointerDown={startResize} />
            <aside className="panel" style={{ width: panelWidth }} aria-label="Asset details">
              <DetailPanel
                node={selected}
                pipeline={selected.pipelineId ? pipeById.get(selected.pipelineId) : undefined}
                byId={byId}
                upstream={upstream}
                downstream={downstream}
                changedAncestors={whyAncestors}
                threads={nodeThreads.get(selected.id) ?? []}
                viewed={viewed.has(selected.id)}
                onToggleViewed={() => toggle(selected.id)}
                onSelect={(id) => select(id, { focus: true })}
                onClose={() => setSelectedId(null)}
                onToggleWide={() => {
                  const w = panelWidth > window.innerWidth * 0.6 ? 560 : Math.round(window.innerWidth * 0.7);
                  setPanelWidth(w);
                  writeStorage(PANEL_KEY, String(w));
                }}
              />
            </aside>
          </>
        )}
      </div>
      {convOpen && conversation && (
        <ConversationDrawer
          conversation={conversation}
          prUrl={review.pr.url}
          pathIndex={pathIndex}
          onGoToAsset={(id) => {
            setConvOpen(false);
            select(id, { focus: true });
          }}
          onClose={() => setConvOpen(false)}
        />
      )}
      {filesOpen && <FilesDrawer content={filesContent} onClose={() => setFilesOpen(false)} />}
      {ai?.drawerOpen && (
        <AIDrawer
          ai={ai}
          onGoToNode={(id) => {
            ai.setDrawerOpen(false);
            select(id, { focus: true });
          }}
          onClose={() => ai.setDrawerOpen(false)}
        />
      )}
    </div>
  );
}
