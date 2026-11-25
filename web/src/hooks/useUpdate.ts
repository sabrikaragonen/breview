import { useCallback, useEffect, useRef, useState } from "react";
import type { UpdateInfo, UpdateStatus } from "../types/update";
import { chipVisible, isBusy, parseSnooze, runUpdate, snoozeFor, type Snooze } from "../lib/update";
import { fetchServerVersion, fetchUpdateInfo, fetchUpdateStatus, mockUpdateKind, postUpdate } from "../lib/updateApi";
import { readStorage, writeStorage } from "./storage";

const SNOOZE_KEY = "breview:update-snooze";

export type UpdatePhase = "idle" | "applying" | "error" | "restart-required";

export interface UpdateController {
  info: UpdateInfo | null;
  visible: boolean;
  phase: UpdatePhase;
  status: UpdateStatus | null;
  /** failure or "restart required" message */
  message: string;
  apply: () => void;
  remindLater: () => void;
  /** go back from the error state */
  reset: () => void;
}

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/** The update notice: the last release check, "remind me later", and the one-click update flow. */
export function useUpdate(): UpdateController {
  const [info, setInfo] = useState<UpdateInfo | null>(null);
  const [snooze, setSnooze] = useState<Snooze | null>(() => parseSnooze(readStorage(SNOOZE_KEY)));
  const [phase, setPhase] = useState<UpdatePhase>("idle");
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  const [message, setMessage] = useState("");
  const alive = useRef(true);

  useEffect(() => {
    alive.current = true;
    void fetchUpdateInfo().then((i) => alive.current && setInfo(i));
    return () => {
      alive.current = false;
    };
  }, []);

  // fixtures for screenshots: ?mockupdate=downloading and ?mockupdate=error open in those states
  useEffect(() => {
    const kind = mockUpdateKind();
    if (kind === "downloading") {
      setPhase("applying");
      setStatus({ state: "downloading", version: "0.3.0" });
    } else if (kind === "error") {
      setPhase("error");
      setMessage("checksum mismatch for breview_0.3.0_darwin_arm64.tar.gz (expected 9f2c…, got 41ab…); refusing to install it");
    }
  }, []);

  const apply = useCallback(() => {
    if (!info) return;
    setPhase("applying");
    setStatus({ state: "downloading" });
    setMessage("");
    if (mockUpdateKind()) return; // the fixtures never talk to a backend
    void runUpdate({
      target: info.latest,
      post: postUpdate,
      status: fetchUpdateStatus,
      serverVersion: fetchServerVersion,
      sleep,
      now: Date.now,
      onStatus: (s) => alive.current && setStatus(s),
    }).then((out) => {
      if (!alive.current) return;
      if (out.kind === "done") return window.location.reload();
      setPhase(out.kind === "error" ? "error" : "restart-required");
      setMessage(out.message);
    });
  }, [info]);

  const remindLater = useCallback(() => {
    if (!info) return;
    const s = snoozeFor(info, Date.now());
    setSnooze(s);
    writeStorage(SNOOZE_KEY, JSON.stringify(s));
  }, [info]);

  const reset = useCallback(() => {
    setPhase("idle");
    setStatus(null);
    setMessage("");
  }, []);

  const busy = phase === "applying" || (status !== null && isBusy(status.state));
  return { info, visible: chipVisible(info, snooze, Date.now(), busy || phase !== "idle"), phase, status, message, apply, remindLater, reset };
}
