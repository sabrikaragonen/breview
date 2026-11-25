import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ApiError, postComment, postReply, postResolve, postThread } from "../api";
import type { ConversationHandle } from "../hooks/useConversation";
import { refKey } from "../lib/reviewCache";
import { addComment, addReply, addThread, rollbackResolved, setResolved } from "../lib/conversationEdit";
import type { PRRef } from "../types";
import { CommentingContext, filesTabUrl, type Commenting, type Reveal } from "./CommentingContext";

interface ToastState {
  id: number;
  tone: "ok" | "error";
  text: string;
  link?: { href: string; label: string };
}

function Toast({ toast, onClose }: { toast: ToastState; onClose: () => void }) {
  return (
    <div className={`toast rich ${toast.tone}`} role={toast.tone === "error" ? "alert" : "status"}>
      <span>{toast.text}</span>
      {toast.link && (
        <a href={toast.link.href} target="_blank" rel="noopener noreferrer">
          {toast.link.label}
        </a>
      )}
      <button type="button" className="toast-x" onClick={onClose} aria-label="Dismiss">✕</button>
    </div>
  );
}

interface Props {
  pr: PRRef | null;
  conversation: ConversationHandle | null;
  viewer: string;
  prUrl: string;
  children: ReactNode;
}

/** Wires the four writes to the conversation state, and owns the "Comment posted" toast. Provides nothing in local mode. */
export function CommentingProvider({ pr, conversation, viewer, prUrl, children }: Props) {
  const [toast, setToast] = useState<ToastState | null>(null);
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set());
  const [reveal, setReveal] = useState<Reveal | null>(null);
  const busyRef = useRef(new Set<string>());
  const toastTimer = useRef<number | undefined>(undefined);
  const toastId = useRef(0);

  const key = refKey(pr);
  const keyRef = useRef(key);
  keyRef.current = key;
  const convRef = useRef(conversation);
  convRef.current = conversation;

  const showToast = useCallback((t: Omit<ToastState, "id">, ms: number) => {
    window.clearTimeout(toastTimer.current);
    setToast({ ...t, id: ++toastId.current });
    toastTimer.current = window.setTimeout(() => setToast(null), ms);
  }, []);
  useEffect(() => () => window.clearTimeout(toastTimer.current), []);
  // a toast belongs to the PR it was about
  useEffect(() => setToast(null), [key]);

  const ready = conversation?.state.phase === "ready";
  const threads = conversation?.state.phase === "ready" ? conversation.state.data.threads : null;

  const value = useMemo<Commenting | null>(() => {
    if (!pr || !ready || !threads) return null;
    const live = () => convRef.current;
    /** Splices the server's answer in unless the user moved to another PR meanwhile; either way tells them it worked. */
    const landed = (k: string, edit: Parameters<ConversationHandle["update"]>[0], url: string) => {
      if (keyRef.current === k) live()?.update(edit);
      showToast({ tone: "ok", text: "Comment posted", link: url ? { href: url, label: "View on GitHub" } : undefined }, 7000);
      if (keyRef.current === k) live()?.revalidate();
    };
    return {
      ref: pr,
      viewer,
      prUrl,
      threads,
      busy,
      reveal,
      notify: (t, ms = 7000) => showToast(t, ms),
      revealThread: (id) => setReveal((r) => ({ id, nonce: (r?.nonce ?? 0) + 1, at: Date.now() })),
      postComment: async (body) => {
        const k = keyRef.current;
        const c = await postComment(pr, body);
        landed(k, (conv) => addComment(conv, c), c.url);
      },
      postThread: async (target, body) => {
        const k = keyRef.current;
        const t = await postThread(pr, { ...target, body });
        landed(k, (conv) => addThread(conv, t), t.comments[0]?.url ?? "");
      },
      postReply: async (threadId, body) => {
        const k = keyRef.current;
        const c = await postReply(pr, threadId, body);
        landed(k, (conv) => addReply(conv, threadId, c), c.url);
      },
      setResolved: (threadId, resolved) => {
        const h = live();
        const data = h?.state.phase === "ready" ? h.state.data : null;
        const t = data?.threads.find((x) => x.id === threadId);
        if (!h || !t || t.isResolved === resolved || busyRef.current.has(threadId)) return;
        const k = keyRef.current;
        const previous = t.isResolved;
        const mark = (on: boolean) => {
          if (on) busyRef.current.add(threadId);
          else busyRef.current.delete(threadId);
          setBusy(new Set(busyRef.current));
        };
        mark(true);
        h.update((c) => setResolved(c, threadId, resolved));
        postResolve(pr, threadId, resolved)
          .then(() => {
            if (keyRef.current === k) live()?.revalidate();
          })
          .catch((e: unknown) => {
            if (keyRef.current === k) live()?.update((c) => rollbackResolved(c, threadId, resolved, previous));
            const err = e instanceof ApiError ? e : null;
            showToast(
              {
                tone: "error",
                text: `Could not ${resolved ? "resolve" : "unresolve"} the conversation: ${e instanceof Error ? e.message : String(e)}`,
                link: err?.status === 409 ? { href: filesTabUrl(prUrl), label: "Open the Files tab on GitHub" } : undefined,
              },
              10000,
            );
          })
          .finally(() => mark(false));
      },
    };
  }, [pr, ready, threads, viewer, prUrl, busy, reveal, showToast]);

  return (
    <CommentingContext.Provider value={value}>
      {children}
      {toast && <Toast toast={toast} onClose={() => setToast(null)} />}
    </CommentingContext.Provider>
  );
}
