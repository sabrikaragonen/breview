import { useEffect, useRef, useState } from "react";
import { useUpdate } from "../hooks/useUpdate";
import { describeProgress, MANUAL_COMMAND, safeLink, tag } from "../lib/update";
import { relativeTime } from "../lib/time";
import { UpdateToast } from "./UpdateToast";
import { useHosted } from "./HostedContext";

/** A small "Update available" chip with a popover: release info, the manual command, and a one-click update. Renders nothing when there is no update. */
export function UpdateChip() {
  // a hosted server is not the user's to update
  return useHosted() ? null : <LocalUpdateChip />;
}

function LocalUpdateChip() {
  const u = useUpdate();
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (root.current && !root.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  // the mock fixtures for the busy and error states open the popover so they can be seen
  useEffect(() => {
    if (u.phase === "applying" || u.phase === "error") setOpen(true);
  }, [u.phase]);

  if (!u.info) return null;
  if (!u.visible) return <UpdateToast info={u.info} />;
  const { info } = u;
  const applying = u.phase === "applying";
  const step = describeProgress(u.status?.state ?? "idle");
  const notes = safeLink(info.notesUrl);
  const published = info.publishedAt ? relativeTime(info.publishedAt) : "";

  return (
    <div className="update-wrap" ref={root}>
      <UpdateToast info={info} />
      <button type="button" className={`chip chip-btn update-chip${open ? " on" : ""}`} onClick={() => setOpen((v) => !v)} aria-expanded={open} aria-haspopup="dialog" title={`breview ${tag(info.latest)} is available`}>
        <span className="update-dot" aria-hidden="true" />
        {applying ? `${step.label || "Updating"}…` : `Update available: ${tag(info.latest)}`}
      </button>
      {open && (
        <div className="update-pop" role="dialog" aria-label="breview update">
          <div className="update-title">breview {tag(info.latest)} is available</div>
          <div className="muted small">
            You have {tag(info.current)}
            {published && ` · released ${published}`}
          </div>
          {notes && (
            <a className="update-link small" href={notes} target="_blank" rel="noreferrer">
              Release notes
            </a>
          )}
          {applying && (
            <div className="update-progress" role="status" aria-live="polite">
              <span className="small">{step.label || "Starting"}…</span>
              <span className="bar" aria-hidden="true">
                <span style={{ width: `${Math.round(step.progress * 100)}%` }} />
              </span>
              <span className="muted small">breview restarts by itself; this page reloads when it is back.</span>
            </div>
          )}
          {u.phase === "restart-required" && <div className="update-note small">{u.message}</div>}
          {u.phase === "error" && (
            <div className="update-error small" role="alert">
              <strong>The update failed.</strong> {u.message}
            </div>
          )}
          {!applying && u.phase !== "restart-required" && (
            <div className="update-cmd small">
              <span className="muted">{u.phase === "error" ? "Update from a terminal instead:" : "Or run in a terminal:"}</span>
              <code className="mono">{MANUAL_COMMAND}</code>
            </div>
          )}
          <div className="update-actions">
            {u.phase === "error" ? (
              <button type="button" className="btn primary" onClick={() => { u.reset(); u.apply(); }}>
                Try again
              </button>
            ) : (
              u.phase !== "restart-required" && (
                <button type="button" className="btn primary" onClick={u.apply} disabled={applying}>
                  {applying ? "Updating…" : "Update and restart"}
                </button>
              )
            )}
            {!applying && (
              <button
                type="button"
                className="btn ghost"
                onClick={() => {
                  setOpen(false);
                  if (u.phase === "error") u.reset();
                  else u.remindLater();
                }}
              >
                {u.phase === "error" ? "Close" : "Remind me later"}
              </button>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
