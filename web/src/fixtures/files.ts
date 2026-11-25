import type { FileDiff, Review } from "../types";

type Status = FileDiff["status"];

const header = (path: string, old: string, status: Status): string[] => [
  `diff --git a/${old} b/${path}`,
  ...(status === "added" ? ["new file mode 100644"] : status === "removed" ? ["deleted file mode 100644"] : []),
  ...(status === "renamed" ? [`similarity index 90%`, `rename from ${old}`, `rename to ${path}`] : []),
];

/** A small unified diff: `ctx` lines around `del` and `add` lines, starting at line `start`. */
function patchOf(path: string, status: Status, del: string[], add: string[], ctx: string[] = [], oldPath?: string, start = 1): string {
  const old = oldPath ?? path;
  const head = ctx.slice(0, Math.ceil(ctx.length / 2));
  const tail = ctx.slice(head.length);
  const oldCount = head.length + del.length + tail.length;
  const newCount = head.length + add.length + tail.length;
  const lines = [
    ...header(path, old, status),
    "index 1111111..2222222 100644",
    status === "added" ? "--- /dev/null" : `--- a/${old}`,
    status === "removed" ? "+++ /dev/null" : `+++ b/${path}`,
    `@@ -${status === "added" ? 0 : start},${status === "added" ? 0 : oldCount} +${status === "removed" ? 0 : start},${status === "removed" ? 0 : newCount} @@`,
    ...head.map((l) => ` ${l}`),
    ...del.map((l) => `-${l}`),
    ...add.map((l) => `+${l}`),
    ...tail.map((l) => ` ${l}`),
  ];
  return `${lines.join("\n")}\n`;
}

function file(path: string, status: Status, del: string[], add: string[], ctx: string[] = [], oldPath?: string, start = 1): FileDiff {
  return { path, ...(oldPath ? { oldPath } : {}), status, patch: patchOf(path, status, del, add, ctx, oldPath, start), binary: false, additions: add.length, deletions: del.length };
}

const MOCK_FILES: FileDiff[] = [
  // inside the ecommerce pipeline directory
  file("pipelines/ecommerce/macros/currency.sql", "added", [], ["{% macro to_usd(amount, currency) -%}", "  {{ amount }} * (select rate from fx.rates where code = {{ currency }})", "{%- endmacro %}"]),
  file("pipelines/ecommerce/macros/refund_helpers.sql", "modified", ["{% macro net_of_refunds(gross) -%}", "  {{ gross }}"], ["{% macro net_of_refunds(gross, refunded) -%}", "  {{ gross }} - coalesce({{ refunded }}, 0)"], ["-- helpers shared by the revenue marts", "", "{%- endmacro %}"]),
  file("pipelines/ecommerce/requirements.txt", "modified", ["pandas==2.1.0"], ["pandas==2.2.2", "pyarrow==16.1.0"], ["requests==2.31.0"]),
  file("pipelines/ecommerce/README.md", "modified", [], ["", "Refund data lands in `raw.refunds` once an hour."], ["# ecommerce pipeline"]),
  // a file moved from the repository root into the pipeline: classified by its new path
  file("pipelines/ecommerce/macros/fx.sql", "renamed", ["select 1 as placeholder"], ["select 1 as fx_placeholder"], [], "macros/fx.sql"),
  // inside the marketing pipeline
  file("pipelines/marketing/macros/utm.sql", "added", [], ["{% macro utm(col) -%}", "  regexp_extract({{ col }}, r'utm_source=([^&]+)')", "{%- endmacro %}"]),
  // a path that only shares a prefix with a pipeline directory: not inside it
  file("pipelines/ecommerce-archive/README.md", "modified", ["Archived."], ["Archived. Superseded by pipelines/ecommerce."]),
  // everything else
  file("Makefile", "modified", ["lint:", "\tbruin validate ."], ["lint:", "\tbruin validate . --fail-on-warnings"], ["PHONY: lint"]),
  file(".gitignore", "modified", [], [".bruin.cache/"], [".env"]),
  file(".github/CODEOWNERS", "modified", ["pipelines/ @acme/data"], ["pipelines/ @acme/data", "pipelines/ecommerce/ @acme/revenue"]),
  file("docs/refunds.md", "added", [], ["# Refunds", "", "Refunds are netted out of daily revenue.", "", "See `marts.refund_rate`."]),
  file("docs/adr/0007-refund-netting.md", "added", [], ["# 7. Net refunds in the daily revenue mart", "", "Status: accepted"]),
  { path: "docs/img/lineage.png", status: "added", patch: "", binary: true, additions: 0, deletions: 0 },
  file("scripts/backfill_refunds.sh", "renamed", ["bq query < sql/backfill.sql"], ["bq query --use_legacy_sql=false < sql/backfill.sql"], ["#!/usr/bin/env bash"], "scripts/backfill.sh"),
  file("scripts/seed.py", "removed", ["print('seeding')", "seed()"], []),
  // a mode change: no textual patch
  { path: "scripts/run_checks.sh", status: "modified", patch: "", binary: false, additions: 0, deletions: 0 },
  file("infra/terraform/bigquery.tf", "modified", ['  location = "US"'], ['  location = "EU"'], ['resource "google_bigquery_dataset" "marts" {', "}"]),
  file("infra/terraform/variables.tf", "added", [], ['variable "project" {', "  type = string", "}"]),
];

