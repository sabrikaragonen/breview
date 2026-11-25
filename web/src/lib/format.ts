import type { Status } from "../types";

export function middleTruncate(s: string, max = 30): string {
  if (s.length <= max) return s;
  const keep = max - 1;
  const tail = Math.ceil(keep * 0.45);
  const head = keep - tail;
  return `${s.slice(0, head)}…${s.slice(s.length - tail)}`;
}

export function formatValue(v: unknown): string {
  if (v === null || v === undefined || v === "") return "∅";
  if (typeof v === "string") return v;
  if (typeof v === "number" || typeof v === "boolean") return String(v);
  return JSON.stringify(v);
}

export const STATUS_LABEL: Record<Status | "impacted" | "external" | "rendered", string> = {
  added: "Added",
  removed: "Removed",
  modified: "Modified",
  unchanged: "Unchanged",
  impacted: "Impacted",
  rendered: "Rendered changed",
  external: "External",
};

export const STATUS_ICON: Record<Status | "impacted" | "external" | "rendered", string> = {
  added: "+",
  removed: "−",
  modified: "~",
  unchanged: "",
  impacted: "↓",
  rendered: "ƒ",
  external: "↗",
};

export function languageFor(path: string): string {
  const ext = path.split(".").pop()?.toLowerCase() ?? "";
  switch (ext) {
    case "sql": return "sql";
    case "py": return "python";
    case "yml":
    case "yaml": return "yaml";
    case "json": return "json";
    case "md": return "markdown";
    case "sh": return "bash";
    default: return "plaintext";
  }
}
