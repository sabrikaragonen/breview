import type { PRRef } from "../types";

const SEG = "[A-Za-z0-9_.-]+";
const REPO_RE = new RegExp(`^(${SEG})/(${SEG})$`);
const SHORT_RE = new RegExp(`^(${SEG}/${SEG})#(\\d+)$`);
const URL_RE = new RegExp(`^(?:https?://)?(?:www\\.)?github\\.com/(${SEG}/${SEG})/(?:pull|pulls)/(\\d+)(?:[/?#].*)?$`, "i");
const REPO_URL_RE = new RegExp(`^(?:https?://)?(?:www\\.)?github\\.com/(${SEG}/${SEG}?)(?:\\.git)?(?:[/?#].*)?$`, "i");
const SSH_RE = new RegExp(`^git@github\\.com:(${SEG}/${SEG}?)(?:\\.git)?$`, "i");

/** Parses a full GitHub PR URL or `owner/repo#N`. */
export function parsePRRef(text: string): PRRef | null {
  const s = text.trim();
  const m = URL_RE.exec(s) ?? SHORT_RE.exec(s);
  if (!m) return null;
  const number = Number(m[2]);
  if (!Number.isSafeInteger(number) || number <= 0) return null;
  return { repo: m[1] as string, number };
}

/** Parses `owner/repo`, a GitHub repo URL (optionally `.git`) or an ssh remote. Returns `owner/repo`. */
export function parseRepo(text: string): string | null {
  const s = text.trim();
  if (REPO_RE.test(s)) return s.replace(/\.git$/i, "");
  const m = SSH_RE.exec(s) ?? REPO_URL_RE.exec(s);
  return m ? (m[1] as string) : null;
}
