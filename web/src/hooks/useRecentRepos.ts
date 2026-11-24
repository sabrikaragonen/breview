import { useCallback } from "react";
import { useStoredState } from "./storage";

const KEY = "breview:recent-repos";
const MAX = 6;
const isStrings = (v: unknown): v is string[] => Array.isArray(v) && v.every((x) => typeof x === "string");

export function useRecentRepos(): { recent: string[]; remember: (repo: string) => void } {
  const [recent, setRecent] = useStoredState<string[]>(KEY, [], isStrings);
  const remember = useCallback(
    (repo: string) => {
      if (!repo || recent[0] === repo) return;
      setRecent([repo, ...recent.filter((r) => r !== repo)].slice(0, MAX));
    },
    [recent, setRecent],
  );
  return { recent, remember };
}
