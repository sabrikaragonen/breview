import { ReviewCache, refKey } from "./lib/reviewCache";
import { addComment, addReply, addThread, setResolved } from "./lib/conversationEdit";
import { mockMarkdown } from "./lib/mockMarkdown";
import { apiFetch } from "./lib/apiFetch";
import type { ReviewResult, SubmitPayload } from "./types/review";
import type { AppConfig, Comment, Conversation, PRRef, PRStateFilter, PRSummary, ReposResult, RepoSummary, Review, ReviewStatus, SearchParams, SearchResult, Thread } from "./types";
import { withMockValidation } from "./fixtures/validation";
import { withMockFingerprints } from "./lib/mockSince";
import { createManyRepos, fixtureRepos, inScope, mockRepoPRs } from "./fixtures/repos";

export interface LoadResult {
  review: Review;
  mock: boolean;
  mockReason?: string;
}

export interface ConfigResult {
  config: AppConfig;
  mock: boolean;
}

export const params = () => new URLSearchParams(window.location.search);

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
export async function httpError(res: Response, what: string): Promise<ApiError> {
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

export function url(path: string, query: Record<string, string | number | undefined>): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== "") q.set(k, String(v));
  const s = q.toString();
  return s ? `${path}?${s}` : path;
}

export const refQuery = (ref: PRRef | null) => ({ repo: ref?.repo, number: ref?.number });

export function sleep(ms: number, signal?: AbortSignal): Promise<void> {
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
  // ?mockdefault=none: no configured default repo
  if (params().get("mock")) return { config: { defaultRepo: params().get("mockdefault") === "none" ? "" : "acme/data-platform", local: false, viewer: MOCK_VIEWER }, mock: true };
  try {
    const res = await apiFetch("/api/config");
    if (res.status === 404 && !import.meta.env.DEV) {
      // an older backend that only knows the single local review
      return { config: { defaultRepo: "", local: true }, mock: false };
    }
    if (!res.ok) throw await httpError(res, "GET /api/config");
    return { config: (await res.json()) as AppConfig, mock: false };
  } catch (err) {
    // a refused token is an answer from a live server, not a reason to show mock data
    if (import.meta.env.DEV && !(err instanceof ApiError && err.status === 401)) {
      fallbackReason = `Backend unreachable (${err instanceof Error ? err.message : String(err)}), showing mock data`;
      return { config: { defaultRepo: "acme/data-platform", local: false, viewer: MOCK_VIEWER }, mock: true };
    }
    throw err;
  }
}

// ---- PR list ----

const titles = new Map<string, string>();
export function rememberTitles(repo: string, prs: readonly PRSummary[]): void {
  for (const p of prs) titles.set(`${p.repo || repo}#${p.number}`, p.title);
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
  const res = await apiFetch(url("/api/prs", { repo, state, q: q.trim(), limit }), { signal });
  if (!res.ok) throw await httpError(res, "GET /api/prs");
  const body = (await res.json()) as { repo: string; prs: PRSummary[] | null };
  const prs = (body.prs ?? []).map((p) => (p.repo ? p : { ...p, repo: body.repo || repo }));
  rememberTitles(repo, prs);
  return { repo: body.repo || repo, prs };
}

let mockBase: PRSummary[] | null = null;
/** The fixture PR list of acme/data-platform with times moved forward so the "x ago" labels stay fresh. */
async function baseMockPRs(): Promise<PRSummary[]> {
  if (mockBase) return mockBase;
  const raw = (await import("./fixtures/prs.json")).default as Omit<PRSummary, "repo">[];
  const newest = Math.max(...raw.map((p) => Date.parse(p.updatedAt)));
  const shift = Date.now() - 35 * 60_000 - newest;
  mockBase = raw.map((p) => ({ ...p, repo: "acme/data-platform", updatedAt: new Date(Date.parse(p.updatedAt) + shift).toISOString() }));
  return mockBase;
}

const matchesQuery = (p: PRSummary, q: string) => {
  const needle = q.trim().toLowerCase();
  return !needle || [`#${p.number}`, p.title, p.author, p.headRef, p.repo, ...p.labels].some((s) => s.toLowerCase().includes(needle));
};

