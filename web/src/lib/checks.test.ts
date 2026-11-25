import { describe, expect, it } from "vitest";
import type { Check, Checks } from "../types/validation";
import { checkState, countChecks, formatDuration, groupChecks, mergeableLabel, pillFor, reviewDecisionLabel, shouldPoll } from "./checks";

const check = (o: Partial<Check>): Check => ({ name: "c", status: "completed", conclusion: "success", url: "", startedAt: "", completedAt: "", ...o });
const done = (conclusion: string, o: Partial<Check> = {}): Check => check({ conclusion, ...o });
const running = (o: Partial<Check> = {}): Check => check({ status: "in_progress", conclusion: "", ...o });

describe("checkState", () => {
  it("maps statuses and conclusions", () => {
    expect(checkState(done("success"))).toBe("success");
    expect(checkState(done("skipped"))).toBe("skipped");
    expect(checkState(done("neutral"))).toBe("skipped");
    for (const c of ["failure", "cancelled", "timed_out", "action_required", "startup_failure"]) expect(checkState(done(c))).toBe("failure");
    expect(checkState(running())).toBe("pending");
    expect(checkState(check({ status: "queued", conclusion: "" }))).toBe("pending");
    expect(checkState(check({ status: "pending", conclusion: "" }))).toBe("pending");
  });
});

describe("pillFor", () => {
  const mk = (overall: Checks["overall"], checks: Check[]): Checks => ({ overall, checks });
  it("shows the number that matters for each overall state", () => {
    expect(pillFor(mk("failure", [done("failure"), done("cancelled"), done("success")]))).toEqual({ tone: "failure", symbol: "✗", label: "2 failing" });
    expect(pillFor(mk("pending", [running(), running(), done("success")]))).toEqual({ tone: "pending", symbol: "●", label: "2 running" });
    expect(pillFor(mk("success", [done("success"), done("success"), done("skipped")]))).toEqual({ tone: "success", symbol: "✓", label: "2 passed" });
    expect(pillFor(mk("neutral", [done("skipped")]))).toEqual({ tone: "neutral", symbol: "–", label: "1 skipped" });
    expect(pillFor(mk("none", [])).tone).toBe("none");
  });
  it("counts every state", () => {
    expect(countChecks([done("failure"), running(), done("success"), done("skipped"), done("timed_out")])).toEqual({ failed: 2, pending: 1, passed: 1, skipped: 1 });
  });
});

describe("groupChecks", () => {
  const checks = [
    done("success", { name: "lint", workflow: "CI" }),
    done("failure", { name: "test", workflow: "CI" }),
    done("success", { name: "docs", workflow: "Docs" }),
    running({ name: "deploy", workflow: "Release" }),
    done("success", { name: "legacy" }),
    done("skipped", { name: "build", workflow: "CI" }),
  ];
  const groups = groupChecks(checks);
  it("orders groups: failing, running, then the rest, with Other last", () => {
    expect(groups.map((g) => g.workflow)).toEqual(["CI", "Release", "Docs", "Other"]);
    expect(groups.map((g) => g.state)).toEqual(["failure", "pending", "success", "success"]);
  });
  it("orders checks inside a group: failing, running, skipped, passing", () => {
    expect(groups[0]?.checks.map((c) => c.name)).toEqual(["test", "build", "lint"]);
  });
  it("puts checks without a workflow under Other", () => expect(groups.at(-1)?.checks.map((c) => c.name)).toEqual(["legacy"]));
});

describe("polling", () => {
  it("polls only while pending and visible", () => {
    expect(shouldPoll("pending", true)).toBe(true);
    expect(shouldPoll("pending", false)).toBe(false);
    for (const o of ["success", "failure", "neutral", "none"] as const) expect(shouldPoll(o, true)).toBe(false);
  });
});

describe("formatDuration", () => {
  const t = (s: string) => Date.parse(s);
  it("formats seconds, minutes and hours", () => {
    expect(formatDuration({ startedAt: "2026-01-01T00:00:00Z", completedAt: "2026-01-01T00:00:45Z" }, 0)).toBe("45s");
    expect(formatDuration({ startedAt: "2026-01-01T00:00:00Z", completedAt: "2026-01-01T00:01:12Z" }, 0)).toBe("1m 12s");
    expect(formatDuration({ startedAt: "2026-01-01T00:00:00Z", completedAt: "2026-01-01T01:05:00Z" }, 0)).toBe("1h 05m");
  });
  it("counts a running check up to now and ignores one that has not started", () => {
    expect(formatDuration({ startedAt: "2026-01-01T00:00:00Z", completedAt: "" }, t("2026-01-01T00:02:00Z"))).toBe("2m 00s");
    expect(formatDuration({ startedAt: "", completedAt: "" }, 5)).toBe("");
  });
});

describe("labels", () => {
  it("translates GitHub enums and passes unknown decisions through", () => {
    expect(reviewDecisionLabel("CHANGES_REQUESTED")).toBe("Changes requested");
    expect(reviewDecisionLabel("SOMETHING_NEW")).toBe("SOMETHING_NEW");
    expect(reviewDecisionLabel(undefined)).toBeNull();
    expect(mergeableLabel("CONFLICTING")).toBe("Has conflicts");
    expect(mergeableLabel("UNKNOWN")).toBeNull();
  });
});
