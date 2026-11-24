import hljs from "highlight.js/lib/core";
import sql from "highlight.js/lib/languages/sql";
import python from "highlight.js/lib/languages/python";
import yaml from "highlight.js/lib/languages/yaml";
import json from "highlight.js/lib/languages/json";
import markdown from "highlight.js/lib/languages/markdown";
import bash from "highlight.js/lib/languages/bash";

hljs.registerLanguage("sql", sql);
hljs.registerLanguage("python", python);
hljs.registerLanguage("yaml", yaml);
hljs.registerLanguage("json", json);
hljs.registerLanguage("markdown", markdown);
hljs.registerLanguage("bash", bash);

export function highlightToHtml(code: string, lang: string): string {
  if (!hljs.getLanguage(lang)) return escapeHtml(code);
  return hljs.highlight(code, { language: lang, ignoreIllegals: true }).value;
}

export function escapeHtml(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

/**
 * Syntax-highlights the code lines of a diff2html rendering in place.
 * Lines with intra-line ins/del markup are highlighted per text node so the markup survives.
 */
export function highlightDiffDom(root: HTMLElement, lang: string): void {
  if (!hljs.getLanguage(lang)) return;
  const lines = root.querySelectorAll<HTMLElement>(".d2h-code-line-ctn");
  lines.forEach((ctn) => {
    if (ctn.dataset.hl === "1") return;
    ctn.dataset.hl = "1";
    if (ctn.children.length === 0) {
      const text = ctn.textContent ?? "";
      if (text) ctn.innerHTML = highlightToHtml(text, lang);
      return;
    }
    const walker = document.createTreeWalker(ctn, NodeFilter.SHOW_TEXT);
    const texts: Text[] = [];
    for (let n = walker.nextNode(); n; n = walker.nextNode()) texts.push(n as Text);
    for (const t of texts) {
      if (!t.data) continue;
      const span = document.createElement("span");
      span.innerHTML = highlightToHtml(t.data, lang);
      t.replaceWith(span);
    }
  });
}
