// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { absolutizeGitHubUrl, sanitizeHtml } from "./sanitize";

const parse = (html: string) => {
  const d = document.createElement("div");
  d.innerHTML = sanitizeHtml(html);
  return d;
};

describe("sanitizeHtml: XSS", () => {
  it("strips event handlers, javascript: links and scripts", () => {
    const out = sanitizeHtml(
      `<p>hi</p><img src="https://x/y.png" onerror="alert(1)"><a href="javascript:alert(1)">x</a><script>alert(2)</script><a href="JaVaScRiPt:alert(3)">y</a>`,
    );
    expect(out).not.toMatch(/onerror/i);
    expect(out).not.toMatch(/javascript:/i);
    expect(out).not.toMatch(/<script/i);
    expect(out).not.toContain("alert(2)");
    expect(out).toContain("<p>hi</p>");
    expect(out).toContain("<img");
  });
  it("drops styles, forms, iframes and inline style attributes", () => {
    const d = parse(`<style>*{display:none}</style><form action="/x"><input type="text" name="a"><button>go</button></form><iframe src="https://evil"></iframe><p style="position:fixed">t</p>`);
    expect(d.querySelector("style,form,iframe,button")).toBeNull();
    expect(d.querySelector("input")).toBeNull();
    expect(d.querySelector("p")?.hasAttribute("style")).toBe(false);
  });
  it("neutralises svg/math payloads", () => {
    const d = parse(`<svg onload="alert(1)"><script>alert(1)</script></svg><math><mi xlink:href="javascript:alert(1)">x</mi></math>`);
    expect(d.innerHTML).not.toMatch(/onload|javascript:|<script/i);
  });
});

describe("sanitizeHtml: allowed content and link handling", () => {
  it("forces every link to open in a new tab safely", () => {
    const a = parse(`<a href="https://example.com" target="_self" rel="opener">e</a>`).querySelector("a");
    expect(a?.getAttribute("target")).toBe("_blank");
    expect(a?.getAttribute("rel")).toBe("noopener noreferrer");
  });
  it("makes relative GitHub links absolute and removes in-page anchors", () => {
    const d = parse(`<a href="/acme/repo/pull/3">a</a><a href="#diff-1">b</a><a href="mailto:x@y.z">c</a>`);
    const [a, b, c] = Array.from(d.querySelectorAll("a"));
    expect(a?.getAttribute("href")).toBe("https://github.com/acme/repo/pull/3");
    expect(b?.hasAttribute("href")).toBe(false);
    expect(c?.getAttribute("href")).toBe("mailto:x@y.z");
  });
  it("keeps tables, code, details and images", () => {
    const d = parse(`<table><tr><td>1</td></tr></table><pre><code>x</code></pre><details><summary>s</summary>b</details><img src="/acme/repo/raw/a.png" alt="a">`);
    expect(d.querySelector("table td")).not.toBeNull();
    expect(d.querySelector("pre code")).not.toBeNull();
    expect(d.querySelector("details summary")).not.toBeNull();
    expect(d.querySelector("img")?.getAttribute("src")).toBe("https://github.com/acme/repo/raw/a.png");
  });
  it("keeps task-list checkboxes but always disabled", () => {
    const d = parse(`<input type="checkbox" checked onclick="x()"><input type="checkbox">`);
    const boxes = Array.from(d.querySelectorAll("input"));
    expect(boxes).toHaveLength(2);
    for (const b of boxes) {
      expect(b.disabled).toBe(true);
      expect(b.hasAttribute("onclick")).toBe(false);
    }
    expect(boxes[0]?.checked).toBe(true);
  });
  it("returns an empty string for empty input", () => {
    expect(sanitizeHtml("")).toBe("");
  });
});

describe("absolutizeGitHubUrl", () => {
  it("only rewrites scheme-less values", () => {
    expect(absolutizeGitHubUrl("/a/b")).toBe("https://github.com/a/b");
    expect(absolutizeGitHubUrl("a/b")).toBe("https://github.com/a/b");
    expect(absolutizeGitHubUrl("https://x.dev/p")).toBeNull();
    expect(absolutizeGitHubUrl("mailto:a@b.c")).toBeNull();
    expect(absolutizeGitHubUrl("")).toBeNull();
  });
});
