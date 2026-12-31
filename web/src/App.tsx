import { useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { mockReason } from "./api";
import { useAuthGate } from "./hooks/useAuthGate";
import { HostedContext } from "./components/HostedContext";
import { SignIn } from "./components/SignIn";
import { getToken } from "./lib/auth";
import type { PRRef, Review, ScopeMode, Thread, ViewId } from "./types";
import { buildAdjacency, changedAncestors, changedOrder, computeScope, hiddenNeighbourCounts, isChanged, pipelineStats } from "./lib/graph";
import { useHashSelection } from "./hooks/useHashSelection";
import { useViewed } from "./hooks/useViewed";
import { useItemFilter, useVisit } from "./hooks/useVisit";
import { changedSinceVisit, filterIds, stepIds, visitSummary } from "./lib/visit";
import { fingerprintOr, progressOf } from "./lib/viewedState";
import { restrictClassified, restrictScope } from "./lib/itemFilter";
import { SinceBanner } from "./components/SinceBanner";
import { ItemFilterControl } from "./components/ItemFilterControl";
import { useTheme } from "./hooks/useTheme";
import { readStorage, useStoredState, writeStorage } from "./hooks/storage";
import { useRoute } from "./hooks/useRoute";
import { browseRoute } from "./lib/route";
import { useReview, refKey } from "./hooks/useReview";
import { useConversation, type ConversationHandle } from "./hooks/useConversation";
import { useChecks, type ChecksHandle } from "./hooks/useChecks";
import { countWithIssues, issuesForNode, nodesWithIssues, pipelineHeaders, type PlacedIssue } from "./lib/validation";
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
import { useColumnReview } from "./hooks/useColumnReview";
import { ColumnsContext } from "./components/ColumnsContext";
import { PendingReviewProvider } from "./components/PendingReviewProvider";
import { usePendingReview } from "./components/PendingReviewContext";
import { PendingCountsContext } from "./components/PendingBadge";
import { ReviewDialog } from "./components/ReviewDialog";
import { pendingByCard, pendingCounts } from "./lib/pendingGroups";
import { viewerReviewLabel } from "./lib/reviewEdit";
import { FilesDrawer, FilesList, filesCount, type FilesContent } from "./components/FilesDrawer";
import { AIProvider } from "./components/AIProvider";
import { useAI, useAIRaw } from "./components/AIContext";
import { AIDrawer } from "./components/AIDrawer";
import { stepOrder, stepPosition } from "./lib/ai";

export default function App() {
  const { state: cfg, reload: loadConfig, signIn, signOut } = useAuthGate();
  const theme = useTheme();
  const { route, navigate } = useRoute();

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
        {getToken() && <button type="button" className="btn" onClick={signOut}>Sign out</button>}
      </div>
    );
  }
  if (cfg.phase === "signin") return <SignIn rejected={cfg.rejected} onSubmit={signIn} />;
  // local mode has no session, and the context then keeps its null default
  const hosted = (page: ReactNode) => <HostedContext.Provider value={cfg.session}>{page}</HostedContext.Provider>;
  if (cfg.config.local) return hosted(<ReviewScreen pr={null} viewer="" theme={theme} />);

  const repo = route.repo || cfg.config.defaultRepo;
  if (route.pr !== null && repo) {
    return hosted(<ReviewScreen pr={{ repo, number: route.pr }} origin={route.view} viewer={cfg.config.viewer ?? ""} theme={theme} navigate={navigate} />);
  }
  if (initial && landing) return <div className="center-state" role="status"><div className="spinner" aria-hidden="true" /></div>;
  return hosted(
    <PRBrowser
      route={route}
      defaultRepo={cfg.config.defaultRepo}
      banner={route.pr !== null ? `Pull request #${route.pr} needs a repository: pick one below.` : undefined}
      navigate={navigate}
      theme={theme.pref}
      onTheme={theme.cycle}
      version={cfg.config.version}
    />,
  );
}

