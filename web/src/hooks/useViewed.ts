import { useCallback, useMemo, useState } from "react";
import type { PRInfo } from "../types";
import { readStorage, writeStorage } from "./storage";

export function viewedKey(pr: PRInfo): string {
  return `breview:viewed:${pr.repo}#${pr.number}@${pr.headSha}`;
}

function load(key: string): Set<string> {
  const raw = readStorage(key);
  if (!raw) return new Set();
  try {
    const parsed: unknown = JSON.parse(raw);
    if (Array.isArray(parsed)) return new Set(parsed.filter((x): x is string => typeof x === "string"));
  } catch {
    /* ignore corrupt data */
  }
  return new Set();
}

export function useViewed(pr: PRInfo): { viewed: ReadonlySet<string>; toggle: (id: string) => void } {
  const key = viewedKey(pr);
  const [state, setState] = useState(() => ({ key, set: load(key) }));
  const current = state.key === key ? state.set : load(key);
  const toggle = useCallback(
    (id: string) => {
      setState((prev) => {
        const next = new Set(prev.key === key ? prev.set : load(key));
        if (next.has(id)) next.delete(id);
        else next.add(id);
        writeStorage(key, JSON.stringify([...next]));
        return { key, set: next };
      });
    },
    [key],
  );
  return useMemo(() => ({ viewed: current, toggle }), [current, toggle]);
}
