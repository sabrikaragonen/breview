import { createContext, useContext } from "react";
import type { HostedSession } from "../types/hosted";

export const HostedContext = createContext<HostedSession | null>(null);

/** Null in local mode. Used to show the account controls and to hide what only makes sense on the user's own machine. */
export const useHosted = (): HostedSession | null => useContext(HostedContext);
