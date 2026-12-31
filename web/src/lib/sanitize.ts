import DOMPurify from "dompurify";

const GITHUB = "https://github.com";

/** Resolves a relative link against github.com. Absolute URLs, `mailto:` and fragments-only values are returned untouched (`null` = leave as is). */
export function absolutizeGitHubUrl(value: string): string | null {
  const v = value.trim();
  if (!v || /^[a-z][a-z0-9+.-]*:/i.test(v)) return null; // already has a scheme
  try {
    return new URL(v, `${GITHUB}/`).toString();
  } catch {
    return null;
  }
}

let configured = false;
function configure(): void {
  if (configured) return;
  configured = true;
  DOMPurify.addHook("afterSanitizeAttributes", (node) => {
    if (!(node instanceof Element)) return;
    const tag = node.tagName.toLowerCase();
    if (tag === "a") {
      const href = node.getAttribute("href");
      if (href !== null) {
        if (href.trim().startsWith("#")) node.removeAttribute("href"); // in-page anchors would navigate this app
        else {
          const abs = absolutizeGitHubUrl(href);
          if (abs) node.setAttribute("href", abs);
        }
      }
      node.setAttribute("target", "_blank");
      node.setAttribute("rel", "noopener noreferrer");
    } else if (tag === "img") {
      const src = node.getAttribute("src");
      const abs = src ? absolutizeGitHubUrl(src) : null;
      if (abs) node.setAttribute("src", abs);
      node.setAttribute("loading", "lazy");
      node.setAttribute("referrerpolicy", "no-referrer");
    } else if (tag === "input") {
      // only GitHub's task-list checkboxes survive, and they are never interactive
      if (node.getAttribute("type")?.toLowerCase() !== "checkbox") {
        node.remove();
        return;
      }
      for (const a of Array.from(node.attributes)) if (!["type", "checked", "class"].includes(a.name)) node.removeAttribute(a.name);
      node.setAttribute("disabled", "");
    }
  });
}

/**
 * diff2html escapes the file names and lines it is given; this is the second lock, because the diff is untrusted and
 * hosted mode keeps a token in localStorage. Its own markup (tables, classes, ids, data attributes, icons) survives.
 */
export function sanitizeDiffHtml(html: string): string {
  if (!html) return "";
  configure();
  return DOMPurify.sanitize(html);
}

/**
 * Makes GitHub-rendered HTML safe to inject: no scripts, styles, forms, frames or event handlers; links open in a
 * new tab with `noopener noreferrer`; relative GitHub links become absolute. Task-list checkboxes stay, disabled.
 */
export function sanitizeHtml(html: string): string {
  if (!html) return "";
  configure();
  return DOMPurify.sanitize(html, {
    FORBID_TAGS: ["script", "style", "form", "iframe", "frame", "frameset", "object", "embed", "link", "meta", "base", "button", "textarea", "select", "option", "svg", "math"],
    FORBID_ATTR: ["style", "srcset", "formaction", "action"],
    ALLOW_DATA_ATTR: false,
    USE_PROFILES: { html: true },
  });
}
