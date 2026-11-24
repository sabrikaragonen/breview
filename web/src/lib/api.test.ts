import { afterEach, describe, expect, it, vi } from "vitest";
import { postComment } from "../api";

describe("write requests", () => {
  afterEach(() => vi.unstubAllGlobals());

  // The backend (internal/server/write.go) rejects non-GET requests without this header.
  it("send the X-Breview guard header and a JSON content type", async () => {
    vi.stubGlobal("window", { location: { search: "" } });
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ id: "1" }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await postComment({ repo: "o/r", number: 1 }, "hi");
    const [path, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(path).toBe("/api/comments");
    expect(init.method).toBe("POST");
    expect(init.headers).toMatchObject({ "X-Breview": "1", "Content-Type": "application/json" });
  });
});
