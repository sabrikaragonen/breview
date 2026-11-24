import type { LineMap } from "./sectionLines";

/**
 * Reads what a row of a diff2html rendering stands for. diff2html output is an HTML string, so the UI works on the DOM
 * it produced (event delegation) and these pure functions turn a row into GitHub's `line` + `side` vocabulary.
 */

export type DiffSide = "LEFT" | "RIGHT";

export interface RowInfo {
  kind: "ins" | "del" | "ctx";
  oldLine: number | null;
  newLine: number | null;
  /** which column of the layout the row is in: `unified` shows both numbers, side-by-side has a left (old) and a right (new) table */
  column: "unified" | "left" | "right";
}

export interface CommentTarget {
  line: number;
  side: DiffSide;
}

export const NUMBER_CELL = "td.d2h-code-linenumber, td.d2h-code-side-linenumber";

const toLine = (el: Element | null | undefined): number | null => {
  const n = Number.parseInt(el?.textContent?.trim() ?? "", 10);
  return Number.isFinite(n) && n > 0 ? n : null;
};

/**
 * `null` for hunk headers, empty placeholders and anything else without a line number. With `map` (a section of a split
 * asset diff) the numbers are translated to the real file's; a row the map cannot place is `null` too.
 */
export function rowInfo(tr: Element, map?: LineMap | null): RowInfo | null {
  const raw = rawRowInfo(tr);
  if (!raw || !map) return raw;
  if (raw.kind === "del") return raw;
  if (raw.kind === "ins") {
    const real = raw.newLine === null ? null : map.added.get(raw.newLine);
    return real == null ? null : { ...raw, newLine: real };
  }
  const real = raw.column === "right" ? (raw.newLine === null ? undefined : map.contextByNew.get(raw.newLine)) : raw.oldLine === null ? undefined : map.contextByOld.get(raw.oldLine);
  if (!real) return null;
  return { ...raw, oldLine: raw.column === "right" ? real.old : raw.oldLine, newLine: raw.column === "left" ? null : real.new };
}

function rawRowInfo(tr: Element): RowInfo | null {
  const cell = Array.from(tr.children).find((c) => c.matches(NUMBER_CELL));
  if (!cell || cell.classList.contains("d2h-info") || cell.classList.contains("d2h-emptyplaceholder")) return null;
  const kind = cell.classList.contains("d2h-del") ? "del" : cell.classList.contains("d2h-ins") ? "ins" : "ctx";
  if (cell.classList.contains("d2h-code-linenumber")) {
    const oldLine = toLine(cell.querySelector(".line-num1"));
    const newLine = toLine(cell.querySelector(".line-num2"));
    if (oldLine === null && newLine === null) return null;
    return { kind, oldLine, newLine, column: "unified" };
  }
  const n = toLine(cell);
  if (n === null) return null;
  const table = tr.closest(".d2h-file-side-diff");
  const left = table !== null && table.parentElement?.firstElementChild === table;
  return left ? { kind, oldLine: n, newLine: null, column: "left" } : { kind, oldLine: null, newLine: n, column: "right" };
}

/**
 * Where a new comment on this row goes: deleted lines are LEFT with the old number; added and context lines are RIGHT with
 * the new number. In side-by-side a context line is commentable only in the right table (the left copy would be a duplicate).
 */
export function commentTarget(tr: Element, map?: LineMap | null): CommentTarget | null {
  const info = rowInfo(tr, map);
  if (!info) return null;
  if (info.kind === "del") return info.oldLine === null ? null : { line: info.oldLine, side: "LEFT" };
  if (info.column === "left") return null;
  // a line the other section of a split diff deleted looks like context here but only exists on the old side
  if (info.newLine === null) return info.oldLine === null ? null : { line: info.oldLine, side: "LEFT" };
  return { line: info.newLine, side: "RIGHT" };
}

/** Does an existing thread on `line`/`side` belong on this row? A LEFT thread may sit on a context row (it has an old number too). */
export function rowHasThread(info: RowInfo, t: { line: number | null; side: DiffSide }): boolean {
  if (t.line === null) return false;
  return t.side === "LEFT" ? info.oldLine === t.line : info.newLine === t.line;
}

/** The rows of one diff table that carry a line, in order. */
export function lineRows(root: ParentNode, map?: LineMap | null): HTMLTableRowElement[] {
  return Array.from(root.querySelectorAll<HTMLTableRowElement>("tr")).filter((tr) => !tr.classList.contains("cmt-row") && rowInfo(tr, map) !== null);
}
