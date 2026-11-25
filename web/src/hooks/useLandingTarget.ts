import { useEffect, useState } from "react";
import { decideLanding, LANDING_WAIT_MS, type CountPhase, type LandingTarget } from "../lib/defaultView";

/** Decided once per page load, so coming back to "/" later never flips to another view. */
let decided: LandingTarget | null = null;

/** What "/" should show; null while undecided (a neutral loading state, never a view that later changes). */
export function useLandingTarget(enabled: boolean, defaultRepo: string, reviewRequested: CountPhase): LandingTarget | null {
  const [target, setTarget] = useState<LandingTarget | null>(decided);
  const [timedOut, setTimedOut] = useState(false);

  useEffect(() => {
    if (!enabled || decided) return;
    const t = window.setTimeout(() => setTimedOut(true), LANDING_WAIT_MS);
    return () => window.clearTimeout(t);
  }, [enabled]);

  const count = reviewRequested.phase === "ready" ? reviewRequested.count : -1;
  useEffect(() => {
    if (!enabled || decided) return;
    const d = decideLanding(reviewRequested, defaultRepo, timedOut);
    if (d) {
      decided = d;
      setTarget(d);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- phase and count fully describe `reviewRequested`
  }, [enabled, reviewRequested.phase, count, defaultRepo, timedOut]);

  return enabled ? target : null;
}
