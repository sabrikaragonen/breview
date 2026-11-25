export interface Vp {
  x: number;
  y: number;
  zoom: number;
}
export interface Pt {
  x: number;
  y: number;
}

/**
 * New viewport that keeps a node where it is on screen after a relayout moved it from `before` to `after`
 * (flow coordinates). Used when a single card expands or collapses, so the card under the pointer stays put.
 * Returns the same object when nothing moved.
 */
export function preserveAnchor(vp: Vp, before: Pt, after: Pt): Vp {
  const dx = before.x - after.x;
  const dy = before.y - after.y;
  if (Math.abs(dx) < 0.01 && Math.abs(dy) < 0.01) return vp;
  return { x: vp.x + dx * vp.zoom, y: vp.y + dy * vp.zoom, zoom: vp.zoom };
}
