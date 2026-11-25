import { renderModelText } from "../lib/ai";
import { MarkdownBody } from "./MarkdownBody";

/** Text written by a model: escaped, rendered as a little Markdown and sanitised by MarkdownBody. Never raw HTML. */
export function AIText({ text, className = "" }: { text: string; className?: string }) {
  const html = renderModelText(text);
  if (!html) return null;
  return (
    <div className={`ai-text ${className}`.trim()}>
      <MarkdownBody html={html} clamp={false} />
    </div>
  );
}
