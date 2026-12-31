import { ApiError, mockKind } from "../api";
import { apiFetch } from "./apiFetch";
import type { PRRef } from "../types";
import type { AIJob, AIProviders, AIScope } from "../types/ai";
import { mockAIScenario, mockCancel, mockLookup, mockPoll, mockProviders, mockStart } from "./aiMock";

const mockScenario = () => mockAIScenario(window.location.search);

async function failure(res: Response, what: string): Promise<ApiError> {
  const text = await res.text().catch(() => "");
  try {
    const body: unknown = JSON.parse(text);
    if (body && typeof body === "object" && "error" in body && typeof body.error === "string" && body.error) return new ApiError(body.error, res.status);
  } catch {
    /* not JSON */
  }
  return new ApiError(`${what} failed: ${res.status} ${res.statusText}`, res.status);
}

const sleep = (ms: number, signal?: AbortSignal) =>
  new Promise<void>((resolve, reject) => {
    if (signal?.aborted) return reject(new DOMException("Aborted", "AbortError"));
    const t = setTimeout(resolve, ms);
    signal?.addEventListener("abort", () => {
      clearTimeout(t);
      reject(new DOMException("Aborted", "AbortError"));
    });
  });

function query(ref: PRRef | null, scope: AIScope, nodeId: string, provider: string): string {
  const q = new URLSearchParams();
  if (ref) {
    q.set("repo", ref.repo);
    q.set("number", String(ref.number));
  }
  q.set("scope", scope);
  if (nodeId) q.set("nodeId", nodeId);
  if (provider) q.set("provider", provider);
  return q.toString();
}

async function send(method: "POST" | "DELETE", path: string, body?: unknown): Promise<AIJob> {
  let res: Response;
  try {
    res = await apiFetch(path, { method, headers: { "Content-Type": "application/json", "X-Breview": "1" }, body: body === undefined ? undefined : JSON.stringify(body) });
  } catch (err) {
    throw new ApiError(`Could not reach the server: ${err instanceof Error ? err.message : String(err)}`, 0);
  }
  if (!res.ok) throw await failure(res, `${method} ${path}`);
  return (await res.json()) as AIJob;
}

/** Which agent CLIs are installed. An older backend without the endpoint counts as none. */
export async function fetchProviders(signal?: AbortSignal): Promise<AIProviders> {
  if (mockKind()) {
    await sleep(150, signal);
    return mockProviders(mockScenario());
  }
  try {
    const res = await apiFetch("/api/ai/providers", { signal });
    if (!res.ok) return { providers: [], default: "" };
    const p = (await res.json()) as Partial<AIProviders>;
    return { providers: p.providers ?? [], default: p.default ?? "" };
  } catch (err) {
    if (err instanceof DOMException && err.name === "AbortError") throw err;
    return { providers: [], default: "" };
  }
}

/** The running or cached summary, without starting anything. */
export async function lookupSummary(ref: PRRef | null, scope: AIScope, nodeId: string, provider: string, signal: AbortSignal): Promise<AIJob> {
  if (mockKind()) {
    await sleep(120, signal);
    return mockLookup(scope, nodeId, provider);
  }
  const res = await apiFetch(`/api/ai/summary?${query(ref, scope, nodeId, provider)}`, { signal });
  if (!res.ok) throw await failure(res, "GET /api/ai/summary");
  return (await res.json()) as AIJob;
}

/** Starts a run (explicit user action only), joins the one that is running, or returns the cached summary. */
export async function startSummary(ref: PRRef | null, scope: AIScope, nodeId: string, provider: string, refresh: boolean): Promise<AIJob> {
  if (mockKind()) {
    await sleep(200);
    return mockStart(mockScenario(), scope, nodeId, provider, refresh);
  }
  return send("POST", "/api/ai/summary", { ...(ref ?? {}), scope, nodeId: nodeId || undefined, provider, refresh: refresh || undefined });
}

export async function pollSummary(jobId: string, signal: AbortSignal): Promise<AIJob> {
  if (mockKind()) {
    await sleep(60, signal);
    const j = mockPoll(jobId);
    if (!j) throw new ApiError("unknown job (the server may have restarted)", 404);
    return j;
  }
  const res = await apiFetch(`/api/ai/summary?jobId=${encodeURIComponent(jobId)}`, { signal });
  if (!res.ok) throw await failure(res, "GET /api/ai/summary");
  return (await res.json()) as AIJob;
}

/** Stops the run and kills the CLI process. */
export async function cancelSummary(jobId: string): Promise<AIJob | null> {
  if (mockKind()) return mockCancel(jobId);
  try {
    return await send("DELETE", `/api/ai/summary?jobId=${encodeURIComponent(jobId)}`);
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null;
    throw err;
  }
}
