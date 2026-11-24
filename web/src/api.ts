import { ReviewCache, refKey } from "./lib/reviewCache";
import { addComment, addReply, addThread, setResolved } from "./lib/conversationEdit";
import { mockMarkdown } from "./lib/mockMarkdown";
import type { AppConfig, Comment, Conversation, PRRef, PRStateFilter, PRSummary, Review, ReviewStatus, Thread } from "./types";

export interface LoadResult {
  review: Review;
  mock: boolean;
  mockReason?: string;
}

export interface ConfigResult {
  config: AppConfig;
  mock: boolean;
}

const params = () => new URLSearchParams(window.location.search);

/** Set when /api/config failed in dev and we fell back to fixtures. */
let fallbackReason: string | null = null;

export function mockKind(): string | null {
  return params().get("mock") || (fallbackReason ? "1" : null);
}

export function mockReason(): string | undefined {
  return params().get("mock") ? "Showing mock data (?mock)" : (fallbackReason ?? undefined);
}

// ---- plumbing ----

async function safeText(res: Response): Promise<string> {
  try {
    const t = (await res.text()).trim();
    return t ? ` - ${t.slice(0, 300)}` : "";
  } catch {
    return "";
  }
}

/** A failed request. `status` is the HTTP status (0 when the server could not be reached): 409 = pending review, 422 = line not in the diff, 403 = no permission. */
export class ApiError extends Error {
  readonly status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

/** Backend errors are `{"error": "message"}`; fall back to status text for anything else. */
async function httpError(res: Response, what: string): Promise<ApiError> {
  const text = await res.text().catch(() => "");
  try {
    const body: unknown = JSON.parse(text);
    if (body && typeof body === "object" && "error" in body && typeof body.error === "string" && body.error) return new ApiError(body.error, res.status);
  } catch {
    /* not JSON */
  }
  const tail = text.trim() ? ` - ${text.trim().slice(0, 300)}` : "";
  return new ApiError(`${what} failed: ${res.status} ${res.statusText}${tail}`, res.status);
}

function url(path: string, query: Record<string, string | number | undefined>): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== "") q.set(k, String(v));
  const s = q.toString();
  return s ? `${path}?${s}` : path;
}

const refQuery = (ref: PRRef | null) => ({ repo: ref?.repo, number: ref?.number });

function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) return reject(new DOMException("Aborted", "AbortError"));
    const t = setTimeout(resolve, ms);
    signal?.addEventListener("abort", () => {
      clearTimeout(t);
      reject(new DOMException("Aborted", "AbortError"));
    });
  });
}

// ---- config ----

export async function fetchConfig(): Promise<ConfigResult> {
  if (params().get("mock")) return { config: { defaultRepo: "acme/data-platform", local: false, viewer: MOCK_VIEWER }, mock: true };
  try {
    const res = await fetch("/api/config");
    if (res.status === 404 && !import.meta.env.DEV) {
      // an older backend that only knows the single local review
      return { config: { defaultRepo: "", local: true }, mock: false };
    }
    if (!res.ok) throw await httpError(res, "GET /api/config");
    return { config: (await res.json()) as AppConfig, mock: false };
  } catch (err) {
    if (import.meta.env.DEV) {
      fallbackReason = `Backend unreachable (${err instanceof Error ? err.message : String(err)}), showing mock data`;
      return { config: { defaultRepo: "acme/data-platform", local: false, viewer: MOCK_VIEWER }, mock: true };
    }
    throw err;
  }
}

// ---- PR list ----

const titles = new Map<string, string>();
export function rememberTitles(repo: string, prs: readonly PRSummary[]): void {
  for (const p of prs) titles.set(`${repo}#${p.number}`, p.title);
}
export function knownTitle(ref: PRRef): string | undefined {
  return titles.get(`${ref.repo}#${ref.number}`);
}

