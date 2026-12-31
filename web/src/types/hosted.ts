import type { AppConfig } from "../types";

/** What GET /api/config adds in hosted mode. Both fields are absent in local mode. */
export interface HostedFields {
  hosted?: boolean;
  authRequired?: boolean;
}

/** Without a token a hosted server answers with `HostedFields` only, so the rest is there only once signed in. */
export type ServerConfig = AppConfig & HostedFields;

/** `code` of a 401 answer: no token, or a bad one. */
export type AuthErrorCode = "auth_required" | "auth_invalid";

/** The signed-in user of a hosted server; the context is null in local mode. */
export interface HostedSession {
  /** GitHub login; "" when the server did not say */
  viewer: string;
  signOut: () => void;
}