type ReviewNav = Omit<TopBarNav, "switcherOpen" | "onSwitcherOpen">;
type Nav = ReturnType<typeof useRoute>["navigate"];

/** One PR (or the single local review when `pr` is null): load, show progress, errors, then the workspace. */
function ReviewScreen({ pr, origin = null, viewer, theme, navigate }: { pr: PRRef | null; /** the cross-repo view this review was opened from */ origin?: ViewId | null; viewer: string; theme: ReturnType<typeof useTheme>; navigate?: Nav }) {
  const { state, reload, notice } = useReview(pr);
  const conversation = useConversation(pr); // in parallel with the review; never blocks the graph
  const checks = useChecks(pr); // CI status, same; null in local mode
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
        <PendingReviewProvider key={key} review={state.result.review} conversation={conversation}>
          <AIProvider key={key} pr={pr} review={state.result.review}>
            <Workspace review={state.result.review} banner={state.result.mock ? state.result.mockReason ?? mockReason() : undefined} theme={theme} nav={nav} conversation={conversation} checks={checks} />
          </AIProvider>
        </PendingReviewProvider>
      </CommentingProvider>
      {notice && <div className="toast" role="status">{notice}</div>}
    </ReviewRefContext.Provider>
  );
}

const PANEL_KEY = "breview:panel-width";

