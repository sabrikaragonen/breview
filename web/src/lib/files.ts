import type { AssetNode, FileDiff, Pipeline, Thread } from "../types";

/** Selection ids of file cards live in their own namespace so they can never equal an asset id. */
export const FILE_ID_PREFIX = "file::";
export const fileId = (path: string): string => `${FILE_ID_PREFIX}${path}`;
export const isFileId = (id: string): boolean => id.startsWith(FILE_ID_PREFIX);

/** Where a changed file that is not an asset is drawn. */
export type Placement =
  | { kind: "definition"; pipelineId: string }
  | { kind: "pipeline"; pipelineId: string }
  | { kind: "lane"; groupKey: string };

export interface ChangedFile {
  id: string;
  /** the path after the change (the new path of a rename) */
  path: string;
  file: FileDiff;
  placement: Placement;
}

export interface LaneGroup {
  /** "root" or "dir:<name>"; stable, used as the expansion key suffix */
  key: string;
  /** "(root)" or the top-level directory name */
  label: string;
  root: boolean;
  files: ChangedFile[];
}

export interface Classified {
  /** pipeline id -> its changed pipeline.yml */
  definitions: Map<string, ChangedFile>;
  /** pipeline id -> changed files inside the pipeline directory, sorted by path */
  inPipeline: Map<string, ChangedFile[]>;
  /** top-level-directory sub-groups of everything else, in lane order */
  lane: LaneGroup[];
  /** every changed file in stepping order: definitions and in-pipeline files per pipeline, then the lane */
  all: ChangedFile[];
  byId: Map<string, ChangedFile>;
}

/** "", "." and "./" all mean the repository root; otherwise no leading "./" and no trailing slash. */
export function pipelineDir(path: string): string {
  let p = path.trim().replace(/\\/g, "/");
  while (p.startsWith("./")) p = p.slice(2);
  p = p.replace(/\/+$/, "");
  return p === "." ? "" : p;
}

export const isInDir = (path: string, dir: string): boolean => dir === "" || path.startsWith(`${dir}/`);

/** The pipeline whose directory contains `path`: the longest matching directory wins, so nested pipelines resolve to the inner one. */
export function owningPipeline(path: string, pipelines: readonly Pipeline[]): Pipeline | null {
  let best: Pipeline | null = null;
  let bestLen = -1;
  for (const p of pipelines) {
    const dir = pipelineDir(p.path);
    if (!isInDir(path, dir)) continue;
    if (dir.length > bestLen) {
      best = p;
      bestLen = dir.length;
    }
  }
  return best;
}

export const ROOT_KEY = "root";
export const ROOT_LABEL = "(root)";

/** The lane sub-group of a path: its first directory, or the root bucket for a file at the top level. */
export function topLevelGroup(path: string): { key: string; label: string; root: boolean } {
  const i = path.indexOf("/");
  if (i <= 0) return { key: ROOT_KEY, label: ROOT_LABEL, root: true };
  const dir = path.slice(0, i);
  return { key: `dir:${dir}`, label: dir, root: false };
}

const byPath = (a: ChangedFile, b: ChangedFile) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0);

/** Sub-groups ordered by number of changes (most first), then by name; files by path. */
export function groupByTopDir(files: readonly ChangedFile[]): LaneGroup[] {
  const groups = new Map<string, LaneGroup>();
  for (const f of files) {
    const g = topLevelGroup(f.path);
    let lg = groups.get(g.key);
    if (!lg) {
      lg = { ...g, files: [] };
      groups.set(g.key, lg);
    }
    lg.files.push(f);
  }
  const out = [...groups.values()];
  for (const g of out) g.files.sort(byPath);
  return out.sort((a, b) => b.files.length - a.files.length || (a.label < b.label ? -1 : a.label > b.label ? 1 : 0));
}

/**
 * Sorts every changed file that is not part of an asset: a pipeline's own definition file, a file inside a pipeline directory,
 * or the rest. Renames are placed by their new path. A path listed twice keeps its first (definition, then pipeline order) entry.
 */
