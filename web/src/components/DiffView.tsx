import { useEffect, useLayoutEffect, useMemo, useRef, useState, type MouseEvent } from "react";
import { createPortal } from "react-dom";
import { html as diffHtml } from "diff2html";
import "diff2html/bundles/css/diff2html.min.css";
import type { DiffSection, FileDiff, Thread } from "../types";
import type { PendingItem } from "../lib/pendingReview";
import { languageFor } from "../lib/format";
import { highlightDiffDom } from "../lib/highlight";
import { sanitizeDiffHtml } from "../lib/sanitize";
import { useStoredState } from "../hooks/storage";
import { commentTarget, lineRows, rowHasThread, rowInfo, type CommentTarget } from "../lib/diffRows";
import { buildLineMap, type LineMap } from "../lib/sectionLines";
import { draftKey } from "../lib/drafts";
import { useCommenting } from "./CommentingContext";
import { Composer } from "./Composer";
import { PendingCard } from "./PendingCard";
import { usePendingReview } from "./PendingReviewContext";

export type DiffFormat = "line-by-line" | "side-by-side";
const isFormat = (v: unknown): v is DiffFormat => v === "line-by-line" || v === "side-by-side";

export function useDiffFormat(): [DiffFormat, (f: DiffFormat) => void] {
  return useStoredState<DiffFormat>("breview:diff-format", "line-by-line", isFormat);
}

export function FormatToggle({ format, onChange }: { format: DiffFormat; onChange: (f: DiffFormat) => void }) {
  return (
    <div className="segmented small" role="radiogroup" aria-label="Diff layout">
      <button type="button" role="radio" aria-checked={format === "line-by-line"} className={format === "line-by-line" ? "on" : ""} onClick={() => onChange("line-by-line")}>
        Unified
      </button>
      <button type="button" role="radio" aria-checked={format === "side-by-side"} className={format === "side-by-side" ? "on" : ""} onClick={() => onChange("side-by-side")}>
        Side by side
      </button>
    </div>
  );
}

export function useSplitSections(): [boolean, (v: boolean) => void] {
  return useStoredState<boolean>("breview:diff-split-definition", true, (v): v is boolean => typeof v === "boolean");
}

export function SplitToggle({ split, onChange }: { split: boolean; onChange: (v: boolean) => void }) {
  return (
    <div className="segmented small" role="radiogroup" aria-label="Diff scope">
      <button type="button" role="radio" aria-checked={split} className={split ? "on" : ""} onClick={() => onChange(true)} title="Show the query and the YAML definition separately">
        Split definition
      </button>
      <button type="button" role="radio" aria-checked={!split} className={!split ? "on" : ""} onClick={() => onChange(false)} title="Show the whole file as one diff">
        Whole file
      </button>
    </div>
  );
}

export const hasSections = (f: FileDiff): boolean => Boolean(f.sections && f.sections.length > 0);

const MAX_LINES_AUTO = 3000;

const BUBBLE =
  '<svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true" fill="currentColor"><path d="M1.75 1h12.5c.966 0 1.75.784 1.75 1.75v8.5A1.75 1.75 0 0 1 14.25 13H8.06l-2.573 2.573A1.458 1.458 0 0 1 3 14.543V13H1.75A1.75 1.75 0 0 1 0 11.25v-8.5C0 1.784.784 1 1.75 1Z"/></svg>';

/** Puts a "+" button in the gutter of every commentable row. Buttons are plain DOM: the diff is an HTML string. */
function addGutterButtons(root: HTMLElement, map: LineMap | null): void {
  for (const tr of lineRows(root, map)) {
    const target = commentTarget(tr, map);
    const cell = tr.querySelector<HTMLElement>("td.d2h-code-linenumber, td.d2h-code-side-linenumber");
    if (!target || !cell || cell.querySelector(".cmt-add")) continue;
    const b = document.createElement("button");
    b.type = "button";
    b.className = "cmt-add";
    b.tabIndex = -1; // a pointer affordance; tabbing through thousands of lines would be a trap
    b.textContent = "+";
    b.title = "Add a comment";
    b.setAttribute("aria-label", `Add a comment on line ${target.line}`);
    cell.append(b);
  }
}

