// @vitest-environment jsdom
import { html as diffHtml } from "diff2html";
import { describe, expect, it } from "vitest";
import { highlightToHtml } from "./highlight";
import { sanitizeDiffHtml } from "./sanitize";

const EVIL = `<img src=x onerror=alert(1)><script>alert(2)</script>`;
const PATCH = `diff --git a/${EVIL}.sql b/${EVIL}.sql\n--- a/${EVIL}.sql\n+++ b/${EVIL}.sql\n@@ -1,2 +1,2 @@ ${EVIL}\n SELECT 1\n-old ${EVIL}\n+new ${EVIL}\n`;
const parse = (html: string) => {
  const d = document.createElement("div");
  d.innerHTML = html;
  return d;
};

describe("untrusted text in injected HTML", () => {
  for (const outputFormat of ["line-by-line", "side-by-side"] as const) {
    it(`${outputFormat}: the diff stays inert and sanitising does not change it`, () => {
      const raw = diffHtml(PATCH, { drawFileList: false, outputFormat, matching: "lines", diffStyle: "word" });
      const safe = parse(sanitizeDiffHtml(raw));
      expect(safe.querySelector("img, script, [onerror]")).toBeNull();
      expect(safe.textContent).toBe(parse(raw).textContent);
      for (const sel of ["table", "tr", "td", ".d2h-code-line-ctn", ".d2h-code-linenumber, .d2h-code-side-linenumber", "ins", "del", "svg", "[id]", "[data-lang]"])
        expect(safe.querySelectorAll(sel).length, sel).toBe(parse(raw).querySelectorAll(sel).length);
    });
  }

  it("highlight.js escapes the file text, with and without a known language", () => {
    for (const lang of ["sql", "python", "yaml", "json", "markdown", "bash", "nope"]) {
      expect(parse(highlightToHtml(`x = "${EVIL}" -- ${EVIL}`, lang)).querySelector(":not(span)")).toBeNull();
    }
  });
});
