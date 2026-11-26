/** GET /api/config "update": the result of the last release check. */
export interface UpdateInfo {
  current: string;
  latest: string;
  available: boolean;
  publishedAt?: string;
  notesUrl?: string;
  checkedAt: string;
  /** the previous version when this launch is the result of an update */
  justUpdatedFrom?: string;
}

export type UpdateState = "idle" | "downloading" | "verifying" | "installing" | "restarting" | "error";

/** GET /api/update/status and the answer of POST /api/update. */
export interface UpdateStatus {
  state: UpdateState;
  version?: string;
  error?: string;
  /** the binary was replaced but the server cannot restart itself (Windows) */
  restartRequired?: boolean;
  message?: string;
}

export type UpdateOutcome = { kind: "done" } | { kind: "restart-required"; message: string } | { kind: "error"; message: string };