/** One speech-bubble marker per row that has a thread (muted when all of them are resolved), replacing the previous ones. */
function syncMarkers(root: HTMLElement, threads: readonly Thread[], map: LineMap | null): void {
  root.querySelectorAll(".cmt-marker").forEach((m) => m.remove());
  if (threads.length === 0) return;
  for (const tr of lineRows(root, map)) {
    const info = rowInfo(tr, map);
    const cell = tr.querySelector<HTMLElement>("td.d2h-code-linenumber, td.d2h-code-side-linenumber");
    if (!info || !cell) continue;
    const here = threads.filter((t) => rowHasThread(info, t));
    const first = here.find((t) => !t.isResolved) ?? here[0];
    if (!first) continue;
    const allResolved = here.every((t) => t.isResolved);
    const n = here.reduce((sum, t) => sum + t.comments.length, 0);
    const b = document.createElement("button");
    b.type = "button";
    b.className = `cmt-marker${allResolved ? " resolved" : ""}`;
    b.dataset.thread = first.id;
    b.innerHTML = BUBBLE;
    b.title = `${n} comment${n === 1 ? "" : "s"}${allResolved ? " (resolved)" : ""}: show the conversation`;
    b.setAttribute("aria-label", `Show the conversation on line ${info.newLine ?? info.oldLine ?? ""}`);
    cell.append(b);
  }
}

const PENDING_BUBBLE =
  '<svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.6" stroke-dasharray="2.4 1.8"><path d="M1.75 1.75h12.5v8.5H8.06l-2.9 2.9V10.25H1.75Z"/></svg>';

/** A dashed marker in the gutter of every row that has a comment of the pending review. */
function syncPendingMarkers(root: HTMLElement, items: readonly PendingItem[], map: LineMap | null): void {
  root.querySelectorAll(".cmt-pend").forEach((m) => m.remove());
  if (items.length === 0) return;
  for (const tr of lineRows(root, map)) {
    const target = commentTarget(tr, map);
    const cell = tr.querySelector<HTMLElement>("td.d2h-code-linenumber, td.d2h-code-side-linenumber");
    if (!target || !cell) continue;
    const here = items.filter((i) => i.comment.line === target.line && i.comment.side === target.side);
    if (here.length === 0) continue;
    const b = document.createElement("button");
    b.type = "button";
    b.className = "cmt-pend";
    b.dataset.pending = here[0]?.comment.id ?? "";
    b.innerHTML = PENDING_BUBBLE;
    b.title = `${here.length} pending review comment${here.length === 1 ? "" : "s"}: show`;
    b.setAttribute("aria-label", `Show the pending comment on line ${target.line}`);
    cell.append(b);
  }
}

/** Inserts `el` after `row` and after any comment rows already under it, so cards keep the order they were inserted in. */
function insertAfterCommentRows(row: Element, el: Element): void {
  let at: Element = row;
  while (at.nextElementSibling?.classList.contains("cmt-row")) at = at.nextElementSibling;
  at.after(el);
}

/**
 * Inserts a full-width row under `row` for the composer to be portalled into. Side by side, the other table gets a spacer of the
 * same height so both halves stay aligned. Returns the host element and a cleanup.
 */
