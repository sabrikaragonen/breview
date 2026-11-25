import { useEffect, useState } from "react";

/** How much of the top bar fits: everything, the count chips folded into one menu, or also Files and Reload folded into "⋯". */
export type TopBarTier = "full" | "compact" | "tight";

export const tierFor = (width: number): TopBarTier => (width >= 2100 ? "full" : width >= 1380 ? "compact" : "tight");

export function useTopBarTier(): TopBarTier {
  const [tier, setTier] = useState(() => tierFor(window.innerWidth));
  useEffect(() => {
    const on = () => setTier(tierFor(window.innerWidth));
    window.addEventListener("resize", on);
    return () => window.removeEventListener("resize", on);
  }, []);
  return tier;
}
