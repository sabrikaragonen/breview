import { useCallback, useEffect, useState } from "react";

function parse(): string | null {
  const h = window.location.hash.replace(/^#/, "");
  const p = new URLSearchParams(h);
  return p.get("node");
}

/** Selected node id mirrored in `#node=<id>` so a refresh keeps the selection. */
export function useHashSelection(): [string | null, (id: string | null) => void] {
  const [sel, setSel] = useState<string | null>(parse);
  useEffect(() => {
    const on = () => setSel(parse());
    window.addEventListener("hashchange", on);
    return () => window.removeEventListener("hashchange", on);
  }, []);
  const set = useCallback((id: string | null) => {
    setSel(id);
    const url = new URL(window.location.href);
    url.hash = id ? `node=${encodeURIComponent(id)}` : "";
    window.history.replaceState(null, "", url.toString());
  }, []);
  return [sel, set];
}
