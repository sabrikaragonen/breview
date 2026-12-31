import { ApiError } from "../api";
import { apiFetch } from "./apiFetch";
import type { UpdateInfo, UpdateStatus } from "../types/update";

const param = () => new URLSearchParams(window.location.search).get("mockupdate");

/** ?mockupdate=available|downloading|error shows the chip with fixture data (no backend needed). */
export const mockUpdateKind = (): string | null => {
  const k = param();
  return k === "available" || k === "downloading" || k === "error" || k === "updated" ? k : null;
};

export const MOCK_INFO: UpdateInfo = {
  current: "0.2.0",
  latest: "0.3.0",
  available: true,
  publishedAt: new Date(Date.now() - 3 * 86400_000).toISOString(),
  notesUrl: "https://github.com/acme/breview/releases/tag/v0.3.0",
  checkedAt: new Date().toISOString(),
};

const MOCK_UPDATED: UpdateInfo = { ...MOCK_INFO, current: "0.3.0", available: false, justUpdatedFrom: "0.2.0" };

export async function fetchUpdateInfo(): Promise<UpdateInfo | null> {
  if (mockUpdateKind() === "updated") return MOCK_UPDATED;
  if (mockUpdateKind()) return MOCK_INFO;
  try {
    const res = await apiFetch("/api/config");
    if (!res.ok) return null;
    const body = (await res.json()) as { update?: UpdateInfo };
    return body.update ?? null;
  } catch {
    return null;
  }
}

export async function fetchServerVersion(): Promise<string | undefined> {
  const res = await apiFetch("/api/config", { cache: "no-store" });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return ((await res.json()) as { version?: string }).version;
}

export async function fetchUpdateStatus(): Promise<UpdateStatus> {
  const res = await apiFetch("/api/update/status", { cache: "no-store" });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return (await res.json()) as UpdateStatus;
}

/** Local-only action: downloads and installs a release and restarts the server; it never touches GitHub state. */
export async function postUpdate(): Promise<UpdateStatus> {
  let res: Response;
  try {
    res = await apiFetch("/api/update", { method: "POST", headers: { "Content-Type": "application/json", "X-Breview": "1" }, body: "{}" });
  } catch (err) {
    throw new ApiError(`Could not reach the server: ${err instanceof Error ? err.message : String(err)}`, 0);
  }
  const text = await res.text();
  if (!res.ok) {
    let msg = `Update failed: HTTP ${res.status}`;
    try {
      const b: unknown = JSON.parse(text);
      if (b && typeof b === "object" && "error" in b && typeof b.error === "string") msg = b.error;
    } catch {
      /* keep the generic message */
    }
    throw new ApiError(msg, res.status);
  }
  return JSON.parse(text) as UpdateStatus;
}
