const esc = (s: string): string => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

/** The mock backend's stand-in for GitHub's markdown renderer: escapes, then paragraphs, line breaks and `inline code`. */
export function mockMarkdown(body: string): string {
  const text = body.trim();
  if (!text) return "";
  return text
    .split(/\n{2,}/)
    .map((p) => `<p>${esc(p).replace(/`([^`\n]+)`/g, "<code>$1</code>").replace(/\n/g, "<br>")}</p>`)
    .join("");
}
