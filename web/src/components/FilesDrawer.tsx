import type { FileDiff, Pipeline } from "../types";
import { DiffView, FormatToggle, useDiffFormat } from "./DiffView";

export interface FilesContent {
  pipelines: Pipeline[]; // changed definitions and/or parse errors
  otherFiles: FileDiff[];
}

export function filesCount(c: FilesContent): number {
  return c.pipelines.filter((p) => p.definitionFile).length + c.otherFiles.length;
}

export function FilesList({ content }: { content: FilesContent }) {
  const [format, setFormat] = useDiffFormat();
  const defs = content.pipelines.filter((p) => p.definitionFile);
  const errs = content.pipelines.filter((p) => p.parseErrors);
  return (
    <div className="fileslist">
      <div className="sec-head">
        <span className="muted small">Changes that are not part of an asset</span>
        <FormatToggle format={format} onChange={setFormat} />
      </div>
      {errs.length > 0 && (
        <section>
          <h4>Parse errors</h4>
          {errs.map((p) => (
            <div className="warn" key={p.id} role="alert">
              <b>⚠ {p.name}</b> <span className="muted small mono">{p.path}</span>
              {p.parseErrors?.base && <div className="mono small">base: {p.parseErrors.base}</div>}
              {p.parseErrors?.head && <div className="mono small">head: {p.parseErrors.head}</div>}
            </div>
          ))}
        </section>
      )}
      {defs.length > 0 && (
        <section>
          <h4>Pipeline definitions <span className="count">{defs.length}</span></h4>
          {defs.map((p) =>
            p.definitionFile ? (
              <div key={p.id}>
                <div className="small muted">pipeline <b>{p.name}</b></div>
                <DiffView files={[p.definitionFile]} format={format} />
              </div>
            ) : null,
          )}
        </section>
      )}
      {content.otherFiles.length > 0 && (
        <section>
          <h4>Other files <span className="count">{content.otherFiles.length}</span></h4>
          <DiffView files={content.otherFiles} format={format} />
        </section>
      )}
      {defs.length === 0 && content.otherFiles.length === 0 && errs.length === 0 && <p className="muted">Nothing here: every changed file belongs to an asset.</p>}
    </div>
  );
}

export function FilesDrawer({ content, onClose }: { content: FilesContent; onClose: () => void }) {
  return (
    <>
      <div className="scrim" onClick={onClose} />
      <aside className="drawer" role="dialog" aria-label="Files and pipeline definitions">
        <div className="drawer-head">
          <h2>Files</h2>
          <button type="button" className="btn icon" onClick={onClose} aria-label="Close files (Esc)">✕</button>
        </div>
        <div className="drawer-body">
          <FilesList content={content} />
        </div>
      </aside>
    </>
  );
}