export async function fetchPRs(
  repo: string,
  state: PRStateFilter,
  q: string,
  signal: AbortSignal,
  limit = 50,
): Promise<{ repo: string; prs: PRSummary[] }> {
  const kind = mockKind();
  if (kind) {
    await sleep(250, signal);
    const prs = await mockPRs(repo, kind, state, q);
    rememberTitles(repo, prs);
    return { repo, prs: prs.slice(0, limit) };
  }
  const res = await fetch(url("/api/prs", { repo, state, q: q.trim(), limit }), { signal });
  if (!res.ok) throw await httpError(res, "GET /api/prs");
  const body = (await res.json()) as { repo: string; prs: PRSummary[] | null };
  const prs = body.prs ?? [];
  rememberTitles(repo, prs);
  return { repo: body.repo || repo, prs };
}

async function mockPRs(repo: string, kind: string, state: PRStateFilter, q: string): Promise<PRSummary[]> {
  let all: PRSummary[];
  if (kind === "many") {
    all = (await import("./fixtures/manyPrs")).createManyPRs(repo, 200);
  } else {
    const raw = (await import("./fixtures/prs.json")).default as PRSummary[];
    const newest = Math.max(...raw.map((p) => Date.parse(p.updatedAt)));
    const shift = Date.now() - 35 * 60_000 - newest; // keep the fixture's "x ago" labels fresh
    all = raw.map((p) => ({ ...p, updatedAt: new Date(Date.parse(p.updatedAt) + shift).toISOString(), url: p.url.replace("acme/data-platform", repo) }));
  }
  const needle = q.trim().toLowerCase();
  return all.filter(
    (p) =>
      (state === "all" || p.state.toLowerCase() === state) &&
      (!needle || [`#${p.number}`, p.title, p.author, p.headRef, ...p.labels].some((s) => s.toLowerCase().includes(needle))),
  );
}

// ---- review ----

let mockStartedAt = 0;
let mockLoads = 0;
const mockDelay = () => {
  const n = Number(params().get("mockdelay"));
  return Number.isFinite(n) && params().has("mockdelay") ? n : 700;
};
const MOCK_STEPS = [
  "Fetching pull request metadata",
  "Cloning repository (first run, this can take a while)",
  "Fetching base and head commits",
  "Parsing pipelines at base",
  "Parsing pipelines at head",
  "Building lineage graph",
];

export async function loadReview(ref: PRRef | null, opts: { signal: AbortSignal; refresh?: boolean }): Promise<LoadResult> {
  const kind = mockKind();
  if (kind) {
    mockStartedAt = Date.now();
    await sleep(mockDelay(), opts.signal);
    const review = await loadFixture(kind);
    // ?mockbump makes every load report a new head commit, to exercise "Updated to latest commit"
    if (params().has("mockbump")) review.pr = { ...review.pr, headSha: `${review.pr.headSha.slice(0, -4)}${String(++mockLoads).padStart(4, "0")}` };
    if (ref) {
      const listed = (await mockPRs(ref.repo, kind, "all", "")).find((p) => p.number === ref.number);
      review.pr = {
        ...review.pr,
        repo: ref.repo,
        number: ref.number,
        url: listed?.url ?? `https://github.com/${ref.repo}/pull/${ref.number}`,
        ...(listed ? { title: listed.title, author: listed.author, state: listed.state.toLowerCase(), baseRef: listed.baseRef, headRef: listed.headRef } : {}),
      };
    }
    return { review, mock: true, mockReason: mockReason() };
  }
  const res = await fetch(url("/api/review", { ...refQuery(ref), refresh: opts.refresh ? 1 : undefined }), { signal: opts.signal });
  if (!res.ok) throw await httpError(res, "GET /api/review");
  return { review: (await res.json()) as Review, mock: false };
}

/** Reviews resolved in this tab: the last 5 opened plus a few prefetched on hover. */
export const reviewCache = new ReviewCache<LoadResult>();

/** Warms the cache for a PR the user is likely to open (hover/focus). Works against the mock loader too; never aborted. */
export function prefetchReview(ref: PRRef): void {
  reviewCache.prefetch(refKey(ref), () => loadReview(ref, { signal: new AbortController().signal }));
}

