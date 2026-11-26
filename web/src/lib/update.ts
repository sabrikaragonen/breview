import type { UpdateInfo, UpdateOutcome, UpdateState, UpdateStatus } from "../types/update";

export const REMIND_MS = 24 * 60 * 60 * 1000;
export const MANUAL_COMMAND = "breview update";

/** "v0.3.0" for "0.3.0" and "v0.3.0" alike. */
export const tag = (v: string): string => `v${v.replace(/^v/, "")}`;
export const sameVersion = (a: string | undefined, b: string): boolean => !!a && a.replace(/^v/, "") === b.replace(/^v/, "");

/** "Remind me later" is remembered per release: a newer release shows the chip again. */
export interface Snooze {
  version: string;
  until: number;
}

export function parseSnooze(raw: string | null): Snooze | null {
  if (!raw) return null;
  try {
    const v: unknown = JSON.parse(raw);
    if (v && typeof v === "object" && "version" in v && "until" in v && typeof v.version === "string" && typeof v.until === "number") return { version: v.version, until: v.until };
  } catch {
    /* corrupt value */
  }
  return null;
}

export const snoozeFor = (info: UpdateInfo, now: number): Snooze => ({ version: info.latest, until: now + REMIND_MS });

/** Whether the "Update available" chip is shown. A running update always shows it. */
export function chipVisible(info: UpdateInfo | null, snooze: Snooze | null, now: number, busy: boolean): boolean {
  if (!info || !info.available) return false;
  if (busy) return true;
  return !(snooze && snooze.version === info.latest && now < snooze.until);
}

const STEPS: Partial<Record<UpdateState, { label: string; progress: number }>> = {
  downloading: { label: "Downloading", progress: 0.2 },
  verifying: { label: "Verifying checksum", progress: 0.5 },
  installing: { label: "Installing", progress: 0.75 },
  restarting: { label: "Restarting", progress: 0.9 },
};

/** The progress label and bar fraction (0..1) of an in-flight update. */
export function describeProgress(state: UpdateState): { label: string; progress: number } {
  return STEPS[state] ?? { label: "", progress: 0 };
}

export const isBusy = (state: UpdateState): boolean => state in STEPS;

export interface UpdateDeps {
  target: string;
  post: () => Promise<UpdateStatus>;
  status: () => Promise<UpdateStatus>;
  /** the version the server reports now; rejects while it is down */
  serverVersion: () => Promise<string | undefined>;
  sleep: (ms: number) => Promise<void>;
  now: () => number;
  onStatus: (s: UpdateStatus) => void;
  pollMs?: number;
  /** how long to wait for the restarted server */
  restartTimeoutMs?: number;
}

/**
 * Starts the update and follows it: status polling while the binary is
 * downloaded and installed, then polling the version until the restarted
 * server reports the target. A server that stops answering mid-update is the
 * restart in progress, not a failure.
 */
export async function runUpdate(d: UpdateDeps): Promise<UpdateOutcome> {
  const pollMs = d.pollMs ?? 500;
  const timeout = d.restartTimeoutMs ?? 60_000;
  let st: UpdateStatus;
  try {
    st = await d.post();
  } catch (e) {
    return { kind: "error", message: errMessage(e) };
  }
  d.onStatus(st);
  for (;;) {
    if (st.state === "error") return { kind: "error", message: st.error || "The update failed." };
    if (st.restartRequired) return { kind: "restart-required", message: st.message || "Restart breview to finish the update." };
    if (st.state === "restarting") break;
    await d.sleep(pollMs);
    try {
      st = await d.status();
      d.onStatus(st);
    } catch {
      // The server only stops answering once it is installed and re-executing (the
      // download can finish between two polls): this is the restart, not a failure.
      // If it never comes back, the wait below reports it.
      d.onStatus({ state: "restarting" });
      break;
    }
    if (st.state === "idle" && !st.restartRequired) {
      // a fresh process (restart already happened between two polls)
      break;
    }
  }
  const deadline = d.now() + timeout;
  while (d.now() < deadline) {
    try {
      if (sameVersion(await d.serverVersion(), d.target)) return { kind: "done" };
    } catch {
      /* still down */
    }
    await d.sleep(pollMs);
  }
  return { kind: "error", message: "breview did not come back after the update. Start it again with `breview`." };
}

const errMessage = (e: unknown): string => (e instanceof Error ? e.message : String(e));

/** Only http(s) release links are rendered as links. */
export const safeLink = (u: string | undefined): string | undefined => (u && /^https?:\/\//i.test(u) ? u : undefined);

/** Key under which the "Updated to vX" toast was already shown in this browser session. */
export const toastKey = (info: UpdateInfo): string => `breview:updated-toast:${info.current}`;

/** The one-time toast after an update: only when the server says this launch was an update. */
export const shouldToast = (info: UpdateInfo | null, seen: boolean): boolean => !!info && !!info.justUpdatedFrom && !seen;
