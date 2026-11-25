import type { ViewId } from "../types";
import { isViewId } from "./views";

export interface Route {
  /** "" on the landing page when a cross-repo view (or nothing yet) is selected */
  repo: string;
  /** null = browser page */
  pr: number | null;
  /** On the browser page: the cross-repo view being browsed. On a review: the view the user came from, so "back" returns to it. */
  view: ViewId | null;
}

/** Query params that must survive in-app navigation. */
const STICKY = ["mock", "mockdelay", "mockbump", "mockwrite", "mockrepos", "mocksearch"];

export function parseRoute(search: string): Route {
  const p = new URLSearchParams(search);
  const n = Number(p.get("pr"));
  const view = p.get("view");
  return { repo: (p.get("repo") ?? "").trim(), pr: Number.isSafeInteger(n) && n > 0 ? n : null, view: isViewId(view) ? view : null };
}

export function buildUrl(route: Route, currentSearch: string, pathname = "/"): string {
  const cur = new URLSearchParams(currentSearch);
  const parts: string[] = [];
  for (const k of STICKY) {
    const v = cur.get(k);
    if (v !== null) parts.push(`${k}=${encodeURIComponent(v)}`);
  }
  if (route.repo) parts.push(`repo=${encodeURIComponent(route.repo).replace(/%2F/gi, "/")}`);
  if (route.pr !== null && route.repo) parts.push(`pr=${route.pr}`);
  // a repository view is not inside a cross-repo view
  if (route.view && !(route.repo && route.pr === null)) parts.push(`view=${route.view}`);
  return parts.length ? `${pathname}?${parts.join("&")}` : pathname;
}

/** Where "All pull requests" / back goes from a review: the view it was opened from, else the PR's repository. */
export function browseRoute(view: ViewId | null, repo: string): Route {
  return view ? { repo: "", pr: null, view } : { repo, pr: null, view: null };
}
