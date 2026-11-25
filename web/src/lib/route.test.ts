import { describe, expect, it } from "vitest";
import { browseRoute, buildUrl, parseRoute } from "./route";

describe("route", () => {
  it("parses", () => {
    expect(parseRoute("?repo=a/b&pr=12")).toEqual({ repo: "a/b", pr: 12, view: null });
    expect(parseRoute("?repo=a%2Fb")).toEqual({ repo: "a/b", pr: null, view: null });
    expect(parseRoute("?pr=abc")).toEqual({ repo: "", pr: null, view: null });
    expect(parseRoute("")).toEqual({ repo: "", pr: null, view: null });
  });
  it("parses views and ignores unknown ones", () => {
    expect(parseRoute("?view=review-requested")).toEqual({ repo: "", pr: null, view: "review-requested" });
    expect(parseRoute("?view=nope")).toEqual({ repo: "", pr: null, view: null });
    expect(parseRoute("?repo=a/b&pr=4&view=all")).toEqual({ repo: "a/b", pr: 4, view: "all" });
  });
  it("builds and keeps mock params", () => {
    expect(buildUrl({ repo: "a/b", pr: 3, view: null }, "?mock=1")).toBe("/?mock=1&repo=a/b&pr=3");
    expect(buildUrl({ repo: "a/b", pr: null, view: null }, "?repo=x/y&pr=9&mockdelay=50")).toBe("/?mockdelay=50&repo=a/b");
    expect(buildUrl({ repo: "", pr: null, view: null }, "?pr=2")).toBe("/");
    expect(buildUrl({ repo: "", pr: null, view: "authored" }, "?mock=manyrepos&mockrepos=error")).toBe("/?mock=manyrepos&mockrepos=error&view=authored");
  });
  it("keeps the origin view on a review but not on a repo page", () => {
    expect(buildUrl({ repo: "a/b", pr: 3, view: "involved" }, "")).toBe("/?repo=a/b&pr=3&view=involved");
    expect(buildUrl({ repo: "a/b", pr: null, view: "involved" }, "")).toBe("/?repo=a/b");
  });
  it("round trips", () => {
    const r = { repo: "acme/data-platform", pr: 77, view: "all" as const };
    expect(parseRoute(new URL(buildUrl(r, ""), "http://x").search)).toEqual(r);
  });
  it("goes back to the view it came from, else the repo", () => {
    expect(browseRoute("all", "a/b")).toEqual({ repo: "", pr: null, view: "all" });
    expect(browseRoute(null, "a/b")).toEqual({ repo: "a/b", pr: null, view: null });
  });
});
