import type { AIJob, AIProviders, AIScope, AISummary } from "../types/ai";

/**
 * The mock AI backend (`?mock`): jobs live in memory and their state is a pure function of the time since they started,
 * so polling needs no timers. `?mockai=` picks the scenario: error | slow | unparseable | none (no CLI installed).
 * Ids are those of fixtures/review.json.
 */

export type MockAIScenario = "ok" | "error" | "slow" | "unparseable" | "none";

export function mockAIScenario(search: string): MockAIScenario {
  const v = new URLSearchParams(search).get("mockai");
  return v === "error" || v === "slow" || v === "unparseable" || v === "none" ? v : "ok";
}

export function mockProviders(scenario: MockAIScenario): AIProviders {
  const on = scenario !== "none";
  return {
    providers: [
      { id: "claude", name: "Claude Code", command: "claude", available: on, version: on ? "2.1.332 (Claude Code)" : undefined },
      { id: "codex", name: "Codex", command: "codex", available: on, version: on ? "codex-cli 0.169.0" : undefined },
    ],
    default: on ? "claude" : "",
  };
}

const RUN_MS: Record<MockAIScenario, number> = { ok: 6500, slow: 30000, error: 3000, unparseable: 4000, none: 0 };

const OVERVIEW =
  "Adds a `raw.refunds` source and flows it through `staging.refunds` into a new `marts.refund_rate` mart, and subtracts refunds from `marts.daily_revenue` and `marts.order_facts`. It also drops the legacy coupons models. Revenue numbers will go down for every day that has refunds.";

const PR_RESULT: Omit<AISummary, "scope" | "provider" | "headSha" | "generatedAt" | "durationMs"> = {
  overview: OVERVIEW,
  riskLevel: "medium",
  risks: [
    { title: "Revenue totals change", detail: "`marts.daily_revenue` now nets out refunds, so every downstream dashboard shows lower numbers than yesterday. Check that `marts.exec_dashboard` is meant to follow.", nodeIds: ["marts.daily_revenue", "marts.exec_dashboard"] },
    { title: "Refunds are joined on a non-unique key", detail: "`staging.refunds` joins on `order_id` only. If an order has several refund rows the join in `marts.order_facts` will fan out and double count.", nodeIds: ["staging.refunds", "marts.order_facts"] },
    { title: "Removing coupons breaks readers", detail: "`marts.coupon_usage` is deleted together with `staging.legacy_coupons`. Nothing in this PR shows that no report still reads it.", nodeIds: ["staging.legacy_coupons", "marts.coupon_usage"] },
  ],
  reviewOrder: [
    { nodeId: "raw.refunds", why: "New source: confirm the columns and the freshness check." },
    { nodeId: "staging.refunds", why: "The join key is decided here." },
    { nodeId: "marts.order_facts", why: "Where a fan-out would show up first." },
    { nodeId: "marts.daily_revenue", why: "The number everyone looks at." },
    { nodeId: "marts.refund_rate", why: "New mart built on the above." },
    { nodeId: "staging.legacy_coupons", why: "Removal: check for readers." },
  ],
  questions: [
    { text: "Can one order have more than one refund row? If so, how does `marts.order_facts` avoid counting the order twice?", nodeId: "marts.order_facts" },
    { text: "Is the drop in `daily_revenue` expected by finance, and should the release notes mention it?", nodeId: "marts.daily_revenue" },
    { text: "Who still reads `marts.coupon_usage`?" },
  ],
  perNode: {
    "raw.refunds": "New ingestr source for the refunds table.",
    "staging.refunds": "Cleans refunds and renames `amount` to `refund_amount`.",
    "marts.daily_revenue": "Subtracts refunds from gross revenue per day.",
  },
  omitted: ["code diff of pipelines/marts/assets/order_facts.sql: cut, only the first 8000 of 21390 bytes shown", "3 other changed files shown by name only or not at all: docs/a.md, docs/b.md, docs/c.md"],
  usage: { inputTokens: 18420, outputTokens: 1260, costUsd: 0.1182 },
};

function nodeResult(nodeId: string): Omit<AISummary, "scope" | "provider" | "headSha" | "generatedAt" | "durationMs"> {
  return {
    overview: `\`${nodeId}\` now reads from the refunds model and subtracts the refunded amount per day.\n\nThe grain stays one row per day, but the revenue column is net instead of gross, so everything downstream that sums it will move. The new left join keeps days without refunds.`,
    riskLevel: "medium",
    risks: [
      { title: "Fan-out on the refund join", detail: "The join is on `order_id` only. Check that the refund model has one row per order.", nodeIds: [] },
      { title: "Net revenue in a column called gross", detail: "The column name did not change but its meaning did. Check the description in the asset definition.", nodeIds: [] },
    ],
    reviewOrder: [],
    questions: [{ text: "Should the column be renamed so that readers notice the change in meaning?", nodeId }],
    omitted: [],
    usage: { inputTokens: 6210, outputTokens: 540, costUsd: 0.041 },
  };
}