function insertComposerRow(row: HTMLTableRowElement): { host: HTMLElement; remove: () => void } {
  const tr = document.createElement("tr");
  tr.className = "cmt-row";
  const td = document.createElement("td");
  td.className = "cmt-cell";
  td.colSpan = row.children.length;
  const host = document.createElement("div");
  host.className = "cmt-host";
  td.append(host);
  tr.append(td);
  insertAfterCommentRows(row, tr);

  const scroller = row.closest<HTMLElement>(".d2h-file-side-diff, .d2h-file-diff");
  let spacer: HTMLTableRowElement | null = null;
  let spacerCell: HTMLTableCellElement | null = null;
  const side = row.closest(".d2h-file-side-diff");
  if (side?.parentElement) {
    const other = Array.from(side.parentElement.children).find((c) => c !== side && c.classList.contains("d2h-file-side-diff"));
    const own = Array.from(row.parentElement?.children ?? []).filter((r) => !r.classList.contains("cmt-row"));
    const mate = Array.from(other?.querySelector("tbody")?.children ?? []).filter((r) => !r.classList.contains("cmt-row"))[own.indexOf(row)];
    if (mate) {
      spacer = document.createElement("tr");
      spacer.className = "cmt-row cmt-spacer";
      spacerCell = document.createElement("td");
      spacerCell.colSpan = mate.children.length;
      spacer.append(spacerCell);
      insertAfterCommentRows(mate, spacer);
    }
  }
  const measure = () => {
    if (scroller) host.style.width = `${scroller.clientWidth}px`;
    if (spacerCell) spacerCell.style.height = `${tr.getBoundingClientRect().height}px`;
  };
  measure();
  const ro = new ResizeObserver(measure);
  ro.observe(tr);
  if (scroller) ro.observe(scroller);
  return {
    host,
    remove: () => {
      ro.disconnect();
      tr.remove();
      spacer?.remove();
    },
  };
}

