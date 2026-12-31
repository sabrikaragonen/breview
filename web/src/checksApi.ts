import { mockKind } from "./api";
import { apiFetch } from "./lib/apiFetch";
import type { PRRef } from "./types";
import type { Check, Checks } from "./types/validation";

const iso = (minutesAgo: number): string => new Date(Date.now() - minutesAgo * 60_000).toISOString();

function run(name: string, workflow: string, conclusion: string, startedMin: number, durMin: number, required = false): Check {
  const done = conclusion !== "";
  return {
    name,
    status: done ? "completed" : "in_progress",
    conclusion,
    url: `https://github.com/acme/data-platform/actions/runs/1/job/${encodeURIComponent(name)}`,
    startedAt: iso(startedMin),
    completedAt: done ? iso(startedMin - durMin) : "",
    workflow,
    isRequired: required,
  };
}

/** CI fixtures for `?mockci=success|failure|pending|neutral|none` (default: failure). */
export function mockChecks(kind: string): Checks {
  const base = { mergeable: "MERGEABLE", reviewDecision: "REVIEW_REQUIRED" };
  switch (kind) {
    case "none":
      return { overall: "none", checks: [], ...base };
    case "success":
      return {
        overall: "success",
        ...base,
        reviewDecision: "APPROVED",
        checks: [
          run("lint", "CI Checks", "success", 9, 1, true),
          run("test (ubuntu)", "CI Checks", "success", 9, 4, true),
          run("test (windows)", "CI Checks", "success", 9, 6),
          run("Build Documentation", "Docs Build", "success", 9, 2),
          run("Docker Build", "CI Checks", "skipped", 9, 0),
        ],
      };
    case "neutral":
      return { overall: "neutral", ...base, checks: [run("Docker Build", "CI Checks", "skipped", 9, 0), run("Greptile Review", "Greptile Apps", "neutral", 9, 1)] };
    case "pending":
      return {
        overall: "pending",
        ...base,
        checks: [
          run("lint", "CI Checks", "success", 4, 1, true),
          run("test (ubuntu)", "CI Checks", "", 4, 0, true),
          run("test (windows)", "CI Checks", "", 4, 0),
          run("end2end", "CI Checks", "", 3, 0),
          run("Build Documentation", "Docs Build", "success", 4, 2),
          { name: "ci/legacy-deploy", status: "pending", conclusion: "", url: "https://example.com/deploy", startedAt: iso(4), completedAt: "", isRequired: false },
        ],
      };
    default:
      return {
        overall: "failure",
        ...base,
        checks: [
          run("lint", "CI Checks", "success", 9, 1, true),
          run("test (ubuntu)", "CI Checks", "failure", 9, 5, true),
          run("test (windows)", "CI Checks", "cancelled", 9, 3),
          run("end2end", "CI Checks", "success", 9, 7),
          run("Build Documentation", "Docs Build", "success", 9, 2),
          run("Docker Build", "CI Checks", "skipped", 9, 0),
          run("Greptile Review", "Greptile Apps", "success", 9, 1),
        ],
      };
  }
}

/** GET /api/checks, or a fixture in mock mode (`?mockci=`; `?mockci=error` fails). */
export async function fetchChecks(ref: PRRef, opts: { signal: AbortSignal; refresh?: boolean }): Promise<Checks> {
  if (mockKind()) {
    const kind = new URLSearchParams(window.location.search).get("mockci") ?? "failure";
    if (kind === "error") throw new Error("GitHub GraphQL request failed: 502 Bad Gateway (mock)");
    return mockChecks(kind);
  }
  const q = new URLSearchParams({ repo: ref.repo, number: String(ref.number) });
  if (opts.refresh) q.set("refresh", "1");
  const res = await apiFetch(`/api/checks?${q}`, { signal: opts.signal });
  if (!res.ok) {
    let msg = `GET /api/checks failed: ${res.status} ${res.statusText}`;
    try {
      const body: unknown = await res.json();
      if (body && typeof body === "object" && "error" in body && typeof body.error === "string") msg = body.error;
    } catch {
      /* not JSON */
    }
    throw new Error(msg);
  }
  return (await res.json()) as Checks;
}
