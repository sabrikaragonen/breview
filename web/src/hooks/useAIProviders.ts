import { useEffect, useState } from "react";
import { fetchProviders } from "../lib/aiApi";
import type { AIProviders } from "../types/ai";

/** Which agent CLIs the backend found; null until known. Asked once per page load. */
export function useAIProviders(): AIProviders | null {
  const [providers, setProviders] = useState<AIProviders | null>(null);
  useEffect(() => {
    const ac = new AbortController();
    fetchProviders(ac.signal)
      .then(setProviders)
      .catch(() => undefined);
    return () => ac.abort();
  }, []);
  return providers;
}
