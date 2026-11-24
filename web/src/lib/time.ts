const MIN = 60;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

/** "just now", "5m ago", "3h ago", "2d ago", "3w ago", "4mo ago", "2y ago". Empty string for unparsable input. */
export function relativeTime(iso: string, now: number = Date.now()): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "";
  const s = Math.max(0, Math.floor((now - t) / 1000));
  if (s < 45) return "just now";
  if (s < HOUR) return `${Math.max(1, Math.round(s / MIN))}m ago`;
  if (s < DAY) return `${Math.floor(s / HOUR)}h ago`;
  if (s < 7 * DAY) return `${Math.floor(s / DAY)}d ago`;
  if (s < 30 * DAY) return `${Math.floor(s / (7 * DAY))}w ago`;
  if (s < 365 * DAY) return `${Math.floor(s / (30 * DAY))}mo ago`;
  return `${Math.floor(s / (365 * DAY))}y ago`;
}
