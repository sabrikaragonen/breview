import { describe, expect, it } from "vitest";
import { buildUrl, parseRoute } from "./route";

describe("route", () => {
  it("parses", () => {
    expect(parseRoute("?repo=a/b&pr=12")).toEqual({ repo: "a/b", pr: 12 });
    expect(parseRoute("?repo=a%2Fb")).toEqual({ repo: "a/b", pr: null });
    expect(parseRoute("?pr=abc")).toEqual({ repo: "", pr: null });
    expect(parseRoute("")).toEqual({ repo: "", pr: null });
  });
  it("builds and keeps mock params", () => {
    expect(buildUrl({ repo: "a/b", pr: 3 }, "?mock=1")).toBe("/?mock=1&repo=a/b&pr=3");
    expect(buildUrl({ repo: "a/b", pr: null }, "?repo=x/y&pr=9&mockdelay=50")).toBe("/?mockdelay=50&repo=a/b");
    expect(buildUrl({ repo: "", pr: null }, "?pr=2")).toBe("/");
  });
  it("round trips", () => {
    const r = { repo: "acme/data-platform", pr: 77 };
    expect(parseRoute(new URL(buildUrl(r, ""), "http://x").search)).toEqual(r);
  });
});
