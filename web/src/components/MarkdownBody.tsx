import { useEffect, useMemo, useRef, useState } from "react";
import { sanitizeHtml } from "../lib/sanitize";

/** Bodies taller than this get a "Show more" clamp. */
export const CLAMP_PX = 480;
const TALL_PX = CLAMP_PX + 60; // don't clamp for the sake of a few lines

/** GitHub-rendered markdown, sanitised. Long bodies collapse behind "Show more". */
export function MarkdownBody({ html, clamp = true }: { html: string; clamp?: boolean }) {
  const safe = useMemo(() => sanitizeHtml(html), [html]);
  const ref = useRef<HTMLDivElement>(null);
  const [tall, setTall] = useState(false);
  const [open, setOpen] = useState(false);

  useEffect(() => {
    const el = ref.current;
    if (!el || !clamp) return;
    // images and <details> change the height after first paint, so keep measuring
    const ro = new ResizeObserver(() => setTall(el.offsetHeight > TALL_PX));
    ro.observe(el);
    return () => ro.disconnect();
  }, [clamp, safe]);

  if (!safe) return null;
  const clamped = clamp && tall && !open;
  return (
    <div className={`md-wrap${clamped ? " clamped" : ""}`}>
      <div className="md-clip" style={clamped ? { maxHeight: CLAMP_PX } : undefined}>
        <div ref={ref} className="md-body" dangerouslySetInnerHTML={{ __html: safe }} />
      </div>
      {clamp && tall && (
        <button type="button" className="link small md-more" onClick={() => setOpen((v) => !v)} aria-expanded={open}>
          {open ? "Show less" : "Show more"}
        </button>
      )}
    </div>
  );
}
