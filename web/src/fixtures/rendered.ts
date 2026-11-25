import type { AssetNode, Review } from "../types";
import type { Rendered } from "../types/rendered";

const WINDOW = { startDate: "2024-01-01 00:00:00", endDate: "2024-01-01 23:59:59.999999" };

/** A unified diff of one file from hunk lines that start with " ", "-" or "+". Counts come from the lines. */
function patch(path: string, oldStart: number, lines: string[]): { patch: string; additions: number; deletions: number } {
  const del = lines.filter((l) => l.startsWith("-")).length;
  const add = lines.filter((l) => l.startsWith("+")).length;
  const ctx = lines.length - del - add;
  const text = [`diff --git a/${path} b/${path}`, `--- a/${path}`, `+++ b/${path}`, `@@ -${oldStart},${ctx + del} +${oldStart},${ctx + add} @@`, ...lines].join("\n");
  return { patch: `${text}\n`, additions: add, deletions: del };
}

const MACRO = "pipelines/ecommerce/macros/refund_helpers.sql";
const MARKETING_YML = "pipelines/marketing/pipeline.yml";

/**
 * Mock rendered diffs: a macro change that alters two untouched assets (plus one that a changed pipeline.yml alters), a
 * modified asset whose rendered diff is larger than its source diff, one with the same size, a render error on head and a skipped
 * Python asset. Returns a new review with the summary adjusted like the backend does.
 */
