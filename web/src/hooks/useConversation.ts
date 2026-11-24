import { useCallback, useEffect, useRef, useState } from "react";
import { fetchConversation } from "../api";
import { refKey } from "../lib/reviewCache";
import type { Conversation, PRRef } from "../types";

export type ConversationState = { phase: "loading" } | { phase: "error"; message: string } | { phase: "ready"; data: Conversation };

export interface ConversationHandle {
  state: ConversationState;
  /** a manual refresh is in flight while the previous data stays on screen */
  refreshing: boolean;
  /** `refresh` asks the backend to bypass its cache (`refresh=1`); Retry after an error does not need it */
  reload: (refresh?: boolean) => void;
  /** Applies a pure edit to the loaded conversation (a write's result, or an optimistic guess). No-op until it is loaded. */
  update: (edit: (c: Conversation) => Conversation) => void;
  /** Quietly refetches from GitHub, bypassing the backend's cache; what is on screen stays until the answer arrives. */
  revalidate: () => void;
}

/** Kept for the tab's lifetime so re-opening a PR shows its conversation at once (and revalidates in the background). */
const cache = new Map<string, Conversation>();
const CACHE_MAX = 8;
function remember(key: string, c: Conversation): void {
  cache.delete(key);
  cache.set(key, c);
  if (cache.size > CACHE_MAX) cache.delete(cache.keys().next().value as string);
}

/**
 * Loads a PR's conversation alongside the review. It never blocks the graph: failures are only reported through
 * `state` for the drawer to show. Switching PR aborts the request in flight, and an answer for another PR is dropped.
 * `ref === null` (local mode) loads nothing and returns null.
 */
export function useConversation(ref: PRRef | null): ConversationHandle | null {
  const key = ref ? refKey(ref) : "";
  const [held, setHeld] = useState<{ key: string; state: ConversationState }>(() => {
    const hit = cache.get(key);
    return { key, state: hit ? { phase: "ready", data: hit } : { phase: "loading" } };
  });
  const [refreshing, setRefreshing] = useState(false);
  const reqId = useRef(0);
  const ctl = useRef<AbortController | null>(null);
  const refRef = useRef(ref);
  refRef.current = ref;

  const heldRef = useRef(held);
  heldRef.current = held;

  const start = useCallback((k: string, refresh: boolean, quiet = false) => {
    const r = refRef.current;
    if (!r) return;
    ctl.current?.abort();
    const c = new AbortController();
    ctl.current = c;
    const id = ++reqId.current;
    const current = () => id === reqId.current && !c.signal.aborted;

    const hit = cache.get(k);
    if (hit) {
      setHeld({ key: k, state: { phase: "ready", data: hit } });
      setRefreshing(refresh && !quiet);
    } else {
      setHeld({ key: k, state: { phase: "loading" } });
      setRefreshing(false);
    }
    fetchConversation(r, { signal: c.signal, refresh })
      .then((data) => {
        if (!current()) return;
        remember(k, data);
        setHeld({ key: k, state: { phase: "ready", data } });
        setRefreshing(false);
      })
      .catch((e: unknown) => {
        if (!current()) return;
        setRefreshing(false);
        // with data already on screen a failed refresh keeps it; only a first load has nothing to fall back on
        if (hit) return;
        setHeld({ key: k, state: { phase: "error", message: e instanceof Error ? e.message : String(e) } });
      });
  }, []);

  useEffect(() => {
    if (!key) return;
    start(key, false);
    return () => {
      reqId.current++;
      ctl.current?.abort();
    };
  }, [key, start]);

  const reload = useCallback((refresh = false) => start(key, refresh), [key, start]);
  const revalidate = useCallback(() => start(key, true, true), [key, start]);
  const update = useCallback(
    (edit: (c: Conversation) => Conversation) => {
      const cur = heldRef.current;
      if (cur.key !== key || cur.state.phase !== "ready") return;
      const data = edit(cur.state.data);
      if (data === cur.state.data) return;
      remember(key, data);
      const next = { key, state: { phase: "ready", data } } as const;
      heldRef.current = next;
      setHeld(next);
    },
    [key],
  );
  if (!ref) return null;
  const state: ConversationState = held.key === key ? held.state : { phase: "loading" };
  return { state, refreshing, reload, update, revalidate };
}
