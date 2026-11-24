import { useContext, useEffect, useMemo, useState } from "react";
import { fetchFile } from "../api";
import { languageFor } from "../lib/format";
import { highlightToHtml } from "../lib/highlight";
import { ReviewRefContext } from "./ReviewRefContext";

export function FileViewer({ path, side }: { path: string; side: "base" | "head" }) {
  const [state, setState] = useState<{ key: string; text?: string; error?: string }>({ key: "" });
  const [open, setOpen] = useState(false);
  const ref = useContext(ReviewRefContext);
  const key = `${side}:${path}`;

  useEffect(() => {
    setOpen(false);
  }, [key]);

  useEffect(() => {
    if (!open || state.key === key) return;
    let cancelled = false;
    fetchFile(path, side, ref)
      .then((text) => !cancelled && setState({ key, text }))
      .catch((e: unknown) => !cancelled && setState({ key, error: e instanceof Error ? e.message : String(e) }));
    return () => {
      cancelled = true;
    };
  }, [open, key, path, side, ref, state.key]);

  const lines = useMemo(() => {
    if (state.key !== key || state.text === undefined) return [];
    return highlightToHtml(state.text, languageFor(path)).split("\n");
  }, [state, key, path]);

  if (!open) {
    return (
      <button type="button" className="btn" onClick={() => setOpen(true)}>
        View file
      </button>
    );
  }
  return (
    <section className="filediff">
      <div className="filediff-head static">
        <span className="mono path">{path}</span>
        <span className="muted small">{side === "head" ? "PR head" : "base"}</span>
        <button type="button" className="link" onClick={() => setOpen(false)}>Hide</button>
      </div>
      {state.key !== key ? (
        <p className="muted pad">Loading…</p>
      ) : state.error ? (
        <p className="error pad">{state.error}</p>
      ) : (
        <pre className="filetext hljs">
          {lines.map((l, i) => (
            <div className="fl" key={i}>
              <span className="ln">{i + 1}</span>
              <span className="lc" dangerouslySetInnerHTML={{ __html: l || " " }} />
            </div>
          ))}
        </pre>
      )}
    </section>
  );
}
