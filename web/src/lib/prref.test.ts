import { describe, expect, it } from "vitest";
import { parsePRRef, parseRepo } from "./prref";

describe("parsePRRef", () => {
  it("parses full URLs", () => {
    expect(parsePRRef("https://github.com/acme/data-platform/pull/1423")).toEqual({ repo: "acme/data-platform", number: 1423 });
    expect(parsePRRef(" https://github.com/acme/data-platform/pull/12/files?x=1#diff ")).toEqual({ repo: "acme/data-platform", number: 12 });
    expect(parsePRRef("github.com/a/b/pull/3")).toEqual({ repo: "a/b", number: 3 });
  });
  it("parses owner/repo#N", () => {
    expect(parsePRRef("acme/data.platform#7")).toEqual({ repo: "acme/data.platform", number: 7 });
  });
  it("rejects everything else", () => {
    for (const s of ["", "acme/repo", "#12", "12", "acme/repo#0", "acme/repo#x", "https://github.com/acme/repo/issues/4", "some text"]) {
      expect(parsePRRef(s)).toBeNull();
    }
  });
});

describe("parseRepo", () => {
  it("accepts owner/repo and URLs", () => {
    expect(parseRepo("acme/data")).toBe("acme/data");
    expect(parseRepo("https://github.com/acme/data")).toBe("acme/data");
    expect(parseRepo("https://github.com/acme/data.git")).toBe("acme/data");
    expect(parseRepo("https://github.com/acme/data/pulls")).toBe("acme/data");
    expect(parseRepo("git@github.com:acme/data.git")).toBe("acme/data");
  });
  it("rejects junk", () => {
    for (const s of ["", "acme", "a b/c", "acme/data/extra", "hello world"]) expect(parseRepo(s)).toBeNull();
  });
});
