import { mockKind, refQuery, sleep, url } from "./api";
import { apiFetch } from "./lib/apiFetch";
import { MOCK_REWRITTEN_HEAD, mockCommits, mockInterdiff } from "./lib/mockSince";
import type { FileDiff, PRRef } from "./types";
import type { CommitInfo, HistoryProblem } from "./types/since";

/** A failed /api/interdiff or /api/commits. `problem` is set when the old commit cannot be used (force-push, rebase). */
export class HistoryError extends Error {
  readonly status: number;
  readonly problem: HistoryProblem | null;
  constructor(message: string, status: number, problem: HistoryProblem | null) {
    super(message);
    this.name = "HistoryError";
    this.status = status;
    this.problem = problem;
  }
}

async function getJSON<T>(path: string, query: Record<string, string | number | undefined>, signal?: AbortSignal): Promise<T> {
  const res = await apiFetch(url(path, query), { signal });
  if (res.ok) return (await res.json()) as T;
  let msg = `GET ${path} failed: ${res.status} ${res.statusText}`;
  let code = "";
  try {
    const body: unknown = await res.json();
    if (body && typeof body === "object") {
      if ("error" in body && typeof body.error === "string") msg = body.error;
      if ("code" in body && typeof body.code === "string") code = body.code;
    }
  } catch {
    /* not JSON */
  }
  throw new HistoryError(msg, res.status, code === "commit_not_found" || code === "history_rewritten" ? code : null);
}

const cache = new Map<string, Promise<FileDiff>>();

/** The diff of one file between `from` (a head the reviewer saw) and `to` (the current head). Cached per tab. */
export function fetchInterdiff(ref: PRRef | null, path: string, from: string, to: string, signal?: AbortSignal): Promise<FileDiff> {
  const key = `${ref?.repo ?? ""}#${ref?.number ?? 0}|${path}|${from}|${to}`;
  const hit = cache.get(key);
  if (hit) return hit;
  const p = (async () => {
    if (mockKind()) {
      await sleep(250, signal);
      if (from === MOCK_REWRITTEN_HEAD) throw new HistoryError("history was rewritten (mock)", 409, "history_rewritten");
      return mockInterdiff(path);
    }
    return getJSON<FileDiff>("/api/interdiff", { ...refQuery(ref), path, from, to }, signal);
  })();
  cache.set(key, p);
  p.catch(() => cache.delete(key));
  return p;
}

/** The commits between a previously seen head and the current one, oldest first. */
export async function fetchCommits(ref: PRRef | null, from: string, signal?: AbortSignal): Promise<CommitInfo[]> {
  if (mockKind()) {
    await sleep(300, signal);
    if (from === MOCK_REWRITTEN_HEAD) throw new HistoryError("history was rewritten (mock)", 409, "history_rewritten");
    return mockCommits(Date.now());
  }
  return getJSON<CommitInfo[]>("/api/commits", { ...refQuery(ref), from }, signal);
}