/** Replaces the fixture's tiny workflow patch with one whose lines cover the inline thread that is anchored on line 15. */
const WORKFLOW = file(".github/workflows/bruin.yml", "modified", ["      - run: bruin validate ."], ["      - run: bruin validate . --fail-on-warnings", "      - run: bruin run --downstream --tag refunds", "        env:", "          BRUIN_ENV: ci"], ["      - uses: actions/checkout@v4"], undefined, 12);

/** Adds pipeline-internal files, a changed pipeline.yml for the marketing pipeline, root files and several top-level directories. */
export function withMockFiles(review: Review): Review {
  const have = new Set(review.otherFiles.map((f) => f.path));
  const others = review.otherFiles.map((f) => (f.path === WORKFLOW.path ? WORKFLOW : f));
  const extra = MOCK_FILES.filter((f) => !have.has(f.path));
  let newDefinitions = 0;
  const pipelines = review.pipelines.map((p) => {
    if (p.id !== "pipelines/marketing" || p.definitionFile) return p;
    newDefinitions++;
    return { ...p, definitionFile: file("pipelines/marketing/pipeline.yml", "modified", ["schedule: daily"], ["schedule: hourly", "retries: 2"], ["name: marketing"]) };
  });
  const otherFiles = [...others, ...extra];
  return { ...review, pipelines, otherFiles, summary: { ...review.summary, filesChanged: review.summary.filesChanged + extra.length + newDefinitions } };
}

const SPLIT: [string, number, string[]][] = [
  ["src", 90, ["api", "core", "jobs", "models", "util"]],
  ["tests", 70, ["unit", "integration", "fixtures"]],
  ["docs", 45, ["guides", "reference", "adr"]],
  ["infra", 30, ["terraform", "k8s"]],
  ["scripts", 25, ["ops"]],
  [".github", 14, ["workflows"]],
  ["config", 12, ["env"]],
  ["(root)", 8, []],
  ["vendor", 6, ["lib"]],
];
const EXT = ["py", "go", "md", "yml", "json", "sql", "tf", "sh"];
const STATUSES: Status[] = ["modified", "modified", "added", "modified", "removed", "modified", "renamed", "modified", "added"];

/** The default mock plus 300 generated files across nine top-level directories (`?mock=manyfiles`). Deterministic. */
export function withManyFiles(review: Review, total = 300): Review {
  const base = withMockFiles(review);
  const have = new Set(base.otherFiles.map((f) => f.path));
  const gen: FileDiff[] = [];
  let n = 0;
  for (const [dir, count, subs] of SPLIT) {
    for (let i = 0; i < count && gen.length < total; i++) {
      const sub = subs.length ? subs[i % subs.length] : "";
      const name = `${["handler", "client", "index", "schema", "notes", "setup", "worker", "config"][n % 8]}_${String(n).padStart(3, "0")}.${EXT[n % EXT.length]}`;
      const path = dir === "(root)" ? name : `${dir}/${sub}/${name}`.replace("//", "/");
      n++;
      if (have.has(path)) continue;
      const status = STATUSES[n % STATUSES.length] ?? "modified";
      const oldPath = status === "renamed" ? path.replace(/_(\d+)\./, "_old_$1.") : undefined;
      gen.push(file(path, status, status === "added" ? [] : ["old line"], status === "removed" ? [] : [`new line ${n}`, "another line"], ["context"], oldPath));
    }
  }
  return { ...base, otherFiles: [...base.otherFiles, ...gen], summary: { ...base.summary, filesChanged: base.summary.filesChanged + gen.length } };
}
