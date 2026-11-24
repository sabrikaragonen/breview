import { describe, expect, it } from "vitest";
import { isRectVisible, panTarget, toScreen } from "./viewport";

const size = { width: 1000, height: 600 };
const node = { x: 100, y: 100, width: 236, height: 72 };

describe("isRectVisible", () => {
  it("is true when fully inside", () => {
    expect(isRectVisible(node, { x: 0, y: 0, zoom: 1 }, size)).toBe(true);
  });
  it("accounts for pan and zoom", () => {
    expect(toScreen(node, { x: 50, y: -20, zoom: 0.5 })).toEqual({ x: 100, y: 30, width: 118, height: 36 });
    expect(isRectVisible(node, { x: 900, y: 0, zoom: 1 }, size)).toBe(false);
  });
  it("is false when only partly visible", () => {
    expect(isRectVisible(node, { x: -150, y: 0, zoom: 1 }, size)).toBe(false);
    expect(isRectVisible(node, { x: 0, y: 450, zoom: 1 }, size)).toBe(false);
  });
  it("respects the margin", () => {
    const v = { x: -90, y: 0, zoom: 1 }; // node starts at screen x=10
    expect(isRectVisible(node, v, size, 0)).toBe(true);
    expect(isRectVisible(node, v, size, 24)).toBe(false);
  });
});

describe("panTarget", () => {
  it("returns null when already visible", () => {
    expect(panTarget(node, { x: 0, y: 0, zoom: 1 }, size)).toBeNull();
  });
  it("centres an off-screen node without touching zoom", () => {
    const t = panTarget({ x: 3000, y: 2000, width: 236, height: 72 }, { x: 0, y: 0, zoom: 0.6 }, size);
    expect(t).not.toBeNull();
    expect(t?.zoom).toBe(0.6);
    const s = toScreen({ x: 3000, y: 2000, width: 236, height: 72 }, t!);
    expect(s.x + s.width / 2).toBeCloseTo(500);
    expect(s.y + s.height / 2).toBeCloseTo(300);
  });
  it("brings a clipped node fully into view", () => {
    const t = panTarget(node, { x: -150, y: 0, zoom: 1 }, size);
    expect(t && isRectVisible(node, t, size)).toBe(true);
  });
  it("does nothing for an unmeasured container", () => {
    expect(panTarget(node, { x: 5000, y: 0, zoom: 1 }, { width: 0, height: 0 })).toBeNull();
  });
});