function Workspace({ review, banner, theme, nav, conversation, checks }: { checks: ChecksHandle | null; review: Review; banner: string | undefined; theme: ReturnType<typeof useTheme>; nav: ReviewNav | null; conversation: ConversationHandle | null }) {
  const [mode, setMode] = useState<ScopeMode>("neighbours");
  const [pipelineId, setPipelineId] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const [selectedId, setSelectedId] = useHashSelection();
  const [filesOpen, setFilesOpen] = useState(false);
  const [convOpen, setConvOpen] = useState(false);
  const [reviewOpen, setReviewOpen] = useState(false);
  const [switcherOpen, setSwitcherOpen] = useState(false);
  const [validationOpen, setValidationOpen] = useState(false);
  const [onlyIssues, setOnlyIssues] = useState(false);
  const [focus, setFocus] = useState<FocusRequest | null>(null);
  const [panelWidth, setPanelWidth] = useState(() => {
    const v = Number(readStorage(PANEL_KEY));
    return Number.isFinite(v) && v >= 320 ? v : 560;
  });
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
  const baseVisible = useMemo(() => computeScope(review.nodes, adj, { mode, expanded, pipelineId }), [review, adj, mode, expanded, pipelineId]);
  const issueCount = useMemo(() => countWithIssues(review.nodes), [review]);
  // "Only with issues" lists every asset with an issue, not just those in the current scope: pre-existing issues sit on unchanged assets.
  // It composes with the item filter below: the item filter then restricts what is left.
  const issuesOn = onlyIssues && issueCount > 0;
  const issueBase = useMemo(() => (issuesOn ? nodesWithIssues(review.nodes, pipelineId) : baseVisible), [issuesOn, review, pipelineId, baseVisible]);
  // "Breaking only" intersects with "Only with issues"; the item filter below restricts what is left
  const col = useColumnReview(review, byId);
  const issueScope = useMemo(() => col.filterVisible(issueBase, issuesOn), [col, issueBase, issuesOn]);
  const pipeIssues = useMemo(() => pipelineHeaders(review.validation), [review]);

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
  const filesShown = (showFiles || noAssetChanges) && !issuesOn;
  const changedIds = useMemo(() => [...order, ...classified.all.map((f) => f.id)], [order, classified]);

  // viewed / updated / new per item, the last visit, and the filter built on them
  const prRef = useContext(ReviewRefContext);
  const fingerprints = useMemo(() => {
    const m = new Map<string, string>();
    for (const n of review.nodes) if (!n.external && (n.status !== "unchanged" || n.renderedOnly || n.impacted)) m.set(n.id, fingerprintOr(n.fingerprint, review.pr.headSha));
    for (const f of classified.all) m.set(f.id, fingerprintOr(f.file.fingerprint, review.pr.headSha));
    return m;
  }, [review, classified]);
  const { viewed, updated, entries, states, toggle } = useViewed(review.pr, fingerprints);
  const lastVisit = useVisit(review.pr, fingerprints);
  const [itemFilter, setItemFilterRaw] = useItemFilter(review.pr);
  // "Step through them": j/k walk only these, without hiding the rest of the graph
  const [stepOnly, setStepOnly] = useState<ReadonlySet<string> | null>(null);
  const [bannerDismissed, setBannerDismissed] = useState(false);
  const sinceChanged = useMemo(() => {
    const all = changedSinceVisit(fingerprints, lastVisit);
    return new Set(changedIds.filter((id) => all.has(id)));
  }, [fingerprints, lastVisit, changedIds]);
  const keepRaw = useMemo(() => filterIds(itemFilter, { ids: changedIds, states, changed: sinceChanged }), [itemFilter, changedIds, states, sinceChanged]);
  const emptyFilter = keepRaw !== null && keepRaw.size === 0;
  const keep = emptyFilter ? null : keepRaw;
  const setItemFilter = useCallback((f: typeof itemFilter) => {
    setStepOnly(null);
    setItemFilterRaw(f);
  }, [setItemFilterRaw]);
  const scoped = useMemo(() => restrictScope(issueScope, keep, adj), [issueScope, keep, adj]);
  const visible = scoped.visible;
  const hiddenCounts = useMemo(() => hiddenNeighbourCounts(visible, adj), [visible, adj]);
  const graphClassified = useMemo(() => restrictClassified(classified, keep), [classified, keep]);
  const dimmed = useMemo(() => {
    if (!stepOnly) return scoped.context;
    return new Set([...visible, ...graphClassified.all.map((f) => f.id)].filter((id) => !stepOnly.has(id)));
  }, [stepOnly, scoped, visible, graphClassified]);
  const specs = useMemo(
    () => fileSpecs(graphClassified, { show: filesShown, pipelineId, expanded: fileExpanded, laneCollapsed: laneCollapsed && !laneRevealed }),
    [graphClassified, filesShown, pipelineId, fileExpanded, laneCollapsed, laneRevealed],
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

  // comments of the pending review, per card: badges, and where a click in the review dialog goes
  const pendingReview = usePendingReview();
  const pendingGroups = useMemo(() => pendingByCard(pendingReview?.items ?? [], review.nodes, classified.all), [pendingReview?.items, review, classified]);
  const pendingBadgeCounts = useMemo(() => pendingCounts(pendingGroups), [pendingGroups]);

  const reviewedCount = useMemo(() => progressOf(changedIds, states).reviewed, [changedIds, states]);
  const updatedCount = useMemo(() => changedIds.filter((id) => updated.has(id)).length, [changedIds, updated]);
  const filterCounts = useMemo(
    () => ({ all: changedIds.length, unreviewed: changedIds.filter((id) => states.get(id) !== "viewed").length, updated: sinceChanged.size }),
    [changedIds, states, sinceChanged],
  );
  const summary = visitSummary(lastVisit, review.pr.headSha, sinceChanged);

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

  const jumpToPending = useCallback(
    (commentId: string, path: string) => {
      const card = [...pendingGroups].find(([, list]) => list.some((i) => i.comment.id === commentId && i.comment.path === path));
      setReviewOpen(false);
      if (card) select(card[0], { focus: true });
      pendingReview?.revealPending(commentId);
    },
    [pendingGroups, select, pendingReview],
  );

  /** From the validation popover: the asset of an issue, or the pipeline definition for a pipeline-level one. */
  const jumpToIssue = useCallback(
    (issue: PlacedIssue) => {
      setValidationOpen(false);
      if (issue.nodeId) {
        select(issue.nodeId, { focus: true });
        return;
      }
      const def = classified.definitions.get(issue.pipelineId);
      if (def) select(def.id, { focus: true });
    },
    [select, classified],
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
      const list = stepIds([...order.filter((id) => visible.has(id) && !scoped.context.has(id)), ...specs.visible.map((f) => f.id)], stepOnly);
      if (!list.length) return;
      const i = selectedId ? list.indexOf(selectedId) : -1;
      const next = i === -1 ? (dir === 1 ? 0 : list.length - 1) : (i + dir + list.length) % list.length;
      const id = list[next];
      if (id) select(id, { focus: true });
    },
    [order, visible, scoped, specs, stepOnly, selectedId, select, aiStepIds, byId],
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
        if (reviewOpen) setReviewOpen(false);
        else if (switcherOpen) setSwitcherOpen(false);
        else if (ai?.drawerOpen) ai.setDrawerOpen(false);
        else if (convOpen) setConvOpen(false);
        else if (filesOpen) setFilesOpen(false);
        else if (col.active) col.setActive(null);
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
      } else if (e.key === "r" && pendingReview) {
        e.preventDefault();
        ai?.setDrawerOpen(false);
        setReviewOpen(true);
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
  }, [step, filesOpen, convOpen, conversation, selectedId, setSelectedId, switcherOpen, nav, reviewOpen, pendingReview, col, ai, openAI]);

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

  /** banner action: j/k walk only what changed since the last visit, starting with the first of them */
  const stepThroughChanged = useCallback(() => {
    ai?.setStepIds(null); // the most recently started stepping mode wins
    setStepOnly(sinceChanged);
    setItemFilterRaw("all");
    const first = [...order.filter((id) => sinceChanged.has(id)), ...classified.all.map((f) => f.id).filter((id) => sinceChanged.has(id))][0];
    if (first) select(first, { focus: true });
  }, [sinceChanged, order, classified, select, setItemFilterRaw, ai]);

  // "Add to review summary" on an AI question: the draft is written, show the dialog it is in
  const reviewRequests = ai?.reviewRequests ?? 0;
  const seenReviewRequests = useRef(reviewRequests);
  useEffect(() => {
    if (reviewRequests === seenReviewRequests.current) return;
    seenReviewRequests.current = reviewRequests;
    ai?.setDrawerOpen(false);
    if (pendingReview) setReviewOpen(true);
  }, [reviewRequests, ai, pendingReview]);

  // starting the AI review order replaces "Step through them": one stepping pill at a time
  useEffect(() => {
    if (aiStepIds) setStepOnly(null);
  }, [aiStepIds]);

  const filterControl = (
    <>
      <ItemFilterControl value={itemFilter} onChange={setItemFilter} counts={filterCounts} noVisit={lastVisit === null} />
      {stepOnly && (
        <span className="step-pill">
          Stepping through {stepOnly.size} updated · j/k
          <button type="button" className="link small" onClick={() => setStepOnly(null)}>Clear</button>
        </span>
      )}
      {emptyFilter && <span className="muted small">{itemFilter === "updated" ? "Nothing changed since your last visit." : "Everything is reviewed."}</span>}
    </>
  );

  const upstream = selected ? adj.up.get(selected.id) ?? [] : [];
  const downstream = selected ? adj.down.get(selected.id) ?? [] : [];
  const whyAncestors = useMemo(() => (selected && selected.impacted ? changedAncestors(selected.id, review.nodes, review.edges, adj) : []), [selected, review, adj]);

  return (
    <ColumnsContext.Provider value={col.context((id) => select(id, { focus: true }))}>
    <PendingCountsContext.Provider value={pendingBadgeCounts}>
    <div className="app">
      <TopBar
        review={review}
        reviewed={reviewedCount}
        updated={updatedCount}
        total={changedIds.length}
        otherFiles={classified.lane.reduce((n, g) => n + g.files.length, 0)}
        onGoToLane={goToLane}
        filesCount={filesCount(filesContent)}
        conversation={conversation && { count: convData ? conversationBadge(convData) : null, onOpen: () => { setFilesOpen(false); ai?.setDrawerOpen(false); setConvOpen(true); } }}
        onOpenFiles={() => { setConvOpen(false); ai?.setDrawerOpen(false); setFilesOpen(true); }}
        ai={ai && { onOpen: () => openAI(!ai.drawerOpen), running: ai.pr.state.phase === "running", ready: ai.pr.state.phase === "done" }}
        submitReview={
          pendingReview && {
            pending: pendingReview.items.length,
            onOpen: () => { ai?.setDrawerOpen(false); setReviewOpen(true); },
            latest: pendingReview.latest && viewerReviewLabel(pendingReview.latest.state) ? { label: viewerReviewLabel(pendingReview.latest.state) ?? "", url: pendingReview.latest.url } : null,
          }
        }
        {...(col.enabled && col.impacts.length > 0 ? { columnImpacts: { impacts: col.impacts, byId, onPick: (nodeId: string, column: string) => { select(nodeId, { focus: true }); col.setActive({ nodeId, column }); } } } : {})}
        theme={theme.pref}
        onTheme={theme.cycle}
        checks={checks}
        validation={review.summary.validation ? { open: validationOpen, onOpenChange: setValidationOpen, onJump: jumpToIssue } : undefined}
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
      {summary && !bannerDismissed && (
        <SinceBanner
          pr={prRef}
          from={summary.from}
          to={summary.to}
          changed={summary.changed}
          onShowOnly={() => setItemFilter("updated")}
          onStep={stepThroughChanged}
          onDismiss={() => setBannerDismissed(true)}
        />
      )}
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
                <div className="gnote muted small">No Bruin assets changed in this PR. The changed files are below. {filterControl}</div>
              ) : (
                <GraphToolbar
                  {...(col.toolbar ? { columns: col.toolbar } : {})}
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
                  {...(issueCount > 0 ? { issueFilter: { on: issuesOn, count: issueCount, onChange: setOnlyIssues } } : {})}
                  itemFilter={filterControl}
                />
              )}
              <div className="graph-wrap">
                <Graph
                  {...(col.graph ? { columns: col.graph } : {})}
                  nodes={review.nodes}
                  edges={review.edges}
                  pipelines={review.pipelines}
                  adj={adj}
                  visible={visible}
                  hiddenCounts={hiddenCounts}
                  threadCounts={allThreadCounts}
                  selectedId={selectedValid ? selectedId : null}
                  viewed={viewed}
                  updated={updated}
                  dimmed={dimmed}
                  focus={focus}
                  fitKey={`${mode}|${pipelineId ?? ""}|${filesShown}|${issuesOn}${col.toolbar?.breakingOnly ? "|breaking" : ""}`}
                  fileSpecs={specs}
                  classified={graphClassified}
                  onToggleKey={toggleKey}
                  onToggleLane={toggleLane}
                  onFocusNode={focusNode}
                  onSelect={(id) => select(id)}
                  onExpand={expand}
                  validation={{ pipelines: pipeIssues, onOpen: () => setValidationOpen(true) }}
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
                  {pendingReview ? " · r review" : ""}{nav ? " · o switch PR" : ""} · Esc close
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
                updated={updated.has(selectedFile.id) ? (entries[selectedFile.id] ?? null) : null}
                headSha={review.pr.headSha}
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
                fileIds={classified.byId}
                threads={nodeThreads.get(selected.id) ?? []}
                issues={issuesForNode(review.validation, selected.id)}
                viewed={viewed.has(selected.id)}
                updated={updated.has(selected.id) ? (entries[selected.id] ?? null) : null}
                headSha={review.pr.headSha}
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
      {reviewOpen && pendingReview && (
        <ReviewDialog pr={{ repo: review.pr.repo, number: review.pr.number }} prUrl={review.pr.url} reviewed={reviewedCount} total={changedIds.length} onJump={jumpToPending} onClose={() => setReviewOpen(false)} />
      )}
    </div>
    </PendingCountsContext.Provider>
    </ColumnsContext.Provider>
  );
}
