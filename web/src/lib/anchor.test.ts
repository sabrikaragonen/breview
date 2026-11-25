import { describe, expect, it } from "vitest";
import { preserveAnchor } from "./anchor";

const toScreen = (vp: { x: number; y: number; zoom: number }, p: { x: number; y: number }) => ({ x: p.x * vp.zoom + vp.x, y: p.y * vp.zoom + vp.y });

describe("preserveAnchor", () => {
  it("keeps the node at the same screen position after it moved", () => {
    const vp = { x: 40, y: -20, zoom: 0.5 };
    const before = { x: 300, y: 200 };
    const after = { x: 300, y: 340 };
    const next = preserveAnchor(vp, before, after);
    expect(toScreen(next, after)).toEqual(toScreen(vp, before));
    expect(next.zoom).toBe(0.5);
  });
  it("returns the same viewport when the node did not move", () => {
    const vp = { x: 1, y: 2, zoom: 1 };
    expect(preserveAnchor(vp, { x: 5, y: 5 }, { x: 5, y: 5 })).toBe(vp);
  });
});
