import { describe, expect, it } from "vitest";
import { relativeTime } from "./time";

const now = Date.parse("2026-03-10T12:00:00Z");
const ago = (s: number) => new Date(now - s * 1000).toISOString();

describe("relativeTime", () => {
  it("handles recent times", () => {
    expect(relativeTime(ago(5), now)).toBe("just now");
    expect(relativeTime(ago(5 * 60), now)).toBe("5m ago");
    expect(relativeTime(ago(3 * 3600 + 100), now)).toBe("3h ago");
  });
  it("handles days to years", () => {
    expect(relativeTime(ago(2 * 86400), now)).toBe("2d ago");
    expect(relativeTime(ago(15 * 86400), now)).toBe("2w ago");
    expect(relativeTime(ago(95 * 86400), now)).toBe("3mo ago");
    expect(relativeTime(ago(800 * 86400), now)).toBe("2y ago");
  });
  it("treats future timestamps as now and bad input as empty", () => {
    expect(relativeTime(new Date(now + 60000).toISOString(), now)).toBe("just now");
    expect(relativeTime("nope", now)).toBe("");
  });
});
