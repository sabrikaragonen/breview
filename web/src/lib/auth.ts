/**
 * The GitHub token of hosted mode. This module is the only place that reads or writes it; it must never be logged or
 * put in a URL. Local mode never stores one, so nothing here has any effect there.
 */
export const TOKEN_KEY = "breview:token";
const NOTICE_KEY = "breview:auth-rejected";
const VIEWER_KEY = "breview:viewer";

/** "rejected": the server answered 401. "external": another tab signed in or out. */
export type AuthChange = "set" | "cleared" | "rejected" | "external";

const listeners = new Set<(change: AuthChange) => void>();
/** Used only when localStorage is unavailable, so that signing in still works for this page view. */
let memory = "";

export function getToken(): string {
  try {
    return window.localStorage.getItem(TOKEN_KEY) ?? memory;
  } catch {
    return memory;
  }
}

function store(token: string): void {
  memory = "";
  try {
    if (token) window.localStorage.setItem(TOKEN_KEY, token);
    else window.localStorage.removeItem(TOKEN_KEY);
  } catch {
    memory = token;
  }
}

const emit = (change: AuthChange) => listeners.forEach((f) => f(change));

export function setToken(token: string): void {
  store(token);
  emit("set");
}

export function clearToken(): void {
  store("");
  emit("cleared");
}

/** The server refused the token (or wants one). */
export function rejectToken(): void {
  store("");
  emit("rejected");
}

export function subscribe(listener: (change: AuthChange) => void): () => void {
  const onStorage = (e: StorageEvent) => e.key === TOKEN_KEY && listener("external");
  listeners.add(listener);
  window.addEventListener?.("storage", onStorage);
  return () => {
    listeners.delete(listener);
    window.removeEventListener?.("storage", onStorage);
  };
}

/** Remembers across the reload below that the sign-in screen has to explain itself. */
export function setRejectedNotice(on: boolean): void {
  try {
    if (on) window.sessionStorage.setItem(NOTICE_KEY, "1");
    else window.sessionStorage.removeItem(NOTICE_KEY);
  } catch {
    /* no note after the reload; harmless */
  }
}

export function hasRejectedNotice(): boolean {
  try {
    return window.sessionStorage.getItem(NOTICE_KEY) !== null;
  } catch {
    return false;
  }
}

/** Reloading is how every in-memory cache (reviews, repo and PR lists, conversations) is dropped, in-flight requests included. */
export const page = { reload: () => window.location.reload() };

const USER_KEYS = ["breview:draft:", "breview:pending:", "breview:viewed", "breview:progress:", "breview:visit:", "breview:filter:", "breview:recent-repos", "breview:pinned-repos"];

/**
 * Keeps one user's stored work and repository names away from the next one in the same browser. They survive signing
 * out and an expired token, and are removed only when a different GitHub login signs in.
 */
export function adoptViewer(login: string): void {
  if (!login) return;
  try {
    const s = window.localStorage;
    const previous = s.getItem(VIEWER_KEY);
    if (previous !== null && previous !== login) {
      const keys = Array.from({ length: s.length }, (_, i) => s.key(i) ?? "");
      for (const k of keys) if (USER_KEYS.some((p) => k.startsWith(p))) s.removeItem(k);
    }
    s.setItem(VIEWER_KEY, login);
  } catch {
    /* storage unavailable: nothing is kept either */
  }
}