/** The rendered unified diff of one patch (a whole file or one section), with the large-diff guard. */
export function PatchBody({ patch, fullPatch, path, lang, format, changed, binary = false }: { patch: string; fullPatch?: string; path: string; lang: string; format: DiffFormat; changed: number; binary?: boolean }) {
  const [force, setForce] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const tooBig = patch.split("\n").length > MAX_LINES_AUTO && !force;
  const cm = useCommenting();
  // a section of a split asset diff has numbers of its own; they are translated through the whole-file patch, and without a translation nothing can be commented on
  const lineMap = useMemo(() => (fullPatch === undefined ? null : buildLineMap(fullPatch, patch)), [fullPatch, patch]);
  const commentable = cm !== null && !binary && path !== "" && (fullPatch === undefined || lineMap !== null);
  const allThreads = cm?.threads;
  const fileThreads = useMemo(() => (allThreads ?? []).filter((t) => t.path === path && !t.isOutdated && t.line !== null), [allThreads, path]);
  const [open, setOpen] = useState<CommentTarget | null>(null);
  const [slot, setSlot] = useState<HTMLElement | null>(null);
  const pending = usePendingReview();
  // outdated comments have no line to sit under: they are only listed in the panel and the review dialog
  const filePending = useMemo(() => (pending?.items ?? []).filter((i) => i.comment.path === path && !i.status.outdated), [pending?.items, path]);
  const pendingRef = useRef(filePending);
  pendingRef.current = filePending;
  // rows are rebuilt when a comment moves, appears or goes away, not when its text is edited
  const pendingAnchors = filePending.map((i) => `${i.comment.id}:${i.comment.side}:${i.comment.line}`).join("|");
  const [pendingSlots, setPendingSlots] = useState<{ id: string; host: HTMLElement }[]>([]);

  const rendered = useMemo(() => {
    if (binary || !patch || tooBig) return "";
    return sanitizeDiffHtml(diffHtml(patch, { drawFileList: false, outputFormat: format, matching: "lines", diffStyle: "word", renderNothingWhenEmpty: false }));
  }, [binary, patch, format, tooBig]);

  useEffect(() => {
    if (ref.current && rendered) highlightDiffDom(ref.current, lang);
  }, [rendered, lang]);

  useLayoutEffect(() => {
    if (ref.current && rendered && commentable) addGutterButtons(ref.current, lineMap);
  }, [rendered, commentable, lineMap]);

  useLayoutEffect(() => {
    if (ref.current && rendered && commentable) syncMarkers(ref.current, fileThreads, lineMap);
  }, [rendered, commentable, fileThreads, lineMap]);

  useLayoutEffect(() => {
    if (ref.current && rendered && commentable) syncPendingMarkers(ref.current, filePending, lineMap);
  }, [rendered, commentable, filePending, lineMap]);

  // the cards of the pending review, under their lines
  useLayoutEffect(() => {
    const root = ref.current;
    if (!root || !rendered || !commentable || pendingRef.current.length === 0) return;
    const rows = lineRows(root, lineMap).map((tr) => ({ tr, t: commentTarget(tr, lineMap) }));
    const slots: { id: string; host: HTMLElement }[] = [];
    const removers: (() => void)[] = [];
    for (const { comment: c } of pendingRef.current) {
      const hit = rows.find((r) => r.t !== null && r.t.line === c.line && r.t.side === c.side);
      // a context line shows in both the query and the definition section of a split diff: the first one to get here owns the card
      if (!hit || document.querySelector(`[data-pending-host="${c.id}"]`)) continue;
      const { host, remove } = insertComposerRow(hit.tr);
      host.dataset.pendingHost = c.id;
      slots.push({ id: c.id, host });
      removers.push(remove);
    }
    setPendingSlots(slots);
    return () => {
      removers.forEach((r) => r());
      setPendingSlots([]);
    };
  }, [rendered, commentable, lineMap, pendingAnchors]);

  // the composer row under the line being commented on
  useLayoutEffect(() => {
    const root = ref.current;
    if (!root || !rendered || !commentable || !open) return;
    const row = lineRows(root, lineMap).find((tr) => {
      const t = commentTarget(tr, lineMap);
      return t !== null && t.line === open.line && t.side === open.side;
    });
    if (!row) return;
    const { host, remove } = insertComposerRow(row);
    setSlot(host);
    return () => {
      remove();
      setSlot(null);
    };
  }, [rendered, commentable, open, lineMap]);

  if (binary || !patch) return <p className="muted pad">Binary file or no textual diff available.</p>;
  if (tooBig) {
    return (
      <p className="muted pad">
        Large diff ({changed} changed lines).{" "}
        <button type="button" className="link" onClick={() => setForce(true)}>
          Render anyway
        </button>
      </p>
    );
  }

  // one listener for the whole diff: the rows are not React elements
  const onClick = (e: MouseEvent<HTMLDivElement>) => {
    if (!cm || !(e.target instanceof Element)) return;
    const marker = e.target.closest<HTMLElement>(".cmt-marker");
    if (marker?.dataset.thread) {
      cm.revealThread(marker.dataset.thread);
      return;
    }
    const pend = e.target.closest<HTMLElement>(".cmt-pend");
    if (pend?.dataset.pending) {
      pending?.revealPending(pend.dataset.pending);
      return;
    }
    const add = e.target.closest(".cmt-add");
    const tr = add?.closest("tr");
    const target = tr ? commentTarget(tr, lineMap) : null;
    if (target) setOpen(target);
  };

  return (
    <>
      <div ref={ref} className={`d2h-host ${format}${commentable ? " cmt-on" : ""}`} dangerouslySetInnerHTML={{ __html: rendered }} onClick={onClick} />
      {slot &&
        open &&
        cm &&
        createPortal(
          <Composer
            draftKey={draftKey(cm.ref, { kind: "line", path, side: open.side, line: open.line })}
            label={`Comment on ${open.side === "LEFT" ? "removed " : ""}line ${open.line} of ${path.split("/").pop()}`}
            autoFocus
            onSubmit={(body) => cm.postThread({ path, line: open.line, side: open.side }, body)}
            onAddToReview={pending ? (body) => pending.add({ path, line: open.line, side: open.side }, body) : undefined}
            onCancel={() => setOpen(null)}
            onDone={() => setOpen(null)}
          />,
          slot,
        )}
      {pendingSlots.map(({ id, host }) => {
        const item = filePending.find((i) => i.comment.id === id);
        return item ? createPortal(<PendingCard key={id} item={item} variant="diff" />, host) : null;
      })}
    </>
  );
}

const fileLabel = (file: FileDiff) => (file.oldPath && file.oldPath !== file.path ? `${file.oldPath} → ${file.path}` : file.path);

