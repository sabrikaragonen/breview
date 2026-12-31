import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, fetchConfig } from "../api";
import { adoptViewer, clearToken, getToken, hasRejectedNotice, page, setRejectedNotice, setToken, subscribe } from "../lib/auth";
import type { AppConfig } from "../types";
import type { HostedSession, ServerConfig } from "../types/hosted";

export type ConfigState =
  | { phase: "loading" }
  | { phase: "error"; message: string }
  | { phase: "signin"; rejected: boolean }
  | { phase: "ready"; config: AppConfig; session: HostedSession | null };

/**
 * Loads /api/config and decides what the app may show: the app itself, or in hosted mode the sign-in screen.
 * In local mode (no `authRequired`) it is just "load the config".
 */
export function useAuthGate() {
  const [state, setState] = useState<ConfigState>({ phase: "loading" });
  const stateRef = useRef(state);
  stateRef.current = state;

  const signOut = useCallback(() => {
    clearToken();
    setRejectedNotice(false);
    setState({ phase: "signin", rejected: false });
    page.reload();
  }, []);

  const accept = useCallback(
    (config: ServerConfig, mock: boolean) => {
      if (!config.authRequired) {
        // a local server must never be sent a token left over in this origin's storage (mock mode says nothing about the server)
        if (!mock && getToken()) clearToken();
        setState({ phase: "ready", config, session: null });
      } else if (!getToken()) {
        setState({ phase: "signin", rejected: hasRejectedNotice() });
      } else {
        setRejectedNotice(false);
        const viewer = config.viewer ?? "";
        adoptViewer(viewer);
        setState({ phase: "ready", config, session: { viewer, signOut } });
      }
    },
    [signOut],
  );

  const reload = useCallback(() => {
    setState({ phase: "loading" });
    fetchConfig()
      .then((r) => accept(r.config, r.mock))
      .catch((e: unknown) => {
        // a 401 has already moved to the sign-in screen
        if (e instanceof ApiError && e.status === 401) setState({ phase: "signin", rejected: stateRef.current.phase === "signin" && stateRef.current.rejected });
        else setState({ phase: "error", message: e instanceof Error ? e.message : String(e) });
      });
  }, [accept]);

  useEffect(
    () =>
      subscribe((change) => {
        if (change === "external") return page.reload();
        // on the sign-in screen the form reports the server's answer itself
        if (change !== "rejected" || stateRef.current.phase === "signin") return;
        const wasSignedIn = stateRef.current.phase === "ready";
        const next: ConfigState = { phase: "signin", rejected: true };
        stateRef.current = next;
        setState(next);
        if (wasSignedIn) {
          setRejectedNotice(true);
          page.reload();
        }
      }),
    [],
  );
  useEffect(reload, [reload]);

  const signIn = useCallback(
    async (token: string) => {
      setRejectedNotice(false);
      setState({ phase: "signin", rejected: false });
      setToken(token);
      try {
        const r = await fetchConfig();
        accept(r.config, r.mock);
      } catch (e) {
        clearToken();
        throw e;
      }
    },
    [accept],
  );

  return { state, reload, signIn, signOut };
}
