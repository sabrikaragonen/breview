export interface Route {
  repo: string;
  /** null = picker page */
  pr: number | null;
}

/** Query params that must survive in-app navigation. */
const STICKY = ["mock", "mockdelay", "mockbump", "mockwrite"];

export function parseRoute(search: string): Route {
  const p = new URLSearchParams(search);
  const n = Number(p.get("pr"));
  return { repo: (p.get("repo") ?? "").trim(), pr: Number.isSafeInteger(n) && n > 0 ? n : null };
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
  return parts.length ? `${pathname}?${parts.join("&")}` : pathname;
}
