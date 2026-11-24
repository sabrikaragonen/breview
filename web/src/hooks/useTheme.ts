import { useCallback, useEffect, useState } from "react";
import { readStorage, writeStorage } from "./storage";

export type ThemePref = "system" | "light" | "dark";
const KEY = "breview:theme";

function initial(): ThemePref {
  const v = readStorage(KEY);
  return v === "light" || v === "dark" ? v : "system";
}

export function useTheme(): { pref: ThemePref; resolved: "light" | "dark"; cycle: () => void } {
  const [pref, setPref] = useState<ThemePref>(initial);
  const [systemDark, setSystemDark] = useState(() => window.matchMedia("(prefers-color-scheme: dark)").matches);

  useEffect(() => {
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const on = (e: MediaQueryListEvent) => setSystemDark(e.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);

  useEffect(() => {
    const root = document.documentElement;
    if (pref === "system") root.removeAttribute("data-theme");
    else root.setAttribute("data-theme", pref);
  }, [pref]);

  const cycle = useCallback(() => {
    setPref((p) => {
      const next: ThemePref = p === "system" ? "light" : p === "light" ? "dark" : "system";
      writeStorage(KEY, next);
      return next;
    });
  }, []);

  return { pref, resolved: pref === "system" ? (systemDark ? "dark" : "light") : pref, cycle };
}
