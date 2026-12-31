// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fetchFile, postComment } from "../api";
import { fetchChecks } from "../checksApi";
import { fetchCommits } from "../sinceApi";
import { fetchProviders } from "./aiApi";
import { apiFetch } from "./apiFetch";
import { adoptViewer, getToken, setToken, subscribe, TOKEN_KEY, type AuthChange } from "./auth";
import { fetchUpdateStatus, postUpdate } from "./updateApi";

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });
const fetchMock = vi.fn();
const sent = () => fetchMock.mock.calls.map(([, init]) => new Headers((init as RequestInit | undefined)?.headers).get("Authorization"));

const everyHelper = () => {
  const ref = { repo: "acme/pipelines", number: 1 };
  const signal = new AbortController().signal;
  return Promise.all([
    fetchFile("a.sql", "head", ref),
    postComment(ref, "hi"),
    fetchChecks(ref, { signal }),
    fetchCommits(ref, "abc", signal),
    fetchProviders(signal),
    fetchUpdateStatus(),
    postUpdate(),
  ]);
};

beforeEach(() => {
  localStorage.clear();
  fetchMock.mockReset();
  fetchMock.mockImplementation(async () => json(200, {}));
  vi.stubGlobal("fetch", fetchMock);
});
afterEach(() => vi.unstubAllGlobals());

describe("the Authorization header", () => {
  it("is not sent without a stored token", async () => {
    await everyHelper();
    expect(sent()).toEqual(Array(7).fill(null));
  });

  it("is sent by every helper, GET and POST, once a token is stored, and never in the URL", async () => {
    setToken("test-token");
    await everyHelper();
    expect(sent()).toEqual(Array(7).fill("Bearer test-token"));
    for (const [path] of fetchMock.mock.calls) expect(String(path)).not.toContain("test-token");
    // the headers the request already had are still there
    const post = fetchMock.mock.calls.find(([path]) => path === "/api/comments")?.[1] as RequestInit;
    expect(post.headers).toMatchObject({ "X-Breview": "1", "Content-Type": "application/json" });
  });

  it("only goes to /api", async () => {
    setToken("test-token");
    await expect(apiFetch("https://example.com/api/config")).rejects.toThrow();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("no source file calls fetch around the shared helper", () => {
    const sources = import.meta.glob<string>(["../**/*.{ts,tsx}", "!../**/*.test.ts", "!./apiFetch.ts"], { query: "?raw", import: "default", eager: true });
    expect(Object.keys(sources).length).toBeGreaterThan(50);
    const offenders = Object.entries(sources)
      .filter(([, code]) => /(?<![\w.])fetch\(|EventSource|XMLHttpRequest|sendBeacon|new WebSocket/.test(code))
      .map(([file]) => file);
    expect(offenders).toEqual([]);
  });
});

describe("a 401", () => {
  const changes: AuthChange[] = [];
  let off = () => {};
  beforeEach(() => {
    changes.length = 0;
    off = subscribe((c) => changes.push(c));
  });
  afterEach(() => off());

  it("drops the token and reports it once, however many requests were in flight", async () => {
    setToken("test-token");
    fetchMock.mockImplementation(async () => json(401, { error: "bad", code: "auth_invalid" }));
    await Promise.all([apiFetch("/api/a"), apiFetch("/api/b"), apiFetch("/api/c")]);
    expect(getToken()).toBe("");
    expect(changes).toEqual(["set", "rejected"]);
  });

  it("answering an older token leaves the newer one alone", async () => {
    setToken("old");
    fetchMock.mockImplementation(async () => {
      localStorage.setItem(TOKEN_KEY, "new");
      return json(401, { error: "bad", code: "auth_invalid" });
    });
    await apiFetch("/api/a");
    expect(getToken()).toBe("new");
  });

  it("without a token or a code (local mode, gh not logged in) is left to the caller", async () => {
    fetchMock.mockImplementation(async () => json(401, { error: "run gh auth login" }));
    const res = await apiFetch("/api/repos");
    expect(await res.json()).toEqual({ error: "run gh auth login" });
    expect(changes).toEqual([]);
  });
});

describe("adoptViewer", () => {
  it("keeps stored work for the same user and removes it for another one", () => {
    adoptViewer("alice");
    localStorage.setItem("breview:pending:acme/x#1", "[]");
    localStorage.setItem("breview:recent-repos", "[]");
    localStorage.setItem("breview:theme", "dark");
    adoptViewer("alice");
    expect(localStorage.getItem("breview:pending:acme/x#1")).toBe("[]");
    adoptViewer("bob");
    expect(localStorage.getItem("breview:pending:acme/x#1")).toBeNull();
    expect(localStorage.getItem("breview:recent-repos")).toBeNull();
    expect(localStorage.getItem("breview:theme")).toBe("dark");
  });
});
