import { readStorage, writeStorage } from "../hooks/storage";

export interface ReviewProgress {
  reviewed: number;
  total: number;
}

const key = (repo: string, number: number) => `breview:progress:${repo}#${number}`;

export function writeProgress(repo: string, number: number, p: ReviewProgress): void {
  writeStorage(key(repo, number), JSON.stringify(p));
}

export function readProgress(repo: string, number: number): ReviewProgress | null {
  const raw = readStorage(key(repo, number));
  if (!raw) return null;
  try {
    const p: unknown = JSON.parse(raw);
    if (p && typeof p === "object" && "reviewed" in p && "total" in p && typeof p.reviewed === "number" && typeof p.total === "number") {
      return { reviewed: p.reviewed, total: p.total };
    }
  } catch {
    /* ignore corrupt data */
  }
  return null;
}
