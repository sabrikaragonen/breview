import { describe, expect, it } from "vitest";
import { decideLanding } from "./defaultView";

const ready = (count: number) => ({ phase: "ready", count }) as const;

describe("decideLanding", () => {
  it("waits while review-requested is loading", () => {
    expect(decideLanding({ phase: "loading" }, "a/b", false)).toBeNull();
    expect(decideLanding({ phase: "idle" }, "", false)).toBeNull();
  });
  it("prefers review requested when it has PRs", () => {
    expect(decideLanding(ready(3), "a/b", false)).toEqual({ kind: "view", view: "review-requested" });
  });
  it("falls back to the default repo, then to all open PRs, when nothing is requested", () => {
    expect(decideLanding(ready(0), "a/b", false)).toEqual({ kind: "repo", repo: "a/b" });
    expect(decideLanding(ready(0), "", false)).toEqual({ kind: "view", view: "all" });
  });
  it("gives up on an error or a timeout", () => {
    expect(decideLanding({ phase: "error" }, "a/b", false)).toEqual({ kind: "repo", repo: "a/b" });
    expect(decideLanding({ phase: "loading" }, "a/b", true)).toEqual({ kind: "repo", repo: "a/b" });
    expect(decideLanding({ phase: "loading" }, "", true)).toEqual({ kind: "none" });
    expect(decideLanding({ phase: "error" }, "", false)).toEqual({ kind: "none" });
  });
});
