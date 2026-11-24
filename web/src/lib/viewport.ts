export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}
export interface Viewport {
  x: number;
  y: number;
  zoom: number;
}
export interface Size {
  width: number;
  height: number;
}

/** A graph-space rect in screen pixels, for a React Flow style viewport (screen = flow * zoom + translate). */
export function toScreen(r: Rect, v: Viewport): Rect {
  return { x: r.x * v.zoom + v.x, y: r.y * v.zoom + v.y, width: r.width * v.zoom, height: r.height * v.zoom };
}

/** True when the whole rect is on screen, keeping `margin` px clear of every edge. */
export function isRectVisible(r: Rect, v: Viewport, size: Size, margin = 0): boolean {
  const s = toScreen(r, v);
  return s.x >= margin && s.y >= margin && s.x + s.width <= size.width - margin && s.y + s.height <= size.height - margin;
}

/**
 * The viewport that brings `r` into view, or null when it already is. The zoom never changes:
 * the rect is centred, so a node that is merely clipped by an edge ends up fully on screen.
 */
export function panTarget(r: Rect, v: Viewport, size: Size, margin = 8): Viewport | null {
  if (size.width <= 0 || size.height <= 0) return null;
  if (isRectVisible(r, v, size, margin)) return null;
  return {
    x: size.width / 2 - (r.x + r.width / 2) * v.zoom,
    y: size.height / 2 - (r.y + r.height / 2) * v.zoom,
    zoom: v.zoom,
  };
}
