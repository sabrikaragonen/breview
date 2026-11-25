import type { AssetNode, Review } from "../types";
import type { ColumnImpact, ColumnSource, ColumnView, DocIssue } from "../types/columns";

/**
 * Column-level data for the mock review (?mock=1). It covers: added, removed, renamed (probable) and type-changed
 * columns; a breaking chain two levels deep (staging.orders.amount_usd -> marts.daily_revenue.revenue ->
 * marketing.roas.roas); an impacted asset without column use; an asset with unknown lineage (Python); undeclared
 * and undocumented columns with and without an upstream description to suggest.
 */

type Opts = Partial<Omit<ColumnView, "name" | "sources">> & { from?: [string, string][] };

const src = (asset: string, column: string): ColumnSource => ({ nodeId: asset, asset, column });

function col(name: string, o: Opts = {}): ColumnView {
  const { from, ...rest } = o;
  const sources = from?.map(([a, c]) => src(a, c));
  return {
    name,
    type: "",
    description: "",
    primaryKey: false,
    checks: [],
    status: "unchanged",
    declared: true,
    ...(sources ? { sources, passthrough: sources.length === 1 && sources[0]?.column.toLowerCase() === name.toLowerCase() } : {}),
    ...rest,
  };
}

const COLUMNS: Record<string, { lineage: "known" | "unknown"; cols: ColumnView[]; docs?: DocIssue[]; old?: number }> = {
  "raw.orders": {
    lineage: "unknown",
    cols: [
      col("id", { type: "varchar", description: "Shopify order id", primaryKey: true }),
      col("customer_id", { type: "varchar", description: "Buyer, joins to raw.customers" }),
      col("amount", { type: "numeric", description: "Gross order amount in the order currency", status: "modified", changes: [{ field: "type", before: "double", after: "numeric" }] }),
      col("currency", { type: "varchar", description: "ISO 4217 code" }),
      col("discount_code", { type: "varchar", description: "Promo code applied at checkout" }),
      col("created_at", { type: "timestamp", description: "When the order was placed" }),
    ],
  },
  "raw.refunds": {
    lineage: "unknown",
    cols: [
      col("refund_id", { type: "varchar", description: "Shopify refund id", primaryKey: true, status: "added" }),
      col("order_id", { type: "varchar", description: "The refunded order", status: "added" }),
      col("amount", { type: "numeric", description: "Refunded amount in the order currency", status: "added" }),
      col("reason", { type: "varchar", status: "added" }),
    ],
    docs: [{ column: "reason", kind: "missing-description", severity: "warning", reason: "New column: Column has no description." }],
  },
  "staging.orders": {
    lineage: "known",
    old: 3,
    cols: [
      col("order_id", { type: "varchar", description: "Shopify order id", primaryKey: true, from: [["raw.orders", "id"]] }),
      col("customer_id", { type: "varchar", description: "Buyer, joins to raw.customers", from: [["raw.orders", "customer_id"]] }),
      col("amount_usd", { type: "double", description: "Order amount converted to USD", status: "removed", renamedTo: "amount_eur", from: [["raw.orders", "amount"], ["fx.rates", "rate"]] }),
      col("amount_eur", { type: "double", description: "Order amount converted to EUR", status: "added", renamedFrom: "amount_usd", from: [["raw.orders", "amount"], ["fx.rates", "rate"]], passthrough: false }),
      col("discount_code", { type: "varchar", description: "Promo code applied at checkout", status: "removed", from: [["raw.orders", "discount_code"]] }),
      col("status", { type: "varchar", description: "Normalised order status", status: "modified", changes: [{ field: "description", before: "Order status", after: "Normalised order status" }] }),
      col("created_at", { status: "added", declared: false, produced: true, inferredType: "TIMESTAMP", from: [["raw.orders", "created_at"]] }),
      col("region", { status: "added", declared: false, produced: true, inferredType: "VARCHAR", from: [["raw.customers", "region"]] }),
      col("IS_FIRST_ORDER", { status: "added", declared: false, produced: true, inferredType: "BOOLEAN", from: [["raw.orders", "customer_id"], ["raw.orders", "created_at"]], passthrough: false }),
    ],
    docs: [
      { column: "created_at", kind: "undeclared", severity: "info", reason: "Produced by the query but missing from the columns: block. Passes through raw.orders.created_at; inherits from raw.orders.created_at.", suggestion: "When the order was placed", suggestedType: "TIMESTAMP" },
      { column: "region", kind: "undeclared", severity: "info", reason: "Produced by the query but missing from the columns: block. Passes through raw.customers.region, which is undocumented too.", suggestedType: "VARCHAR" },
      { column: "IS_FIRST_ORDER", kind: "undeclared", severity: "warning", reason: "Derived column: Produced by the query but missing from the columns: block.", suggestedType: "BOOLEAN" },
    ],
  },
  "staging.refunds": {
    lineage: "known",
    cols: [
      col("refund_id", { type: "varchar", primaryKey: true, status: "added", from: [["raw.refunds", "refund_id"]] }),
      col("amount_eur", { type: "double", status: "added", from: [["raw.refunds", "amount"], ["fx.rates", "rate"]], passthrough: false }),
      col("reason", { status: "added", declared: false, produced: true, inferredType: "VARCHAR", from: [["raw.refunds", "reason"]] }),
    ],
    docs: [
      { column: "refund_id", kind: "missing-description", severity: "info", reason: "Column has no description. Passes through raw.refunds.refund_id; inherits from raw.refunds.refund_id.", suggestion: "Shopify refund id" },
      { column: "amount_eur", kind: "missing-description", severity: "warning", reason: "Derived column: Column has no description." },
      { column: "reason", kind: "undeclared", severity: "info", reason: "Produced by the query but missing from the columns: block. Passes through raw.refunds.reason, which is undocumented too.", suggestedType: "VARCHAR" },
    ],
  },
  "staging.customers": {
    lineage: "known",
    old: 2,
    cols: [
      col("customer_id", { type: "varchar", description: "Customer key", primaryKey: true, from: [["raw.customers", "id"]], passthrough: false }),
      col("email", { type: "varchar", description: "Lower-cased email", from: [["raw.customers", "email"]], passthrough: false }),
      col("region", { type: "varchar", from: [["raw.customers", "region"]] }),
    ],
  },
  "marts.daily_revenue": {
    lineage: "known",
    old: 1,
    cols: [
      col("day", { type: "date", description: "Order day (UTC)", from: [["staging.orders", "created_at"]], passthrough: false }),
      col("revenue", { type: "double", description: "Revenue in USD", from: [["staging.orders", "amount_usd"]], passthrough: false }),
      col("refunds", { type: "double", description: "Refunded amount", status: "added", from: [["staging.refunds", "amount_eur"]], passthrough: false }),
      col("net_revenue", { status: "added", from: [["staging.orders", "amount_usd"], ["staging.refunds", "amount_eur"]], passthrough: false }),
    ],
    docs: [
      { column: "net_revenue", kind: "missing-description", severity: "warning", reason: "Derived column: Column has no description." },
      { column: "net_revenue", kind: "missing-type", severity: "warning", reason: "Column has no type." },
    ],
  },
  "marts.order_facts": {
    lineage: "known",
    cols: [
      col("order_id", { type: "varchar", description: "Shopify order id", primaryKey: true, from: [["staging.orders", "order_id"]] }),
      col("discount_code", { type: "varchar", description: "Promo code", from: [["staging.orders", "discount_code"]] }),
      col("total", { type: "double", description: "Order total in USD", from: [["staging.orders", "amount_usd"]], passthrough: false }),
    ],
  },
  "marts.exec_dashboard": {
    lineage: "unknown",
    cols: [col("revenue", { type: "double", description: "Headline revenue" }), col("ltv", { type: "double", description: "Customer lifetime value" })],
  },
  "marts.customer_ltv": {
    lineage: "known",
    cols: [
      col("customer_id", { type: "varchar", from: [["staging.orders", "customer_id"]] }),
      col("orders", { type: "bigint", from: [["staging.orders", "order_id"]], passthrough: false }),
    ],
  },
  "marts.cohort_retention": {
    lineage: "known",
    cols: [col("cohort", { type: "date", from: [["marts.customer_ltv", "customer_id"]], passthrough: false }), col("retained", { type: "double", from: [["marts.customer_ltv", "orders"]], passthrough: false })],
  },
  "marts.attribution": {
    lineage: "known",
    cols: [col("channel", { type: "varchar", from: [["staging.sessions", "channel"]] }), col("attributed_revenue", { type: "double", from: [["marts.order_facts", "total"]], passthrough: false })],
  },
  "marketing.spend_daily": {
    lineage: "known",
    cols: [
      col("day", { type: "date", from: [["marketing.campaigns", "day"]] }),
      col("spend", { type: "double", description: "Ad spend in USD", from: [["marketing.campaigns", "spend"]] }),
      col("cpc", { type: "double", description: "Cost per click", status: "removed", from: [["marketing.campaigns", "cpc"]] }),
    ],
  },
  "marketing.roas": {
    lineage: "known",
    cols: [
      col("day", { type: "date", from: [["marts.daily_revenue", "day"]] }),
      col("roas", { type: "double", description: "Revenue / spend", from: [["marts.daily_revenue", "revenue"], ["marketing.spend_daily", "spend"]], passthrough: false }),
    ],
  },
  "marketing.channel_mix": {
    lineage: "known",
    cols: [col("channel", { type: "varchar", from: [["marketing.spend_daily", "day"]], passthrough: false }), col("share", { type: "double", from: [["marketing.spend_daily", "spend"]], passthrough: false })],
  },
  "staging.legacy_coupons": { lineage: "known", cols: [col("code", { type: "varchar", status: "removed" }), col("discount", { type: "double", status: "removed" })] },
  "marts.coupon_usage": { lineage: "known", cols: [col("code", { type: "varchar", status: "removed" }), col("uses", { type: "bigint", status: "removed" })] },
};

