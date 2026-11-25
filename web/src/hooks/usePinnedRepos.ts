import { useCallback, useMemo } from "react";
import { useStoredState } from "./storage";

const KEY = "breview:pinned-repos";
const isStrings = (v: unknown): v is string[] => Array.isArray(v) && v.every((x) => typeof x === "string");

/** Repositories the user starred; kept in localStorage. */
export function usePinnedRepos(): { pinned: ReadonlySet<string>; toggle: (repo: string) => void } {
  const [list, setList] = useStoredState<string[]>(KEY, [], isStrings);
  const pinned = useMemo(() => new Set(list), [list]);
  const toggle = useCallback((repo: string) => setList(list.includes(repo) ? list.filter((r) => r !== repo) : [...list, repo]), [list, setList]);
  return { pinned, toggle };
}
