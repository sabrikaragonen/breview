import { describe, expect, it } from "vitest";
import { formatDuration, formatElapsed, pickProvider, questionDraft, renderModelText, stepOrder, stepPosition } from "./ai";

describe("stepOrder", () => {
  const order = ["a", "b", "c"];
  it("follows the order and wraps", () => {
    expect(stepOrder(order, "a", 1)).toBe("b");
    expect(stepOrder(order, "c", 1)).toBe("a");
    expect(stepOrder(order, "a", -1)).toBe("c");
    expect(stepOrder(order, "b", -1)).toBe("a");
  });
  it("starts at the ends when nothing in the order is selected", () => {
    expect(stepOrder(order, null, 1)).toBe("a");
    expect(stepOrder(order, null, -1)).toBe("c");
    expect(stepOrder(order, "elsewhere", 1)).toBe("a");
    expect(stepOrder(order, "elsewhere", -1)).toBe("c");
  });
  it("skips ids that are not in the review", () => {
    const valid = (id: string) => id !== "b";
    expect(stepOrder(order, "a", 1, valid)).toBe("c");
    expect(stepOrder(order, "c", -1, valid)).toBe("a");
  });
  it("has nowhere to go with an empty order", () => {
    expect(stepOrder([], "a", 1)).toBeNull();
    expect(stepOrder(["x"], null, 1, () => false)).toBeNull();
  });
  it("reports the position", () => {
    expect(stepPosition(order, "b")).toBe(2);
    expect(stepPosition(order, "z")).toBe(0);
    expect(stepPosition(order, null)).toBe(0);
  });
});

describe("questionDraft", () => {
  it("is the question, prefixed with the asset when there is one", () => {
    expect(questionDraft({ text: " Why a table? " }, undefined, "")).toBe("Why a table?");
    expect(questionDraft({ text: "Why a table?", nodeId: "n" }, "sales.orders", "")).toBe("Re `sales.orders`: Why a table?");
  });
  it("keeps what is already typed", () => {
    expect(questionDraft({ text: "Q2" }, undefined, "Q1\n")).toBe("Q1\n\nQ2");
  });
});

describe("pickProvider", () => {
  const ps = [
    { id: "claude", available: false },
    { id: "codex", available: true },
  ];
  it("prefers the chosen one if installed, then the server default, then any", () => {
    expect(pickProvider(ps, "codex", "claude")).toBe("codex");
    expect(pickProvider(ps, "claude", "codex")).toBe("codex");
    expect(pickProvider(ps, "", "claude")).toBe("codex");
    expect(pickProvider([{ id: "claude", available: false }], "", "")).toBe("");
  });
});

describe("model text rendering", () => {
  it("escapes HTML before anything else", () => {
    const html = renderModelText('<img src=x onerror="alert(1)"> and <script>x</script>');
    expect(html).not.toContain("<img");
    expect(html).not.toContain("<script");
    expect(html).toContain("&lt;img");
  });
  it("renders code, bold, lists and paragraphs", () => {
    expect(renderModelText("Use `a<b` and **bold**")).toBe("<p>Use <code>a&lt;b</code> and <strong>bold</strong></p>");
    expect(renderModelText("one\n\n- x\n- y")).toBe("<p>one</p><ul><li>x</li><li>y</li></ul>");
    expect(renderModelText("```sql\nselect 1 < 2\n```")).toBe("<pre><code>select 1 &lt; 2</code></pre>");
  });
});

describe("formatting", () => {
  it("elapsed", () => {
    expect(formatElapsed(7_400)).toBe("0:07");
    expect(formatElapsed(83_000)).toBe("1:23");
    expect(formatElapsed(-5)).toBe("0:00");
  });
  it("duration", () => {
    expect(formatDuration(15_153)).toBe("15 s");
    expect(formatDuration(65_000)).toBe("1 min 5 s");
  });
});
