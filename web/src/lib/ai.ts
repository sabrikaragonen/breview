import { readStorage, writeStorage } from "../hooks/storage";
import type { AIQuestion, AIRiskLevel, AISummary } from "../types/ai";
import { sanitizeHtml } from "./sanitize";

const CONSENT_KEY = "breview:ai-consent";
const PROVIDER_KEY = "breview:ai-provider";

/** Providers the user chose not to be asked about again. */
export function readConsent(): ReadonlySet<string> {
  try {
    const v: unknown = JSON.parse(readStorage(CONSENT_KEY) ?? "[]");
    return new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : []);
  } catch {
    return new Set();
  }
}

export function rememberConsent(provider: string): void {
  writeStorage(CONSENT_KEY, JSON.stringify([...readConsent(), provider]));
}

export const readPreferredProvider = (): string => readStorage(PROVIDER_KEY) ?? "";
export const writePreferredProvider = (id: string): void => writeStorage(PROVIDER_KEY, id);

/** The provider to use: the preferred one if it is installed, else the server's default, else the first installed. */
export function pickProvider(providers: readonly { id: string; available: boolean }[], preferred: string, serverDefault: string): string {
  const ok = (id: string) => providers.some((p) => p.id === id && p.available);
  if (preferred && ok(preferred)) return preferred;
  if (serverDefault && ok(serverDefault)) return serverDefault;
  return providers.find((p) => p.available)?.id ?? "";
}

/**
 * The id `dir` steps from `current` along the suggested review order (wrapping). Without a current position, forward
 * starts at the first and backward at the last. `valid` drops ids that are not in the review.
 */
export function stepOrder(order: readonly string[], current: string | null, dir: 1 | -1, valid?: (id: string) => boolean): string | null {
  const list = valid ? order.filter(valid) : [...order];
  if (!list.length) return null;
  const i = current === null ? -1 : list.indexOf(current);
  if (i === -1) return dir === 1 ? (list[0] ?? null) : (list[list.length - 1] ?? null);
  return list[(i + dir + list.length) % list.length] ?? null;
}

/** 1-based position of `current` in the order, 0 when it is not part of it. */
export function stepPosition(order: readonly string[], current: string | null): number {
  return current === null ? 0 : order.indexOf(current) + 1;
}

/** Text for the pull-request comment box when the reviewer takes up a question. Appended to what is already typed. */
export function questionDraft(q: AIQuestion, nodeName: string | undefined, existing: string): string {
  const text = nodeName ? `Re \`${nodeName}\`: ${q.text.trim()}` : q.text.trim();
  const base = existing.trim();
  return base ? `${base}\n\n${text}` : text;
}

const esc = (s: string): string => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

function inline(s: string): string {
  return esc(s)
    .replace(/`([^`\n]+)`/g, "<code>$1</code>")
    .replace(/\*\*([^*\n]+)\*\*/g, "<strong>$1</strong>");
}

/**
 * Model text to HTML: everything is escaped first, then paragraphs, bullet lists, fenced and inline code and bold are
 * recognised. The result still goes through `sanitizeHtml` (via MarkdownBody) before it reaches the page.
 */
export function renderModelText(text: string): string {
  const src = text.replace(/\r\n?/g, "\n").trim();
  if (!src) return "";
  const out: string[] = [];
  let para: string[] = [];
  let list: string[] = [];
  const flush = () => {
    if (para.length) out.push(`<p>${para.map(inline).join("<br>")}</p>`);
    if (list.length) out.push(`<ul>${list.map((l) => `<li>${inline(l)}</li>`).join("")}</ul>`);
    para = [];
    list = [];
  };
  const lines = src.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i] ?? "";
    if (line.trimStart().startsWith("```")) {
      flush();
      const code: string[] = [];
      for (i++; i < lines.length && !(lines[i] ?? "").trimStart().startsWith("```"); i++) code.push(lines[i] ?? "");
      out.push(`<pre><code>${esc(code.join("\n"))}</code></pre>`);
      continue;
    }
    const bullet = /^\s*[-*]\s+(.*)$/.exec(line);
    if (bullet) {
      if (para.length) flush();
      list.push(bullet[1] ?? "");
    } else if (line.trim() === "") flush();
    else {
      if (list.length) flush();
      para.push(line);
    }
  }
  flush();
  return out.join("");
}

/** The HTML to hand to MarkdownBody for a piece of model text. */
export const modelHtml = (text: string): string => sanitizeHtml(renderModelText(text));

export const RISK_LABEL: Record<Exclude<AIRiskLevel, "">, string> = { low: "Low risk", medium: "Medium risk", high: "High risk" };

/** "0:07", "1:23" */
export function formatElapsed(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** "12 s", "1 min 5 s" */
export function formatDuration(ms: number): string {
  const s = Math.round(ms / 1000);
  return s < 60 ? `${s} s` : `${Math.floor(s / 60)} min ${s % 60} s`;
}

/** True when the summary has structure to show (otherwise only `raw` is useful). */
export const isStructured = (s: AISummary): boolean => !s.raw || s.overview !== "" || s.risks.length > 0;
