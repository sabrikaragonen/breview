/**
 * A split asset diff (Query / Definition) carries the real line numbers of the whole-file diff, with the other section's
 * changes cut out.
 */

interface Entry {
  kind: " " | "-" | "+";
  text: string;
  old: number | null;
  new: number | null;
}

export function parsePatch(patch: string): Entry[] {
  const out: Entry[] = [];
  let oldN = 0;
  let newN = 0;
  let inHunk = false;
  for (const line of patch.split("\n")) {
    const h = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
    if (h) {
      oldN = Number(h[1]);
      newN = Number(h[2]);
      inHunk = true;
      continue;
    }
    if (!inHunk || line === "") continue;
    const k = line[0];
    if (k === " ") out.push({ kind: " ", text: line.slice(1), old: oldN++, new: newN++ });
    else if (k === "-") out.push({ kind: "-", text: line.slice(1), old: oldN++, new: null });
    else if (k === "+") out.push({ kind: "+", text: line.slice(1), old: null, new: newN++ });
  }
  return out;
}

export interface RealLine {
  old: number;
  /** null: the line is a deletion made by the other section, shown as context here */
  new: number | null;
}

export interface LineMap {
  /** section "new" number of an added line -> real number; null when it cannot be told apart from another identical added line */
  added: Map<number, number | null>;
  /** context lines, by the section's old number and by its new number */
  contextByOld: Map<number, RealLine>;
  contextByNew: Map<number, RealLine>;
}

/**
 * Line numbers for the rows of `section`. The backend emits section patches with the real old and new numbers of the
 * whole-file diff, so this is the identity; it stays as the single place that knows that.
 */
export function buildLineMap(_full: string, section: string): LineMap | null {
  const map: LineMap = { added: new Map(), contextByOld: new Map(), contextByNew: new Map() };
  for (const e of parsePatch(section)) {
    if (e.kind === "+" && e.new !== null) map.added.set(e.new, e.new);
    else if (e.kind === " " && e.old !== null && e.new !== null) {
      const real: RealLine = { old: e.old, new: e.new };
      map.contextByOld.set(e.old, real);
      map.contextByNew.set(e.new, real);
    }
  }
  return map;
}