interface MockJob {
  id: string;
  key: string;
  scope: AIScope;
  nodeId: string;
  provider: string;
  startedAt: number;
  scenario: MockAIScenario;
  cancelled: boolean;
}

const jobs = new Map<string, MockJob>();
const finished = new Map<string, AISummary>(); // the mock's disk cache
let seq = 0;

const keyOf = (scope: AIScope, nodeId: string, provider: string) => `${scope}|${nodeId}|${provider}`;

function build(job: MockJob, at: number): AISummary {
  const base = job.scope === "pr" ? PR_RESULT : nodeResult(job.nodeId);
  const unparse = job.scenario === "unparseable";
  return {
    ...base,
    ...(unparse
      ? {
          overview: "",
          riskLevel: "" as const,
          risks: [],
          reviewOrder: [],
          questions: [],
          perNode: undefined,
          raw: "Here is my summary of the pull request.\n\n- It adds refunds to the revenue models.\n- It removes the legacy coupons models.\n\nI would look at `marts.daily_revenue` first, because the numbers change.",
        }
      : {}),
    scope: job.scope,
    nodeId: job.scope === "node" ? job.nodeId : undefined,
    provider: job.provider,
    model: job.provider === "claude" ? "claude-sonnet-5-5" : "gpt-5.5",
    headSha: "mockhead",
    generatedAt: new Date(at).toISOString(),
    durationMs: RUN_MS[job.scenario],
  };
}

function view(job: MockJob, now: number): AIJob {
  const head = { jobId: job.id, provider: job.provider, scope: job.scope, nodeId: job.scope === "node" ? job.nodeId : undefined, startedAt: new Date(job.startedAt).toISOString() };
  if (job.cancelled) return { ...head, state: "cancelled", error: "cancelled" };
  const elapsed = now - job.startedAt;
  const total = RUN_MS[job.scenario];
  if (job.scenario === "error" && elapsed >= total) {
    return { ...head, state: "error", error: "Claude Code reported an error: Not logged in · Please run /login" };
  }
  if (elapsed >= total) {
    const result = build(job, job.startedAt + total);
    finished.set(job.key, result);
    return { ...head, state: "done", result };
  }
  const text = job.scope === "pr" ? OVERVIEW : nodeResult(job.nodeId).overview;
  const chars = job.scenario === "unparseable" ? 0 : Math.floor(Math.max(0, elapsed - 1200) / 28);
  return { ...head, state: "running", partial: text.slice(0, chars) };
}

export function mockStart(scenario: MockAIScenario, scope: AIScope, nodeId: string, provider: string, refresh: boolean): AIJob {
  const key = keyOf(scope, nodeId, provider);
  const running = [...jobs.values()].find((j) => j.key === key && !j.cancelled && view(j, Date.now()).state === "running");
  if (running) return view(running, Date.now());
  const cached = finished.get(key);
  const now = Date.now();
  if (cached && !refresh) {
    const job: MockJob = { id: `mock-${++seq}`, key, scope, nodeId, provider, startedAt: now - 1, scenario: "ok", cancelled: false };
    jobs.set(job.id, job);
    return { jobId: job.id, state: "done", provider, scope, nodeId: scope === "node" ? nodeId : undefined, result: { ...cached, cached: true } };
  }
  const job: MockJob = { id: `mock-${++seq}`, key, scope, nodeId, provider, startedAt: now, scenario, cancelled: false };
  jobs.set(job.id, job);
  return view(job, now);
}

export function mockLookup(scope: AIScope, nodeId: string, provider: string): AIJob {
  const key = keyOf(scope, nodeId, provider);
  const running = [...jobs.values()].reverse().find((j) => j.key === key && !j.cancelled && view(j, Date.now()).state === "running");
  if (running) return view(running, Date.now());
  const cached = finished.get(key);
  if (cached) return { state: "done", provider, scope, nodeId: scope === "node" ? nodeId : undefined, result: { ...cached, cached: true } };
  return { state: "none", provider, scope, nodeId: scope === "node" ? nodeId : undefined };
}

export function mockPoll(id: string): AIJob | null {
  const job = jobs.get(id);
  return job ? view(job, Date.now()) : null;
}

export function mockCancel(id: string): AIJob | null {
  const job = jobs.get(id);
  if (!job) return null;
  if (view(job, Date.now()).state === "running") job.cancelled = true;
  return view(job, Date.now());
}
