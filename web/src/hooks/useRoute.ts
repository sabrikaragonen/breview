import { useCallback, useEffect, useState } from "react";
import { buildUrl, parseRoute, type Route } from "../lib/route";

/** URL for a route, keeping the sticky params (?mock) of the current page. */
export function hrefFor(route: Route): string {
  return buildUrl(route, window.location.search, window.location.pathname);
}

/** The URL (`?repo=&pr=`) is the source of truth; back/forward work through popstate. */
export function useRoute(): { route: Route; navigate: (r: Route, opts?: { replace?: boolean }) => void } {
  const [route, setRoute] = useState<Route>(() => parseRoute(window.location.search));
  useEffect(() => {
    const on = () => setRoute(parseRoute(window.location.search));
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  const navigate = useCallback((r: Route, opts?: { replace?: boolean }) => {
    const next = hrefFor(r);
    if (next !== window.location.pathname + window.location.search) {
      if (opts?.replace) window.history.replaceState(null, "", next);
      else window.history.pushState(null, "", next);
    }
    setRoute(parseRoute(window.location.search));
  }, []);
  return { route, navigate };
}
