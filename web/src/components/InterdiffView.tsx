import { useContext, useEffect, useState } from "react";
import type { FileDiff } from "../types";
import { fetchInterdiff, HistoryError } from "../sinceApi";
import { CommentingContext } from "./CommentingContext";
import { ReviewRefContext } from "./ReviewRefContext";
import { DiffView, type DiffFormat } from "./DiffView";
import { shortSha } from "./UpdatedMarker";

type State = { phase: "loading" } | { phase: "ready"; diffs: FileDiff[] } | { phase: "rewritten" } | { phase: "error"; message: string };

export const REWRITTEN_NOTE = "History was rewritten; showing the full diff.";

interface Props {
  /** the item's files of the full PR diff: which paths to ask about, and the fallback */
  files: FileDiff[];
  /** the head at which the item was marked viewed */
  from: string;
  /** the current head of the review */
  to: string;
  format: DiffFormat;
  split: boolean;
}

/**
 * The "Since my last review" mode: what changed in each file between the head the reviewer viewed it at and now.
 * When that commit is gone or no longer part of the branch it says so and shows the full diff instead.
 */
export function InterdiffView({ files, from, to, format, split }: Props) {
  const ref = useContext(ReviewRefContext);
  const [state, setState] = useState<State>({ phase: "loading" });
  const paths = files.map((f) => f.path).join("\n");
  useEffect(() => {
    let live = true;
    setState({ phase: "loading" });
    Promise.all(files.map((f) => fetchInterdiff(ref, f.path, from, to)))
      .then((diffs) => live && setState({ phase: "ready", diffs }))
      .catch((e: unknown) => {
        if (!live) return;
        if (e instanceof HistoryError && e.problem) setState({ phase: "rewritten" });
        else setState({ phase: "error", message: e instanceof Error ? e.message : String(e) });
      });
    return () => {
      live = false;
    };
  }, [ref?.repo, ref?.number, paths, from, to]); // eslint-disable-line react-hooks/exhaustive-deps

  if (state.phase === "loading") return <p className="muted pad" role="status">Loading changes since {shortSha(from)}…</p>;
  if (state.phase === "error") return <p className="error pad" role="alert">Could not load the changes since your last review: {state.message}</p>;
  if (state.phase === "rewritten") {
    return (
      <>
        <p className="since-note" role="status">{REWRITTEN_NOTE}</p>
        <DiffView files={files} format={format} split={split} />
      </>
    );
  }
  const changed = state.diffs.filter((d) => d.patch.trim() !== "" || d.binary);
  return (
    <>
      <p className="since-note muted small">
        Changes between <span className="mono">{shortSha(from)}</span> (when you viewed it) and <span className="mono">{shortSha(to)}</span>.
      </p>
      {changed.length === 0 ? (
        <p className="muted pad">The file contents are unchanged since your review; the update is in the asset's metadata.</p>
      ) : (
        // line numbers here belong to the range, not to the PR diff: commenting is off
        <CommentingContext.Provider value={null}>
          <DiffView files={changed} format={format} split={split} />
        </CommentingContext.Provider>
      )}
    </>
  );
}

/** Full diff / Since my last review. */
export function SinceToggle({ since, onChange }: { since: boolean; onChange: (v: boolean) => void }) {
  return (
    <div className="segmented small" role="radiogroup" aria-label="Diff range">
      <button type="button" role="radio" aria-checked={since} className={since ? "on" : ""} onClick={() => onChange(true)} title="Only what changed after you marked this viewed">
        Since my last review
      </button>
      <button type="button" role="radio" aria-checked={!since} className={!since ? "on" : ""} onClick={() => onChange(false)} title="The whole PR diff for this item">
        Full diff
      </button>
    </div>
  );
}
