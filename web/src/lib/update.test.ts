import { describe, expect, it } from "vitest";
import type { UpdateInfo, UpdateStatus } from "../types/update";
import { chipVisible, describeProgress, isBusy, parseSnooze, REMIND_MS, runUpdate, safeLink, sameVersion, snoozeFor, tag, type UpdateDeps } from "./update";

const info: UpdateInfo = { current: "0.2.0", latest: "0.3.0", available: true, checkedAt: "2026-06-10T00:00:00Z" };
const NOW = 1_800_000_000_000;

describe("chip visibility", () => {
  it("shows only for an available update", () => {
    expect(chipVisible(null, null, NOW, false)).toBe(false);
    expect(chipVisible({ ...info, available: false }, null, NOW, false)).toBe(false);
    expect(chipVisible(info, null, NOW, false)).toBe(true);
  });

  it("'remind me later' hides it for 24 h, then it returns", () => {
    const s = snoozeFor(info, NOW);
    expect(s.until - NOW).toBe(REMIND_MS);
    expect(chipVisible(info, s, NOW + REMIND_MS - 1, false)).toBe(false);
    expect(chipVisible(info, s, NOW + REMIND_MS, false)).toBe(true);
  });

  it("a snooze applies to one release only", () => {
    const s = snoozeFor(info, NOW);
    expect(chipVisible({ ...info, latest: "0.3.1" }, s, NOW + 1000, false)).toBe(true);
  });

  it("a running update keeps the chip visible even when snoozed", () => {
    expect(chipVisible(info, snoozeFor(info, NOW), NOW + 1000, true)).toBe(true);
  });

  it("parses stored snoozes defensively", () => {
    expect(parseSnooze(null)).toBeNull();
    expect(parseSnooze("garbage")).toBeNull();
    expect(parseSnooze('{"version":"0.3.0"}')).toBeNull();
    expect(parseSnooze('{"version":"0.3.0","until":5}')).toEqual({ version: "0.3.0", until: 5 });
  });
});

describe("helpers", () => {
  it("formats and compares versions", () => {
    expect(tag("0.3.0")).toBe("v0.3.0");
    expect(tag("v0.3.0")).toBe("v0.3.0");
    expect(sameVersion("v0.3.0", "0.3.0")).toBe(true);
    expect(sameVersion("0.2.0", "0.3.0")).toBe(false);
    expect(sameVersion(undefined, "0.3.0")).toBe(false);
  });

  it("progress grows through the stages", () => {
    const p = (["downloading", "verifying", "installing", "restarting"] as const).map((s) => describeProgress(s).progress);
    expect([...p].sort((a, b) => a - b)).toEqual(p);
    expect(describeProgress("idle")).toEqual({ label: "", progress: 0 });
    expect(isBusy("installing")).toBe(true);
    expect(isBusy("error")).toBe(false);
  });

  it("only renders http(s) release links", () => {
    expect(safeLink("https://github.com/o/r/releases/tag/v1")).toBeDefined();
    expect(safeLink("javascript:alert(1)")).toBeUndefined();
    expect(safeLink(undefined)).toBeUndefined();
  });
});

function deps(over: Partial<UpdateDeps> & { statuses?: (UpdateStatus | Error)[]; versions?: (string | Error)[] }): UpdateDeps & { seen: UpdateStatus[]; slept: number } {
  const statuses = [...(over.statuses ?? [])];
  const versions = [...(over.versions ?? [])];
  let t = 0;
  const seen: UpdateStatus[] = [];
  const d = {
    target: "0.3.0",
    post: async () => ({ state: "downloading" }) as UpdateStatus,
    status: async () => {
      const s = statuses.shift();
      if (!s) throw new Error("no more statuses");
      if (s instanceof Error) throw s;
      return s;
    },
    serverVersion: async () => {
      const v = versions.shift();
      if (v === undefined) throw new Error("down");
      if (v instanceof Error) throw v;
      return v;
    },
    sleep: async (ms: number) => {
      t += ms;
      d.slept += ms;
    },
    now: () => t,
    onStatus: (s: UpdateStatus) => seen.push(s),
    seen,
    slept: 0,
    ...over,
  };
  return d as UpdateDeps & { seen: UpdateStatus[]; slept: number };
}

describe("runUpdate", () => {
  it("follows the stages, waits for the new version and finishes", async () => {
    const d = deps({ statuses: [{ state: "verifying" }, { state: "installing" }, { state: "restarting", version: "0.3.0" }], versions: [new Error("refused"), "0.2.0", "0.3.0"] });
    expect(await runUpdate(d)).toEqual({ kind: "done" });
    expect(d.seen.map((s) => s.state)).toEqual(["downloading", "verifying", "installing", "restarting"]);
  });

  it("treats a server that goes away after 'installing' as the restart", async () => {
    const d = deps({ statuses: [{ state: "installing" }, new Error("fetch failed")], versions: ["0.3.0"] });
    expect(await runUpdate(d)).toEqual({ kind: "done" });
    expect(d.seen.at(-1)?.state).toBe("restarting");
  });

  it("a server that goes away between two polls is the restart too (a fast download)", async () => {
    const d = deps({ statuses: [new Error("fetch failed")], versions: [new Error("refused"), "0.3.0"] });
    expect(await runUpdate(d)).toEqual({ kind: "done" });
  });

  it("a server that never comes back is reported", async () => {
    const out = await runUpdate(deps({ statuses: [new Error("fetch failed")], restartTimeoutMs: 2000 }));
    expect(out.kind).toBe("error");
  });

  it("reports a failed update with the server's message", async () => {
    const out = await runUpdate(deps({ statuses: [{ state: "verifying" }, { state: "error", error: "checksum mismatch" }] }));
    expect(out).toEqual({ kind: "error", message: "checksum mismatch" });
  });

  it("reports a rejected POST", async () => {
    const out = await runUpdate(deps({ post: async () => Promise.reject(new Error("an update is already in progress")) }));
    expect(out).toEqual({ kind: "error", message: "an update is already in progress" });
  });

  it("asks to restart by hand when the server cannot", async () => {
    const out = await runUpdate(deps({ post: async () => ({ state: "idle", restartRequired: true, message: "Updated to 0.3.0. Restart breview to finish." }) }));
    expect(out).toEqual({ kind: "restart-required", message: "Updated to 0.3.0. Restart breview to finish." });
  });

  it("gives up when the new server never reports the target version", async () => {
    const d = deps({ statuses: [{ state: "restarting" }], versions: Array(200).fill("0.2.0"), restartTimeoutMs: 3000 });
    const out = await runUpdate(d);
    expect(out.kind).toBe("error");
    expect(out.kind === "error" && out.message).toContain("did not come back");
  });
});

describe("update toast", () => {
  const base: UpdateInfo = { current: "0.3.1", latest: "0.3.1", available: false, checkedAt: "2026-06-10T00:00:00Z" };
  it("shows once, only when the server reports an update in this launch", async () => {
    const { shouldToast, toastKey } = await import("./update");
    expect(shouldToast(null, false)).toBe(false);
    expect(shouldToast(base, false)).toBe(false);
    expect(shouldToast({ ...base, justUpdatedFrom: "0.3.0" }, false)).toBe(true);
    expect(shouldToast({ ...base, justUpdatedFrom: "0.3.0" }, true)).toBe(false);
    expect(toastKey(base)).toContain("0.3.1");
  });
});