function Delta({ additions, deletions }: { additions: number; deletions: number }) {
  return (
    <span className="delta">
      <span className="plus">+{additions}</span> <span className="minus">−{deletions}</span>
    </span>
  );
}

function SingleFile({ file, format, defaultOpen }: { file: FileDiff; format: DiffFormat; defaultOpen: boolean }) {
  const [open, setOpen] = useState(defaultOpen);
  return (
    <section className="filediff">
      <button type="button" className="filediff-head" onClick={() => setOpen((o) => !o)} aria-expanded={open}>
        <span className="chev" aria-hidden="true">{open ? "▾" : "▸"}</span>
        <span className="mono path">{fileLabel(file)}</span>
        <span className={`tag tag-${file.status === "renamed" ? "modified" : file.status}`}>{file.status}</span>
        <Delta additions={file.additions} deletions={file.deletions} />
      </button>
      {open && (
        <div className="filediff-body">
          <PatchBody patch={file.patch} path={file.path} lang={languageFor(file.path)} format={format} changed={file.additions + file.deletions} binary={file.binary} />
        </div>
      )}
    </section>
  );
}

/** An asset file split into its query/code diff and its embedded YAML definition diff. */
function SectionedFile({ file, sections, format }: { file: FileDiff; sections: DiffSection[]; format: DiffFormat }) {
  const [defOpen, setDefOpen] = useStoredState<boolean>("breview:definition-expanded", true, (v): v is boolean => typeof v === "boolean");
  const code = sections.find((s) => s.kind === "code");
  const definition = sections.find((s) => s.kind === "definition");
  const isSql = file.path.toLowerCase().endsWith(".sql");
  const codeTitle = isSql ? "Query" : "Code";
  // a metadata-only change has nothing else to look at, so the definition is open then (without touching the saved preference)
  const definitionOpen = !code || defOpen;
  return (
    <section className="filediff sectioned">
      <div className="filediff-head static">
        <span className="mono path">{fileLabel(file)}</span>
        <span className={`tag tag-${file.status === "renamed" ? "modified" : file.status}`}>{file.status}</span>
        <Delta additions={file.additions} deletions={file.deletions} />
      </div>
      <div className="subsec">
        <div className="subsec-head">
          <span className="subsec-title">{codeTitle}</span>
          {code && <Delta additions={code.additions} deletions={code.deletions} />}
        </div>
        {code ? (
          <div className="filediff-body">
            <PatchBody patch={code.patch} fullPatch={file.patch} path={file.path} lang={languageFor(file.path)} format={format} changed={code.additions + code.deletions} />
          </div>
        ) : (
          <p className="muted small subsec-empty">No {codeTitle === "Query" ? "query" : "code"} changes</p>
        )}
      </div>
      {definition && (
        <div className="subsec">
          {code ? (
            <button type="button" className="subsec-head toggle" onClick={() => setDefOpen(!defOpen)} aria-expanded={definitionOpen}>
              <span className="chev" aria-hidden="true">{definitionOpen ? "▾" : "▸"}</span>
              <span className="subsec-title">Definition (YAML)</span>
              <Delta additions={definition.additions} deletions={definition.deletions} />
            </button>
          ) : (
            <div className="subsec-head">
              <span className="subsec-title">Definition (YAML)</span>
              <Delta additions={definition.additions} deletions={definition.deletions} />
            </div>
          )}
          {definitionOpen && (
            <div className="filediff-body">
              <PatchBody patch={definition.patch} fullPatch={file.patch} path={file.path} lang="yaml" format={format} changed={definition.additions + definition.deletions} />
            </div>
          )}
        </div>
      )}
    </section>
  );
}

export function DiffView({ files, format, split = true }: { files: FileDiff[]; format: DiffFormat; split?: boolean }) {
  return (
    <div className="diffview">
      {files.map((f) =>
        split && f.sections && f.sections.length > 0 ? (
          <SectionedFile key={f.path + f.status} file={f} sections={f.sections} format={format} />
        ) : (
          <SingleFile key={f.path + f.status} file={f} format={format} defaultOpen />
        ),
      )}
    </div>
  );
}