export function withMockRendered(review: Review): Review {
  const dailyRevenue = "pipelines/ecommerce/assets/marts/daily_revenue.sql";
  const orders = "pipelines/ecommerce/assets/staging/orders.sql";
  const perf = "pipelines/ecommerce/assets/marts/product_performance.sql";
  const cohort = "pipelines/ecommerce/assets/marts/cohort_retention.sql";
  const fx = "pipelines/marketing/assets/fx_normalised.sql";

  const rendered: Record<string, Rendered> = {
    "marts.product_performance": {
      status: "changed",
      sourceChanged: false,
      causes: [MACRO],
      ...patch(perf, 9, [
        " SELECT",
        "   p.product_id,",
        "-  SUM(i.net_of_refunds) AS net_revenue,",
        "+  SUM(i.gross - coalesce(i.refunded, 0)) AS net_revenue,",
        "   COUNT(DISTINCT i.order_id) AS orders",
        " FROM staging.order_items i",
      ]),
      statement: {
        status: "changed",
        ...patch(perf, 1, [
          " CREATE OR REPLACE TABLE marts.product_performance AS",
          "-SELECT p.product_id, SUM(i.net_of_refunds) AS net_revenue,",
          "+SELECT p.product_id, SUM(i.gross - coalesce(i.refunded, 0)) AS net_revenue,",
        ]),
      },
      ...WINDOW,
    },
    "marts.cohort_retention": {
      status: "changed",
      sourceChanged: false,
      causes: [MACRO],
      ...patch(cohort, 6, [
        "   cohort_month,",
        "-  revenue_30d AS revenue_after_refunds,",
        "+  revenue_30d - coalesce(refunded_30d, 0) AS revenue_after_refunds,",
        "   customers",
        " FROM staging.customers",
      ]),
      ...WINDOW,
    },
    "marketing.fx_normalised": {
      status: "changed",
      sourceChanged: false,
      causes: [MARKETING_YML],
      ...patch(fx, 4, [
        " SELECT date, channel,",
        "-  spend * 1.0 AS spend_usd",
        "+  spend * 1.08 AS spend_usd",
        " FROM marketing.spend_daily",
      ]),
      ...WINDOW,
    },
    // the macro is expanded in the query, so the rendered diff is bigger than the source diff
    "marts.daily_revenue": {
      status: "changed",
      sourceChanged: true,
      ...patch(dailyRevenue, 22, [
        " WITH refunds AS (",
        "+  SELECT order_date, SUM(refund_amount_usd) AS refunds",
        "+  FROM staging.refunds",
        "+  GROUP BY 1",
        "+)",
        " SELECT",
        "   o.order_date,",
        "-  SUM(o.gross_amount) AS revenue,",
        "-  SUM(c.discount_amount) AS discounts",
        "+  SUM(",
        "+    CASE WHEN r.refunds IS NULL THEN o.gross_amount_usd",
        "+         ELSE o.gross_amount_usd - r.refunds",
        "+    END",
        "+  ) AS revenue,",
        "+  coalesce(MAX(r.refunds), 0) AS refunds",
        " FROM staging.orders o",
        "-LEFT JOIN staging.legacy_coupons c USING (order_id)",
        "+LEFT JOIN refunds r USING (order_date)",
        " WHERE o.order_date BETWEEN '2024-01-01' AND '2024-01-01'",
        "+  AND o.gross_amount_usd - coalesce(r.refunds, 0) >= 0",
        " GROUP BY 1",
      ]),
      statement: {
        status: "changed",
        ...patch(dailyRevenue, 1, [
          " CREATE OR REPLACE TABLE marts.daily_revenue AS",
          "+WITH refunds AS (",
          "+  SELECT order_date, SUM(refund_amount_usd) AS refunds",
          "+  FROM staging.refunds",
          "+  GROUP BY 1",
          "+)",
          " SELECT",
          "   o.order_date,",
          "-  SUM(o.gross_amount) AS revenue,",
          "+  SUM(o.gross_amount_usd - coalesce(r.refunds, 0)) AS revenue,",
        ]),
      },
      ...WINDOW,
    },
    // the source diff and the rendered diff are the same size: no badge on the card
    "staging.orders": {
      status: "changed",
      sourceChanged: true,
      ...patch(orders, 15, [
        "   o.customer_id,",
        "   SUM(i.quantity * i.unit_price) AS gross_amount,",
        "+  SUM(i.quantity * i.unit_price) * COALESCE(fx.rate_to_usd, 1) AS gross_amount_usd,",
        "   o.currency",
        " FROM raw.orders o",
        " JOIN raw.order_items i ON i.order_id = o.id",
        "+LEFT JOIN fx.rates fx ON fx.currency = o.currency AND fx.rate_date = DATE(o.created_at)",
        " WHERE DATE(o.created_at) BETWEEN '2024-01-01' AND '2024-01-01'",
        "-GROUP BY 1, 2, 3, 5",
        "+GROUP BY o.id, o.customer_id, DATE(o.created_at), o.currency, fx.rate_to_usd",
      ]),
      ...WINDOW,
    },
    // only the definition changed: the rendered query is identical
    "staging.customers": { status: "same", sourceChanged: true, ...WINDOW },
    "marts.order_facts": {
      status: "error",
      sourceChanged: true,
      error: { head: "could not render file while extracting the queries from the whole file: 'to_usd' is not callable, make sure it is a defined macro or function" },
      ...WINDOW,
    },
    "marts.exec_dashboard": { status: "skipped", sourceChanged: true, note: "not a SQL asset (python): nothing to render" },
  };

  let impactedDrop = 0;
  const nodes: AssetNode[] = review.nodes.map((n) => {
    const r = rendered[n.name];
    if (!r) return n;
    const only = r.status === "changed" && !r.sourceChanged && n.status === "unchanged";
    if (only && n.impacted) impactedDrop++;
    return only ? { ...n, impacted: false, rendered: r, renderedOnly: true, fingerprint: `fp-${n.id}` } : { ...n, rendered: r };
  });
  const renderedOnly = nodes.filter((n) => n.renderedOnly).length;
  return {
    ...review,
    nodes,
    summary: { ...review.summary, assets: { ...review.summary.assets, impacted: review.summary.assets.impacted - impactedDrop, renderedOnly } },
  };
}
