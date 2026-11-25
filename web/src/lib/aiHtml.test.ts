// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { modelHtml } from "./ai";

describe("modelHtml", () => {
  it("is sanitised even though the text was escaped already", () => {
    const html = modelHtml("[x](javascript:alert(1)) <b onclick=1>hi</b> `ok`");
    const d = document.createElement("div");
    d.innerHTML = html;
    expect(d.querySelector("b, a, script")).toBeNull();
    expect(d.querySelector("[onclick]")).toBeNull();
    expect(d.textContent).toContain("<b onclick=1>hi</b>"); // shown as text, not interpreted
    expect(d.querySelector("code")?.textContent).toBe("ok");
  });
  it("is empty for empty text", () => {
    expect(modelHtml("  ")).toBe("");
  });
});