const IMPACTS: ColumnImpact[] = [
  {
    nodeId: "raw.orders",
    column: "amount",
    change: "type-changed",
    before: "double",
    after: "numeric",
    affected: [
      { nodeId: "staging.orders", columns: ["amount_eur"], direct: true },
      { nodeId: "staging.refunds", columns: ["amount_eur"], direct: true },
      { nodeId: "marts.daily_revenue", columns: ["net_revenue", "refunds", "revenue"], direct: false },
      { nodeId: "marketing.roas", columns: ["roas"], direct: false },
    ],
    unverified: ["marts.exec_dashboard"],
  },
  {
    nodeId: "staging.orders",
    column: "amount_usd",
    change: "renamed",
    before: "amount_usd",
    after: "amount_eur",
    probable: true,
    affected: [
      { nodeId: "marts.daily_revenue", columns: ["net_revenue", "revenue"], direct: true },
      { nodeId: "marts.order_facts", columns: ["total"], direct: true },
      { nodeId: "marketing.roas", columns: ["roas"], direct: false },
      { nodeId: "marts.attribution", columns: ["attributed_revenue"], direct: false },
    ],
    unverified: ["marts.exec_dashboard"],
  },
  {
    nodeId: "staging.orders",
    column: "discount_code",
    change: "removed",
    before: "discount_code",
    affected: [{ nodeId: "marts.order_facts", columns: ["discount_code"], direct: true }],
  },
  { nodeId: "marketing.spend_daily", column: "cpc", change: "removed", before: "cpc", affected: [] },
];

