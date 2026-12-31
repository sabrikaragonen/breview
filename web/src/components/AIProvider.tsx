import { useCallback, useMemo, useRef, useState, type ReactNode } from "react";
import { useAIProviders } from "../hooks/useAIProviders";
import { useAIRun } from "../hooks/useAIRun";
import { draftKey, readDraft, reviewDraftKey, writeDraft } from "../lib/drafts";
import { pickProvider, questionDraft, readConsent, readPreferredProvider, rememberConsent, writePreferredProvider } from "../lib/ai";
import type { PRRef, Review } from "../types";
import type { AIQuestion } from "../types/ai";
import { AIConsent } from "./AIConsent";
import { AIContext, type AIControls } from "./AIContext";
import { useCommenting } from "./CommentingContext";
import { useHosted } from "./HostedContext";
import { usePendingReview } from "./PendingReviewContext";

interface Pending {
  preferred: string;
  resolve: (provider: string | null) => void;
}

type Props = { pr: PRRef | null; review: Review; children: ReactNode };

/** AI summaries run a CLI on the user's own machine: a hosted server has none, so nothing is mounted or asked for there. */
export function AIProvider(props: Props) {
  return useHosted() ? <>{props.children}</> : <LocalAIProvider {...props} />;
}

/** Owns the AI summary state of one review: providers, consent, the whole-PR run, the drawer and the stepping order. */
function LocalAIProvider({ pr, review, children }: Props) {
  const providers = useAIProviders();
  const [preferred, setPreferred] = useState(readPreferredProvider);
  const [pending, setPending] = useState<Pending | null>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [stepIds, setStepIds] = useState<string[] | null>(null);
  const [commentRequests, setCommentRequests] = useState(0);
  const [reviewRequests, setReviewRequests] = useState(0);
  const commenting = useCommenting();
  const pendingReview = usePendingReview();
  const list = providers?.providers ?? [];
  const provider = pickProvider(list, preferred, providers?.default ?? "");
  const pendingRef = useRef<Pending | null>(null);
  pendingRef.current = pending;

  const setProvider = useCallback((id: string) => {
    setPreferred(id);
    writePreferredProvider(id);
  }, []);

  const listRef = useRef(list);
  listRef.current = list;
  const confirm = useCallback(
    (want: string) =>
      new Promise<string | null>((resolve) => {
        if (pendingRef.current) {
          resolve(null); // one dialog at a time
          return;
        }
        if (want && readConsent().has(want)) {
          resolve(want);
          return;
        }
        setPending({ preferred: want, resolve });
      }),
    [],
  );
  const resolveConsent = useCallback((id: string | null, remember: boolean) => {
    const p = pendingRef.current;
    if (!p) return;
    setPending(null);
    if (id && remember) rememberConsent(id);
    if (id) {
      writePreferredProvider(id);
      setPreferred(id);
    }
    p.resolve(id);
  }, []);

  const run = useAIRun({ ref: pr, scope: "pr", nodeId: "", provider, version: review.pr.headSha, confirm, onProvider: setProvider });

  const names = useMemo(() => new Map(review.nodes.map((n) => [n.id, n.name])), [review]);
  const nodeName = useCallback((id: string) => names.get(id), [names]);
  const startComment = useCallback(
    (q: AIQuestion) => {
      if (!commenting) return;
      const key = draftKey(commenting.ref, { kind: "pr" });
      writeDraft(key, questionDraft(q, q.nodeId ? names.get(q.nodeId) : undefined, readDraft(key)));
      setCommentRequests((n) => n + 1);
    },
    [commenting, names],
  );

  const startReviewSummary = useCallback(
    (q: AIQuestion) => {
      if (!commenting) return;
      const key = reviewDraftKey(commenting.ref);
      writeDraft(key, questionDraft(q, q.nodeId ? names.get(q.nodeId) : undefined, readDraft(key)));
      setReviewRequests((n) => n + 1);
    },
    [commenting, names],
  );

  const value = useMemo<AIControls>(
    () => ({
      providers: providers ?? { providers: [], default: "" },
      available: list.some((p) => p.available),
      provider,
      setProvider,
      confirm,
      consentOpen: pending !== null,
      prRef: pr,
      version: review.pr.headSha,
      pr: run,
      drawerOpen,
      setDrawerOpen,
      stepIds,
      setStepIds,
      nodeName,
      canComment: commenting !== null,
      startComment,
      commentRequests,
      canReview: pendingReview !== null,
      startReviewSummary,
      reviewRequests,
    }),
    [providers, list, provider, setProvider, confirm, pending, pr, review.pr.headSha, run, drawerOpen, stepIds, nodeName, commenting, startComment, commentRequests, pendingReview, startReviewSummary, reviewRequests],
  );

  return (
    <AIContext.Provider value={value}>
      {children}
      {pending && <AIConsent providers={list} preferred={pending.preferred || provider} onResolve={resolveConsent} />}
    </AIContext.Provider>
  );
}
