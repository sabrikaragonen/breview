import type { AssetNode, Edge, Review } from "../types";

/** Deterministic synthetic review used for performance testing (?mock=big). */
export function createBigReview(count: number): Review {
  let seed = 42;
  const rnd = () => ((seed = (seed * 1664525 + 1013904223) % 4294967296) / 4294967296);
  const pipes = ["pipelines/core", "pipelines/finance", "pipelines/growth", "pipelines/product"];
  const nodes: AssetNode[] = [];
  const edges: Edge[] = [];
  const layers = 14;
  const perLayer = Math.ceil(count / layers);
  for (let i = 0; i < count; i++) {
    const layer = Math.floor(i / perLayer);
    const r = rnd();
    const status = r < 0.04 ? "modified" : r < 0.06 ? "added" : r < 0.07 ? "removed" : "unchanged";
    const pipelineId = pipes[Math.min(pipes.length - 1, Math.floor(((i % perLayer) / perLayer) * pipes.length))] ?? null;
    nodes.push({
      id: `l${layer}.asset_${i}`, name: `l${layer}.asset_${i}`, pipelineId, type: layer === 0 ? "ingestr" : "bq.sql",
      status, impacted: false, external: false, files: [],
    });
  }
  nodes.forEach((n, i) => {
    const layer = Math.floor(i / perLayer);
    if (layer === 0) return;
    const deps = 1 + Math.floor(rnd() * 2);
    for (let d = 0; d < deps; d++) {
      const band = Math.floor(((i % perLayer) / perLayer) * pipes.length);
      const bandSize = Math.ceil(perLayer / pipes.length);
      const j = rnd() < 0.85
        ? (layer - 1) * perLayer + Math.min(perLayer - 1, band * bandSize + Math.floor(rnd() * bandSize))
        : (layer - 1) * perLayer + Math.floor(rnd() * perLayer);
      const s = nodes[j];
      if (s && !edges.some((e) => e.source === s.id && e.target === n.id))
        edges.push({ id: `${s.id}->${n.id}`, source: s.id, target: n.id, status: "unchanged" });
    }
  });
  const down = new Map<string, string[]>();
  for (const e of edges) down.set(e.source, [...(down.get(e.source) ?? []), e.target]);
  const stack = nodes.filter((n) => n.status !== "unchanged").map((n) => n.id);
  const seen = new Set<string>();
  while (stack.length) {
    const id = stack.pop();
    if (id === undefined) break;
    for (const t of down.get(id) ?? []) if (!seen.has(t)) { seen.add(t); stack.push(t); }
  }
  for (const n of nodes) n.impacted = n.status === "unchanged" && seen.has(n.id);
  return {
    pr: { number: 1, title: "Synthetic stress test", url: "https://example.com", author: "bot", repo: "acme/big", state: "open", body: "", baseRef: "main", headRef: "big", baseSha: "a", headSha: "b", mergeBaseSha: "a" },
    summary: { assets: { added: nodes.filter((n) => n.status === "added").length, removed: nodes.filter((n) => n.status === "removed").length, modified: nodes.filter((n) => n.status === "modified").length, impacted: nodes.filter((n) => n.impacted).length }, filesChanged: 0 },
    pipelines: pipes.map((p) => ({ id: p, name: p.split("/")[1] ?? p, path: p, status: "modified" })),
    nodes, edges, otherFiles: [],
  };
}
