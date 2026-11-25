import { useState } from "react";
import type { AssetNode } from "../types";
import { fileId } from "../lib/files";
import { baseName, datesNote, patchOf, statementOnly, type QueryView } from "../lib/rendered";
import { useStoredState } from "../hooks/storage";
import { PatchBody, type DiffFormat } from "./DiffView";

type DiffView = "source" | "rendered";
const isView = (v: unknown): v is DiffView => v === "source" || v === "rendered";

/** The remembered choice between the source diff and the rendered diff. */
export function useDiffView(): [DiffView, (v: DiffView) => void] {
  return useStoredState<DiffView>("breview:diff-view", "source", isView);
}

export function ViewToggle({ view, onChange }: { view: DiffView; onChange: (v: DiffView) => void }) {
  return (
    <div className="segmented small" role="radiogroup" aria-label="Diff of">
      <button type="button" role="radio" aria-checked={view === "source"} className={view === "source" ? "on" : ""} onClick={() => onChange("source")} title="The lines changed in the asset's files">
        Source
      </button>
      <button type="button" role="radio" aria-checked={view === "rendered"} className={view === "rendered" ? "on" : ""} onClick={() => onChange("rendered")} title="The query the asset runs after Jinja (variables, macros, includes)">
        Rendered
      </button>
    </div>
  );
}

function QueryToggle({ view, onChange }: { view: QueryView; onChange: (v: QueryView) => void }) {
  return (
    <div className="segmented small" role="radiogroup" aria-label="Rendered form">
      <button type="button" role="radio" aria-checked={view === "query"} className={view === "query" ? "on" : ""} onClick={() => onChange("query")} title="Your query with Jinja applied">
        Query
      </button>
      <button type="button" role="radio" aria-checked={view === "statement"} className={view === "statement" ? "on" : ""} onClick={() => onChange("statement")} title="The final statement, including the materialization (MERGE, CREATE TABLE ...)">
        Final statement
      </button>
    </div>
  );
}

/** Why an asset whose file did not change is in the review, with links to the changed files that explain it. */
export function RenderedOnlyNote({ node, fileIds, onSelect }: { node: AssetNode; fileIds?: { has(id: string): boolean }; onSelect: (id: string) => void }) {
  const causes = node.rendered?.causes ?? [];
  return (
    <div className="rendered-note" role="note">
      <b>The asset file did not change; its rendered query did.</b>
      {causes.length > 0 ? (
        <>
          <p>
            This is likely caused by a change in {causes.length === 1 ? "this file" : "these files"} of the same pipeline, which the query depends on (macros, pipeline variables, includes):
          </p>
          <ul className="plain">
            {causes.map((c) => {
              const id = fileId(c);
              return (
                <li key={c}>
                  {!fileIds || fileIds.has(id) ? (
                    <button type="button" className="link mono" onClick={() => onSelect(id)} title={c}>
                      {baseName(c)}
                    </button>
                  ) : (
                    <span className="mono">{baseName(c)}</span>
                  )}{" "}
                  <span className="muted small mono">{c}</span>
                </li>
              );
            })}
          </ul>
        </>
      ) : (
        <p>The pipeline&apos;s changed macros, variables or configuration alter the query this asset runs.</p>
      )}
    </div>
  );
}

/** The rendered diff of an asset: read-only, with the render window, the final-statement view and render errors. */
export function RenderedDiff({ node, format }: { node: AssetNode; format: DiffFormat }) {
  const r = node.rendered;
  const [form, setForm] = useState<QueryView>(() => (r && statementOnly(r) ? "statement" : "query"));
  if (!r || r.status === "skipped") return null;
  const dates = datesNote(r);
  const shown = patchOf(r, form);
  const path = node.path ?? node.name;
  return (
    <div className="rendered-diff">
      {r.statement && (
        <div className="rendered-tools">
          <QueryToggle view={form} onChange={setForm} />
        </div>
      )}
      {r.error && (
        <div className="warn" role="alert">
          <b>⚠ The query could not be rendered</b>
          {r.error.base && (
            <div className="rendered-err">
              <span className="rendered-side">base</span>
              <pre className="mono small">{r.error.base}</pre>
            </div>
          )}
          {r.error.head && (
            <div className="rendered-err">
              <span className="rendered-side">head</span>
              <pre className="mono small">{r.error.head}</pre>
            </div>
          )}
          <p className="small">A rendered diff needs both sides to render, so there is none for this asset. Only the side(s) listed above failed.</p>
        </div>
      )}
      {!r.error && shown.patch === "" && (
        <p className="muted small rendered-same">
          {form === "statement"
            ? "The final statement is identical on both sides."
            : r.sourceChanged
              ? "The rendered query is identical on both sides: the source change does not alter what runs (for instance only the definition changed)."
              : "The rendered query is identical on both sides."}
        </p>
      )}
      {!r.error && shown.patch !== "" && (
        <div className="filediff rendered-file">
          <div className="filediff-head static">
            <span className="mono path">{path}</span>
            <span className="tag tag-rendered">{form === "statement" ? "ƒ final statement" : "ƒ rendered"}</span>
            <span className="delta">
              <span className="plus">+{shown.additions}</span> <span className="minus">−{shown.deletions}</span>
            </span>
          </div>
          <div className="filediff-body">
            <PatchBody patch={shown.patch} path="" lang="sql" format={format} changed={shown.additions + shown.deletions} />
          </div>
        </div>
      )}
      <p className="muted small rendered-foot">
        Read-only: GitHub comments attach to source lines, so switch to Source to comment.
        {dates && (
          <>
            {" "}
            Rendered with <span className="mono">bruin render</span> on both sides for the fixed window <span className="mono">{dates}</span>, so date-only differences never show.
          </>
        )}
      </p>
    </div>
  );
}
