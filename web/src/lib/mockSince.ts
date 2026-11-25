import type { FileDiff, Review } from "../types";
import type { CommitInfo, ViewedMap, VisitRecord } from "../types/since";

/** `?mock=1&mockvisit=1`: pretend the PR was visited at an older head, with some items viewed and some changed since. */
export const mockVisitOn = (): boolean => new URLSearchParams(window.location.search).has("mockvisit");

export const MOCK_PREV_HEAD = "9c1e5d7b3a2f4e6d8c0b1a79583746251f0e9d8c";
/** An old head that "no longer exists": the branch was force-pushed after it was viewed. */
export const MOCK_REWRITTEN_HEAD = "5e0d4c3b2a1f9e8d7c6b5a49382716059e8d7c6b";

const fileId = (path: string) => `file::${path}`;

/** Mock reviews carry deterministic fingerprints, as the backend would. */
export function withMockFingerprints(review: Review): Review {
  return {
    ...review,
    nodes: review.nodes.map((n) => (n.external || (n.status === "unchanged" && !n.impacted) ? n : { ...n, fingerprint: `fp-${n.id}` })),
    otherFiles: review.otherFiles.map((f) => ({ ...f, fingerprint: `fp-${f.path}` })),
    pipelines: review.pipelines.map((p) => (p.definitionFile ? { ...p, definitionFile: { ...p.definitionFile, fingerprint: `fp-${p.definitionFile.path}` } } : p)),
  };
}

const HOUR = 3_600_000;

/** Updated since viewed: staging.orders (the old commit is still around), marts.daily_revenue (history was rewritten), one macro file. */
const UPDATED: { id: string; headSha: string; ago: number }[] = [
  { id: "staging.orders", headSha: MOCK_PREV_HEAD, ago: 5 * HOUR },
  { id: "marts.daily_revenue", headSha: MOCK_REWRITTEN_HEAD, ago: 26 * HOUR },
  { id: fileId("pipelines/ecommerce/macros/refund_helpers.sql"), headSha: MOCK_PREV_HEAD, ago: 5 * HOUR },
];
const VIEWED = ["raw.orders", "raw.refunds", "staging.customers", "staging.refunds", "staging.sessions", "marts.refund_rate", "marketing.spend_daily", fileId("docs/refunds.md")];
/** Changed since the last visit although never viewed (new to the reviewer). */
const CHANGED_UNSEEN = ["marts.order_facts", fileId("Makefile")];

/** The viewed marks and the last-visit snapshot of the scenario; `fingerprints` are the review's current ones. */
export function mockVisitScenario(fingerprints: ReadonlyMap<string, string>, now: number): { viewed: ViewedMap; visit: VisitRecord } {
  const viewed: ViewedMap = {};
  const snapshot: Record<string, string> = Object.fromEntries(fingerprints);
  for (const id of VIEWED) {
    const fp = fingerprints.get(id);
    if (fp !== undefined) viewed[id] = { fingerprint: fp, headSha: MOCK_PREV_HEAD, viewedAt: now - 5 * HOUR };
  }
  for (const u of UPDATED) {
    if (!fingerprints.has(u.id)) continue;
    viewed[u.id] = { fingerprint: `old-${u.id}`, headSha: u.headSha, viewedAt: now - u.ago };
    snapshot[u.id] = `old-${u.id}`;
  }
  for (const id of CHANGED_UNSEEN) if (fingerprints.has(id)) snapshot[id] = `old-${id}`;
  return { viewed, visit: { headSha: MOCK_PREV_HEAD, at: now - 5 * HOUR, fingerprints: snapshot } };
}

export function mockCommits(now: number): CommitInfo[] {
  const c = (sha: string, message: string, author: string, ago: number): CommitInfo => ({ sha: sha.padEnd(40, "0"), shortSha: sha.slice(0, 7), message, author, committedAt: new Date(now - ago).toISOString() });
  return [
    c("b41f7a2", "Net refunds out of daily revenue", "mkaya", 4 * HOUR),
    c("e07c93d", "Address review: keep refund currency", "mkaya", 2 * HOUR),
    c("a8d41e7", "Fix order_facts join after review", "dcelik", 0.4 * HOUR),
  ];
}

/** A plausible small interdiff for one file. */
export function mockInterdiff(path: string): FileDiff {
  const patch = [
    `diff --git a/${path} b/${path}`,
    "index 1111111..3333333 100644",
    `--- a/${path}`,
    `+++ b/${path}`,
    "@@ -14,6 +14,7 @@",
    "   select",
    "     order_id,",
    "-    sum(amount) as total,",
    "+    sum(amount) as gross,",
    "+    sum(coalesce(refunded, 0)) as refunded,",
    "     currency",
    "   from staging.orders",
    "",
  ].join("\n");
  return { path, status: "modified", patch, binary: false, additions: 2, deletions: 1 };
}
