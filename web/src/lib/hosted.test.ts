// @vitest-environment jsdom
import { act, createElement, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });
const update = { current: "0.2.0", latest: "0.3.0", available: true, checkedAt: "2026-01-01T00:00:00Z" };
const config = { defaultRepo: "acme/pipelines", local: false, viewer: "octo-dev", version: "0.2.0", update };

/** A server in hosted mode (accepting only "good") or in local mode. */
function server(hosted: boolean) {
  const calls: { path: string; auth: string | null }[] = [];
  const state = { expired: false };
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    const auth = new Headers(init?.headers).get("Authorization");
    calls.push({ path, auth });
    if (hosted) {
      if (!auth) return path === "/api/config" ? json(200, { hosted: true, authRequired: true }) : json(401, { error: "sign in", code: "auth_required" });
      if (auth !== "Bearer good" || state.expired) return json(401, { error: "GitHub rejected this token", code: "auth_invalid" });
    }
    if (path === "/api/config") return json(200, hosted ? { ...config, hosted: true, authRequired: true } : config);
    if (path.startsWith("/api/repos")) return json(200, { viewer: "octo-dev", repos: [], truncated: false });
    return json(200, { repo: "acme/pipelines", prs: [], truncated: false, scope: "all" });
  });
  return { calls, state };
}

let root: Root | null = null;
let host: HTMLElement;
const text = () => host.textContent ?? "";
const settle = () => act(() => new Promise<void>((r) => setTimeout(r, 20)));
const tokenInput = () => host.querySelector<HTMLInputElement>('input[type="password"]');

async function mount(node: ReactNode) {
  host = document.body.appendChild(document.createElement("div"));
  root = createRoot(host);
  await act(async () => root?.render(node));
  await settle();
}

/** Fresh modules each time: the app keeps caches at module level, as after a page load. */
async function load() {
  vi.resetModules();
  const [{ default: App }, auth] = await Promise.all([import("../App"), import("./auth")]);
  const reload = vi.spyOn(auth.page, "reload").mockImplementation(() => {});
  return { App, auth, reload };
}

async function submit(token: string) {
  const input = tokenInput();
  if (!input) throw new Error("no token input");
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set?.call(input, token);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await act(async () => void host.querySelector("form")?.requestSubmit());
  await settle();
}

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} unobserve() {} });
  window.matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} }) as unknown as MediaQueryList;
  window.history.replaceState(null, "", "/");
  localStorage.clear();
  sessionStorage.clear();
});
afterEach(async () => {
  await act(async () => root?.unmount());
  root = null;
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("hosted mode", () => {
  it("asks for a token, then shows the app with the login, a way out, and no update notice", async () => {
    const { calls } = server(true);
    const { App, auth } = await load();
    await mount(createElement(App));
    expect(tokenInput()).not.toBeNull();
    expect(text()).not.toContain("rejected or expired");
    expect(calls).toEqual([{ path: "/api/config", auth: null }]);

    await submit("  good  ");
    expect(tokenInput()).toBeNull();
    expect(auth.getToken()).toBe("good");
    expect(text()).toContain("octo-dev");
    expect(text()).toContain("Sign out");
    expect(text()).not.toContain("Update available");
    expect(calls.slice(1).every((c) => c.auth === "Bearer good")).toBe(true);
  });

  it("shows the server's error inline for a bad token and forgets it", async () => {
    server(true);
    const { App, auth, reload } = await load();
    await mount(createElement(App));
    await submit("bad");
    expect(host.querySelector('[role="alert"]')?.textContent).toBe("GitHub rejected this token");
    expect(tokenInput()).not.toBeNull();
    expect(auth.getToken()).toBe("");
    expect(text()).not.toContain("rejected or expired");
    expect(reload).not.toHaveBeenCalled();
  });

  it("returns to the sign-in screen when a stored token is refused at start, without looping", async () => {
    const { calls } = server(true);
    const { App, auth, reload } = await load();
    auth.setToken("old");
    await mount(createElement(App));
    await settle();
    expect(tokenInput()).not.toBeNull();
    expect(text()).toContain("rejected or expired");
    expect(auth.getToken()).toBe("");
    expect(calls).toHaveLength(1);
    expect(reload).not.toHaveBeenCalled();
  });

  it("a 401 mid-session signs out, reloads once to drop the caches, and stays on the sign-in screen", async () => {
    const { calls, state } = server(true);
    const first = await load();
    first.auth.setToken("good");
    await mount(createElement(first.App));
    expect(text()).toContain("Sign out");

    state.expired = true;
    const { apiFetch } = await import("./apiFetch");
    await act(async () => void (await Promise.all([apiFetch("/api/status"), apiFetch("/api/checks")])));
    await settle();
    expect(tokenInput()).not.toBeNull();
    expect(text()).toContain("rejected or expired");
    expect(first.auth.getToken()).toBe("");
    expect(first.reload).toHaveBeenCalledTimes(1);

    // after the reload: the note is still there, and nothing but the config is asked for
    await act(async () => root?.unmount());
    const before = calls.length;
    const second = await load();
    await mount(createElement(second.App));
    expect(text()).toContain("rejected or expired");
    expect(calls.slice(before)).toEqual([{ path: "/api/config", auth: null }]);
  });

  it("sign out clears the token and shows the sign-in screen without the note", async () => {
    server(true);
    const { App, auth, reload } = await load();
    auth.setToken("good");
    await mount(createElement(App));
    await act(async () => [...host.querySelectorAll("button")].find((b) => b.textContent === "Sign out")?.click());
    expect(tokenInput()).not.toBeNull();
    expect(text()).not.toContain("rejected or expired");
    expect(auth.getToken()).toBe("");
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it("does not mount the AI summary or ask for providers", async () => {
    const { calls } = server(true);
    vi.resetModules();
    const { HostedContext } = await import("../components/HostedContext");
    const { AIProvider } = await import("../components/AIProvider");
    const { useAIRaw } = await import("../components/AIContext");
    const Probe = () => createElement("p", null, useAIRaw() === null ? "no ai" : "ai");
    const review = { pr: { headSha: "abc" }, nodes: [] } as never;
    await mount(createElement(HostedContext.Provider, { value: { viewer: "octo-dev", signOut() {} } }, createElement(AIProvider, { pr: null, review, children: createElement(Probe) })));
    expect(text()).toBe("no ai");
    expect(calls).toEqual([]);
  });
});

describe("local mode", () => {
  it("has no token UI, sends no header, and keeps the update notice", async () => {
    const { calls } = server(false);
    const { App, reload } = await load();
    await mount(createElement(App));
    expect(tokenInput()).toBeNull();
    expect(text()).not.toContain("Sign out");
    expect(text()).not.toContain("octo-dev");
    expect(text()).toContain("Update available");
    expect(calls.length).toBeGreaterThan(1);
    expect(calls.every((c) => c.auth === null)).toBe(true);
    expect(reload).not.toHaveBeenCalled();
  });
});
