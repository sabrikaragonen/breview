import { getToken, rejectToken } from "./auth";

async function authCode(res: Response): Promise<string> {
  try {
    const body: unknown = await res.clone().json();
    if (body && typeof body === "object" && "code" in body && typeof body.code === "string") return body.code;
  } catch {
    /* not JSON */
  }
  return "";
}

/**
 * `fetch` for our own /api. Sends the token when one is stored (hosted mode) and reports a refusal of it.
 * Without a token the request is exactly what `fetch` would send.
 */
export async function apiFetch(path: string, init?: RequestInit): Promise<Response> {
  // the token must only ever travel to our own server
  if (!path.startsWith("/api/")) throw new Error("apiFetch is only for /api requests");
  const token = getToken();
  const res = token
    ? await fetch(path, { ...init, headers: { ...(init?.headers as Record<string, string> | undefined), Authorization: `Bearer ${token}` } })
    : await (init ? fetch(path, init) : fetch(path));
  if (res.status === 401) {
    const code = await authCode(res);
    // Local mode answers 401 too (gh not logged in), with no code and no token sent: not ours to handle.
    // A late answer to an older token must not throw away the one stored since.
    if ((token || code === "auth_required" || code === "auth_invalid") && getToken() === token) rejectToken();
  }
  return res;
}