export async function fetchStatus(ref: PRRef | null, signal: AbortSignal): Promise<ReviewStatus> {
  if (mockKind()) {
    const total = mockDelay();
    const n = Math.min(MOCK_STEPS.length, 1 + Math.floor(((Date.now() - mockStartedAt) / Math.max(total, 1)) * MOCK_STEPS.length));
    const log = MOCK_STEPS.slice(0, n).map((s, i) => `[${String(i * 1.7 + 0.2).slice(0, 4)}s] ${s}`);
    return { state: "running", message: `${MOCK_STEPS[n - 1]}…`, log };
  }
  const res = await fetch(url("/api/status", refQuery(ref)), { signal });
  if (!res.ok) throw await httpError(res, "GET /api/status");
  const s = (await res.json()) as Partial<ReviewStatus>;
  return { state: s.state ?? "idle", message: s.message ?? "", log: s.log ?? [] };
}

async function loadFixture(kind: string): Promise<Review> {
  if (kind === "big") {
    const { createBigReview } = await import("./fixtures/big");
    return createBigReview(500);
  }
  const mod = await import("./fixtures/review.json");
  const review = structuredClone(mod.default) as Review;
  if (kind === "empty") {
    // a PR that only touches non-asset files
    return {
      ...review,
      summary: { assets: { added: 0, removed: 0, modified: 0, impacted: 0 }, filesChanged: review.otherFiles.length + 1 },
      nodes: review.nodes.map((n) => ({ ...n, status: "unchanged", impacted: false, files: [], changes: undefined })),
      edges: review.edges.map((e) => ({ ...e, status: "unchanged" })),
    };
  }
  return review;
}

export async function fetchFile(path: string, side: "base" | "head", ref: PRRef | null): Promise<string> {
  if (mockKind()) {
    return `-- mock file content (backend not connected)\n-- ${side}:${path}\n\nSELECT 1 AS placeholder\n`;
  }
  const res = await fetch(url("/api/file", { ...refQuery(ref), path, side }));
  if (!res.ok) throw new Error(`GET /api/file failed: ${res.status} ${res.statusText}${await safeText(res)}`);
  return res.text();
}

// ---- conversation ----

/** Shifts the fixture's timestamps so the newest entry is ~12 minutes old and "x ago" labels stay realistic. */
function freshen(conv: Conversation): Conversation {
  const stamps = [conv.description.createdAt, ...conv.comments.map((c) => c.createdAt), ...conv.threads.flatMap((t) => t.comments.map((c) => c.createdAt))].map(Date.parse);
  const shift = Date.now() - 12 * 60_000 - Math.max(...stamps);
  const move = (iso: string) => new Date(Date.parse(iso) + shift).toISOString();
  return {
    ...conv,
    description: { ...conv.description, createdAt: move(conv.description.createdAt) },
    comments: conv.comments.map((c) => ({ ...c, createdAt: move(c.createdAt) })),
    threads: conv.threads.map((t) => ({ ...t, comments: t.comments.map((c) => ({ ...c, createdAt: move(c.createdAt) })) })),
  };
}

/** The PR description, timeline comments and inline review threads. `?mockconv=error` makes the mock fail, to exercise the retry state. */
export async function fetchConversation(ref: PRRef, opts: { signal: AbortSignal; refresh?: boolean }): Promise<Conversation> {
  if (mockKind()) {
    await sleep(opts.refresh ? 600 : 350, opts.signal);
    if (params().get("mockconv") === "error") throw new Error("GitHub GraphQL request failed: 502 Bad Gateway (mock)");
    const mod = await import("./fixtures/conversation.json");
    // what the mock "wrote" is replayed on every load, so a background revalidation does not lose it
    return (mockEdits.get(refKey(ref)) ?? []).reduce((c, edit) => edit(c), freshen(structuredClone(mod.default) as Conversation));
  }
  const res = await fetch(url("/api/conversation", { ...refQuery(ref), refresh: opts.refresh ? 1 : undefined }), { signal: opts.signal });
  if (!res.ok) throw await httpError(res, "GET /api/conversation");
  const c = (await res.json()) as Conversation;
  return { ...c, comments: c.comments ?? [], threads: c.threads ?? [] };
}

// ---- writes ----