export function classifyFiles(pipelines: readonly Pipeline[], otherFiles: readonly FileDiff[]): Classified {
  const definitions = new Map<string, ChangedFile>();
  const inPipeline = new Map<string, ChangedFile[]>();
  const seen = new Set<string>();
  const laneFiles: ChangedFile[] = [];

  for (const p of pipelines) {
    const d = p.definitionFile;
    if (!d || seen.has(d.path)) continue;
    seen.add(d.path);
    definitions.set(p.id, { id: fileId(d.path), path: d.path, file: d, placement: { kind: "definition", pipelineId: p.id } });
  }
  for (const f of otherFiles) {
    if (seen.has(f.path)) continue;
    seen.add(f.path);
    const owner = owningPipeline(f.path, pipelines);
    if (owner) {
      const cf: ChangedFile = { id: fileId(f.path), path: f.path, file: f, placement: { kind: "pipeline", pipelineId: owner.id } };
      const list = inPipeline.get(owner.id);
      if (list) list.push(cf);
      else inPipeline.set(owner.id, [cf]);
    } else {
      laneFiles.push({ id: fileId(f.path), path: f.path, file: f, placement: { kind: "lane", groupKey: topLevelGroup(f.path).key } });
    }
  }
  for (const list of inPipeline.values()) list.sort(byPath);
  const lane = groupByTopDir(laneFiles);

  const all: ChangedFile[] = [];
  for (const p of pipelines) {
    const d = definitions.get(p.id);
    if (d) all.push(d);
    all.push(...(inPipeline.get(p.id) ?? []));
  }
  for (const g of lane) all.push(...g.files);
  return { definitions, inPipeline, lane, all, byId: new Map(all.map((f) => [f.id, f])) };
}

export const COLLAPSE_OVER = 12;
export const COLLAPSE_KEEP = 11;

/** A group of more than 12 cards shows its first 11 and a "+N more" card until expanded. */
export function collapseFiles<T>(items: readonly T[], expanded: boolean): { shown: T[]; hidden: number } {
  if (expanded || items.length <= COLLAPSE_OVER) return { shown: [...items], hidden: 0 };
  return { shown: items.slice(0, COLLAPSE_KEEP), hidden: items.length - COLLAPSE_KEEP };
}

export const laneKey = (groupKey: string): string => `lane:${groupKey}`;
export const pipeKey = (pipelineId: string): string => `pipe:${pipelineId}`;

/** Inline review threads per file card id (a thread on the old path of a rename counts too). Paths owned by an asset are left to it. */
export function threadsByFile(files: readonly ChangedFile[], nodes: readonly AssetNode[], threads: readonly Thread[]): Map<string, Thread[]> {
  const assetPaths = new Set<string>();
  for (const n of nodes) {
    if (n.path) assetPaths.add(n.path);
    for (const f of n.files) {
      assetPaths.add(f.path);
      if (f.oldPath) assetPaths.add(f.oldPath);
    }
  }
  const idx = new Map<string, string>();
  for (const f of files) {
    idx.set(f.path, f.id);
    if (f.file.oldPath && !idx.has(f.file.oldPath)) idx.set(f.file.oldPath, f.id);
  }
  const out = new Map<string, Thread[]>();
  for (const t of threads) {
    if (assetPaths.has(t.path)) continue;
    const id = idx.get(t.path);
    if (!id) continue;
    const list = out.get(id);
    if (list) list.push(t);
    else out.set(id, [t]);
  }
  return out;
}

/** Case-insensitive path search; matches on the file name rank first. */
export function searchFiles(files: readonly ChangedFile[], query: string, limit = 8): ChangedFile[] {
  const s = query.trim().toLowerCase();
  if (!s) return [];
  const base = (f: ChangedFile) => (f.path.split("/").pop() ?? f.path).toLowerCase();
  return files
    .filter((f) => f.path.toLowerCase().includes(s))
    .sort((a, b) => Number(base(b).startsWith(s)) - Number(base(a).startsWith(s)) || a.path.localeCompare(b.path))
    .slice(0, limit);
}

/** `old → new` for a rename, else the path. */
export const fileLabel = (f: FileDiff): string => (f.oldPath && f.oldPath !== f.path ? `${f.oldPath} → ${f.path}` : f.path);

export const baseName = (path: string): string => path.split("/").pop() || path;
export const parentDir = (path: string): string => {
  const i = path.lastIndexOf("/");
  return i < 0 ? "" : path.slice(0, i);
};

/** The PR's Files tab for one file: GitHub anchors a file as `#diff-<sha256 of its path>`. */
export async function githubFileUrl(prUrl: string, path: string): Promise<string | null> {
  const m = /^(https?:\/\/[^/]+\/[^/]+\/[^/]+\/pull\/\d+)/.exec(prUrl.trim());
  if (!m) return null;
  const base = `${m[1]}/files`;
  try {
    const buf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(path));
    const hex = Array.from(new Uint8Array(buf), (b) => b.toString(16).padStart(2, "0")).join("");
    return `${base}#diff-${hex}`;
  } catch {
    return base;
  }
}
