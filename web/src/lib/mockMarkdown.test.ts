import { describe, expect, it } from "vitest";
import { mockMarkdown } from "./mockMarkdown";

describe("mockMarkdown", () => {
  it("escapes html", () => {
    expect(mockMarkdown("<script>alert(1)</script> & \"q\"")).toBe("<p>&lt;script&gt;alert(1)&lt;/script&gt; &amp; &quot;q&quot;</p>");
  });
  it("makes paragraphs, line breaks and inline code", () => {
    expect(mockMarkdown("one `a<b` two\nnext\n\n\nsecond")).toBe("<p>one <code>a&lt;b</code> two<br>next</p><p>second</p>");
  });
  it("is empty for blank input", () => {
    expect(mockMarkdown("  \n ")).toBe("");
  });
});