async function mockPRs(repo: string, kind: string, state: PRStateFilter, q: string): Promise<PRSummary[]> {
  let all: PRSummary[];
  if (kind === "many") {
    all = (await import("./fixtures/manyPrs")).createManyPRs(repo, 200);
  } else {
    const base = await baseMockPRs();
    const known = mockRepoList(kind).find((r) => r.nameWithOwner === repo);
    // a repo that is in the mock list gets its own PRs (as many open ones as its badge says); anything typed by hand gets the base list
    all = known ? mockRepoPRs(known, base, MOCK_VIEWER) : base.map((p) => ({ ...p, repo, url: p.url.replace("acme/data-platform", repo) }));
  }
  return all.filter((p) => (state === "all" || p.state.toLowerCase() === state) && matchesQuery(p, q));
}

// ---- repositories and cross-repo PR search ----

const mockRepoCache = new Map<string, RepoSummary[]>();
function mockRepoList(kind: string): RepoSummary[] {
  let list = mockRepoCache.get(kind);
  if (!list) {
    list = kind === "manyrepos" ? createManyRepos(1000) : fixtureRepos();
    mockRepoCache.set(kind, list);
  }
  return list;
}

const mockAllCache = new Map<string, PRSummary[]>();
async function mockAllPRs(kind: string): Promise<PRSummary[]> {
  let all = mockAllCache.get(kind);
  if (!all) {
    const base = await baseMockPRs();
    all = mockRepoList(kind).flatMap((r) => mockRepoPRs(r, base, MOCK_VIEWER));
    mockAllCache.set(kind, all);
  }
  return all;
}

const mockLatency = (fallback: number) => (params().has("mockdelay") ? mockDelay() : fallback);

/** Every repository the viewer can access, most recently pushed first. `?mockrepos=error` makes the mock fail; `?mock=manyrepos` returns 1000. */
export async function fetchRepos(opts: { signal: AbortSignal; refresh?: boolean }): Promise<ReposResult> {
  const kind = mockKind();
  if (kind) {
    await sleep(mockLatency(kind === "manyrepos" ? 900 : 600), opts.signal);
    if (params().get("mockrepos") === "error") throw new ApiError("GitHub GraphQL request failed: 502 Bad Gateway (mock)", 502);
    return { viewer: MOCK_VIEWER, repos: mockRepoList(kind), truncated: kind === "manyrepos" };
  }
  const res = await apiFetch(url("/api/repos", { refresh: opts.refresh ? 1 : undefined }), { signal: opts.signal });
  if (!res.ok) throw await httpError(res, "GET /api/repos");
  const body = (await res.json()) as Partial<ReposResult>;
  return { viewer: body.viewer ?? "", repos: body.repos ?? [], truncated: body.truncated ?? false };
}

/** Pull requests across all repositories (review requested, authored, involved, everything). */
export async function searchPRs(p: SearchParams, opts: { signal?: AbortSignal; refresh?: boolean } = {}): Promise<SearchResult> {
  const kind = mockKind();
  if (kind) {
    // ?mocksearch=error | slow (4 s) | norequests (nothing is waiting for the viewer's review)
    const mode = params().get("mocksearch");
    await sleep(mode === "slow" ? 4000 : mockLatency(300), opts.signal);
    if (mode === "error") throw new ApiError("GitHub search request failed: 502 Bad Gateway (mock)", 502);
    if (mode === "norequests" && p.scope === "review-requested") return { prs: [], truncated: false, scope: p.scope };
    const hits = (await mockAllPRs(kind))
      .filter((pr) => (p.state === "all" || pr.state.toLowerCase() === p.state) && inScope(p.scope, pr) && matchesQuery(pr, p.q))
      .sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt));
    const prs = hits.slice(0, p.limit);
    rememberTitles("", prs);
    return { prs, truncated: hits.length > prs.length, scope: p.scope };
  }
  const res = await apiFetch(url("/api/search/prs", { scope: p.scope, state: p.state, q: p.q.trim(), limit: p.limit, refresh: opts.refresh ? 1 : undefined }), { signal: opts.signal });
  if (!res.ok) throw await httpError(res, "GET /api/search/prs");
  const body = (await res.json()) as Partial<SearchResult>;
  const prs = body.prs ?? [];
  rememberTitles("", prs);
  return { prs, truncated: body.truncated ?? false, scope: body.scope ?? p.scope };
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
    const review = withMockFingerprints(await loadFixture(kind));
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
  const res = await apiFetch(url("/api/review", { ...refQuery(ref), refresh: opts.refresh ? 1 : undefined }), { signal: opts.signal });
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
  const res = await apiFetch(url("/api/status", refQuery(ref)), { signal });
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
  // ?mock=manyfiles adds 300 changed files outside the assets, for the file lane's scale behaviour
  const { withManyFiles, withMockFiles } = await import("./fixtures/files");
  const { withMockRendered } = await import("./fixtures/rendered");
  const { withMockColumns } = await import("./fixtures/columns");
  const review = withMockColumns(withMockRendered(withMockValidation((kind === "manyfiles" ? withManyFiles : withMockFiles)(structuredClone(mod.default) as Review), params().get("mockvalidation"))));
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
  const res = await apiFetch(url("/api/file", { ...refQuery(ref), path, side }));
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
    // ?mockwrite=ownpr: the viewer wrote this PR, so approving and requesting changes are not allowed
    const base: Conversation = { ...freshen(structuredClone(mod.default) as Conversation), viewerDidAuthor: params().get("mockwrite") === "ownpr" };
    return (mockEdits.get(refKey(ref)) ?? []).reduce<Conversation>((c, edit) => edit(c), base);
  }
  const res = await apiFetch(url("/api/conversation", { ...refQuery(ref), refresh: opts.refresh ? 1 : undefined }), { signal: opts.signal });
  if (!res.ok) throw await httpError(res, "GET /api/conversation");
  const c = (await res.json()) as Conversation;
  return { ...c, comments: c.comments ?? [], threads: c.threads ?? [] };
}