/** Every write is a POST with these headers; the backend refuses anything else (CSRF guard). */
async function postJSON<T>(path: string, body: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, { method: "POST", headers: { "Content-Type": "application/json", "X-Breview": "1" }, body: JSON.stringify(body) });
  } catch (err) {
    throw new ApiError(`Could not reach the server: ${err instanceof Error ? err.message : String(err)}`, 0);
  }
  if (!res.ok) throw await httpError(res, `POST ${path}`);
  return (await res.json()) as T;
}

export interface NewThread {
  path: string;
  line: number;
  side: "LEFT" | "RIGHT";
  startLine?: number;
  body: string;
}

/** A top-level comment on the pull request. */
export function postComment(ref: PRRef, body: string): Promise<Comment> {
  if (mockKind()) return mockWrite(ref, "comment", () => mockComment(ref, "comment", body), (c) => (r) => addComment(r, c));
  return postJSON<Comment>("/api/comments", { ...ref, body });
}

/** A new inline thread on the PR head. */
export function postThread(ref: PRRef, t: NewThread): Promise<Thread> {
  if (mockKind()) {
    return mockWrite(
      ref,
      "thread",
      () => ({
        id: `MOCK_RT_${++mockSeq}`,
        path: t.path,
        line: t.line,
        startLine: t.startLine ?? null,
        side: t.side,
        isResolved: false,
        isOutdated: false,
        diffHunk: "",
        comments: [mockComment(ref, "inline", t.body)],
      }),
      (th) => (r) => addThread(r, th),
      `Line ${t.line} of ${t.path} is not part of the pull request's diff, so it cannot be commented on.`,
    );
  }
  return postJSON<Thread>("/api/threads", { ...ref, ...t });
}

/** A reply in an existing thread. */
export function postReply(ref: PRRef, threadId: string, body: string): Promise<Comment> {
  if (mockKind()) return mockWrite(ref, "reply", () => mockComment(ref, "inline", body), (c) => (r) => addReply(r, threadId, c));
  return postJSON<Comment>("/api/threads/reply", { ...ref, threadId, body });
}

export function postResolve(ref: PRRef, threadId: string, resolved: boolean): Promise<{ id: string; isResolved: boolean }> {
  if (mockKind()) return mockWrite(ref, "resolve", () => ({ id: threadId, isResolved: resolved }), () => (r) => setResolved(r, threadId, resolved));
  return postJSON<{ id: string; isResolved: boolean }>("/api/threads/resolve", { ...ref, threadId, resolved });
}

// ---- mock writes (`?mock`): held in memory, never sent anywhere ----

export const MOCK_VIEWER = "mock-viewer";
let mockSeq = 0;
const mockEdits = new Map<string, ((c: Conversation) => Conversation)[]>();

function mockComment(ref: PRRef, kind: Comment["kind"], body: string): Comment {
  const n = ++mockSeq;
  const base = `https://github.com/${ref.repo}/pull/${ref.number}`;
  return {
    id: `MOCK_${kind === "inline" ? "RC" : "IC"}_${n}`,
    kind,
    author: MOCK_VIEWER,
    isBot: false,
    avatarUrl: "",
    createdAt: new Date().toISOString(),
    url: kind === "inline" ? `${base}#discussion_r9000${n}` : `${base}#issuecomment-9000${n}`,
    html: mockMarkdown(body),
  };
}

/**
 * Simulates a write after ~400 ms and remembers its effect for later conversation loads. `?mockwrite=fail|pending|notindiff`
 * forces a 500, 409 (pending review) or 422 (line not in the diff; only new threads can hit that) instead.
 */
async function mockWrite<T>(ref: PRRef, kind: "comment" | "thread" | "reply" | "resolve", make: () => T, edit: (result: T) => (c: Conversation) => Conversation, notInDiff = ""): Promise<T> {
  await sleep(400);
  const mode = params().get("mockwrite");
  if (mode === "fail") throw new ApiError("GitHub request failed: 500 Internal Server Error (mock)", 500);
  if (mode === "pending") throw new ApiError("You have a pending review on this pull request. Submit or discard it on GitHub, then comment again.", 409);
  if (mode === "notindiff" && kind === "thread") throw new ApiError(notInDiff, 422);
  const result = make();
  const key = refKey(ref);
  mockEdits.set(key, [...(mockEdits.get(key) ?? []), edit(result)]);
  return result;
}
