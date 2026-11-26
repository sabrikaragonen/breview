import { useEffect, useState } from "react";
import type { UpdateInfo } from "../types/update";
import { safeLink, shouldToast, tag, toastKey } from "../lib/update";

const SHOW_MS = 9000;

function seenBefore(key: string): boolean {
  try {
    return window.sessionStorage.getItem(key) !== null;
  } catch {
    return false;
  }
}

/** One-time, unobtrusive "Updated to vX" note after breview updated itself. */
export function UpdateToast({ info }: { info: UpdateInfo | null }) {
  const [open, setOpen] = useState(false);
  const key = info ? toastKey(info) : "";
  const show = shouldToast(info, key !== "" && seenBefore(key));
  useEffect(() => {
    if (!show) return;
    try {
      window.sessionStorage.setItem(key, "1");
    } catch {
      /* the toast may show again after a reload; harmless */
    }
    setOpen(true);
    const t = setTimeout(() => setOpen(false), SHOW_MS);
    return () => clearTimeout(t);
  }, [show, key]);
  if (!open || !info) return null;
  const notes = safeLink(info.notesUrl);
  return (
    <div className="update-toast" role="status">
      <span>Updated to {tag(info.current)}</span>
      {notes && (
        <a href={notes} target="_blank" rel="noreferrer">
          Release notes
        </a>
      )}
      <button type="button" className="btn ghost icon" onClick={() => setOpen(false)} aria-label="Dismiss">
        ×
      </button>
    </div>
  );
}