// ---- writes ----

/** Every write is a POST with these headers; the backend refuses anything else (CSRF guard). */
async function postJSON<T>(path: string, body: unknown): Promise<T> {
  let res: Response;
  try {
    res = await apiFetch(path, { method: "POST", headers: { "Content-Type": "application/json", "X-Breview": "1" }, body: JSON.stringify(body) });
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

/** Submits a review: a verdict, an optional summary and all the inline comments in one go. */
export function submitReview(ref: PRRef, p: SubmitPayload): Promise<ReviewResult> {
  if (mockKind()) {
    const first = p.comments[0];
    if (params().get("mockwrite") === "ownpr" && p.event !== "COMMENT") {
      return sleep(400).then(() => {
        throw new ApiError("GitHub does not let you approve or request changes on your own pull request; submit it as a comment instead", 422);
      });
    }
    return mockWrite(
      ref,
      "review",
      (): ReviewResult => {
        const state = p.event === "APPROVE" ? "APPROVED" : p.event === "REQUEST_CHANGES" ? "CHANGES_REQUESTED" : "COMMENTED";
        return {
          url: `https://github.com/${ref.repo}/pull/${ref.number}#pullrequestreview-${9000 + ++mockSeq}`,
          state,
          threads: p.comments.map((c) => ({
            id: `MOCK_RT_${++mockSeq}`,
            path: c.path,
            line: c.line,
            startLine: c.startLine ?? null,
            side: c.side,
            isResolved: false,
            isOutdated: false,
            diffHunk: "",
            comments: [mockComment(ref, "inline", c.body)],
          })),
        };
      },
      (res) => (r) => {
        const withThreads = res.threads.reduce(addThread, r);
        const summary = p.body ? [{ ...mockComment(ref, "comment", p.body), kind: "review" as const, reviewState: res.state, url: res.url }] : [];
        return { ...withThreads, comments: [...withThreads.comments, ...summary], viewerLatestReview: { state: res.state, submittedAt: new Date().toISOString(), url: res.url } };
      },
      first ? `Line ${first.line} of ${first.path} is not part of the pull request's diff, so GitHub cannot attach a comment to it.` : "",
    );
  }
  return postJSON<ReviewResult>("/api/review/submit", { ...ref, ...p });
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
 * forces a 500, 409 (pending review) or 422 (line not in the diff; only new threads and reviews with comments can hit that) instead.
 * `ownpr` makes the viewer the PR's author (approving or requesting changes then fails with 422).
 */
async function mockWrite<T>(ref: PRRef, _kind: "comment" | "thread" | "reply" | "resolve" | "review", make: () => T, edit: (result: T) => (c: Conversation) => Conversation, notInDiff = ""): Promise<T> {
  await sleep(400);
  const mode = params().get("mockwrite");
  if (mode === "fail") throw new ApiError("GitHub request failed: 500 Internal Server Error (mock)", 500);
  if (mode === "pending") throw new ApiError("You have a pending review on this pull request. Submit or discard it on GitHub, then comment again.", 409);
  if (mode === "notindiff" && notInDiff) throw new ApiError(notInDiff, 422);
  const result = make();
  const key = refKey(ref);
  mockEdits.set(key, [...(mockEdits.get(key) ?? []), edit(result)]);
  return result;
}