/** Adds column-level fields to the nodes of the mock review. */
export function withMockColumns(review: Review): Review {
  const impactedLevel: Record<string, AssetNode["impactLevel"]> = {
    "marts.customer_ltv": "none-detected",
    "marts.cohort_retention": "none-detected",
    "marketing.channel_mix": "none-detected",
  };
  const breaking = new Map<string, { fromNodeId: string; column: string; change: ColumnImpact["change"] }[]>();
  for (const i of IMPACTS) {
    for (const a of i.affected) breaking.set(a.nodeId, [...(breaking.get(a.nodeId) ?? []), { fromNodeId: i.nodeId, column: i.column, change: i.change }]);
  }
  const nodes = review.nodes.map((n): AssetNode => {
    const c = COLUMNS[n.id];
    const reasons = breaking.get(n.id);
    const level: AssetNode["impactLevel"] | undefined = n.impacted && n.status === "unchanged" ? (reasons ? "column" : impactedLevel[n.id] ?? "unknown") : undefined;
    return {
      ...n,
      ...(c ? { columns: c.cols, columnLineage: c.lineage, ...(c.docs ? { docIssues: c.docs } : {}), ...(c.old ? { preExistingUndocumented: c.old } : {}) } : {}),
      ...(n.external ? {} : c ? {} : { columnLineage: "unknown" as const }),
      ...(reasons ? { breaking: { reasons } } : {}),
      ...(level ? { impactLevel: level } : {}),
    };
  });
  return { ...review, nodes, columnImpacts: IMPACTS, columnLineage: { available: true } };
}
