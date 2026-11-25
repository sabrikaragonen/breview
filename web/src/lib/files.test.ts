import { describe, expect, it } from "vitest";
import type { AssetNode, FileDiff, Pipeline, Thread } from "../types";
import { classifyFiles, collapseFiles, fileId, fileLabel, githubFileUrl, groupByTopDir, isFileId, owningPipeline, pipelineDir, searchFiles, threadsByFile, topLevelGroup, type ChangedFile } from "./files";

const pipe = (path: string, o: Partial<Pipeline> = {}): Pipeline => ({ id: path === "" ? "root" : path, name: path, path, status: "modified", ...o });
const file = (path: string, o: Partial<FileDiff> = {}): FileDiff => ({ path, status: "modified", patch: "", binary: false, additions: 1, deletions: 0, ...o });
const cf = (path: string): ChangedFile => ({ id: fileId(path), path, file: file(path), placement: { kind: "lane", groupKey: "x" } });

describe("ids", () => {
  it("namespaces file ids", () => {
    expect(fileId("a/b.sql")).toBe("file::a/b.sql");
    expect(isFileId("file::a")).toBe(true);
    expect(isFileId("raw.orders")).toBe(false);
  });
});

describe("pipelineDir / owningPipeline", () => {
  it("normalises the root spellings", () => {
    for (const p of ["", ".", "./", " . "]) expect(pipelineDir(p)).toBe("");
    expect(pipelineDir("./pipelines/a/")).toBe("pipelines/a");
  });
  it("does not match a sibling that merely shares a prefix", () => {
    const ps = [pipe("pipelines/a")];
    expect(owningPipeline("pipelines/ab/file.txt", ps)).toBeNull();
    expect(owningPipeline("pipelines/a/file.txt", ps)?.id).toBe("pipelines/a");
    expect(owningPipeline("pipelines/a", ps)).toBeNull();
  });
  it("lets the longest prefix win for nested pipelines", () => {
    const ps = [pipe("pipelines/a"), pipe("pipelines/a/sub"), pipe("pipelines")];
    expect(owningPipeline("pipelines/a/sub/x.sql", ps)?.id).toBe("pipelines/a/sub");
    expect(owningPipeline("pipelines/a/other.sql", ps)?.id).toBe("pipelines/a");
    expect(owningPipeline("pipelines/z.sql", ps)?.id).toBe("pipelines");
  });
  it("treats a pipeline at the repository root as owning every path, but only as a last resort", () => {
    for (const root of ["", "."]) {
      const ps = [pipe(root), pipe("nested")];
      expect(owningPipeline("README.md", ps)?.path).toBe(root);
      expect(owningPipeline(".github/x.yml", ps)?.path).toBe(root);
      expect(owningPipeline("nested/a.txt", ps)?.id).toBe("nested");
    }
  });
});

describe("topLevelGroup / groupByTopDir", () => {
  it("buckets root files under (root)", () => {
    expect(topLevelGroup("README.md")).toEqual({ key: "root", label: "(root)", root: true });
    expect(topLevelGroup(".github/workflows/a.yml").label).toBe(".github");
  });
  it("orders groups by size then name, files by path", () => {
    const g = groupByTopDir(["z/b", "z/a", "docs/1", "docs/2", "a/1", "README.md", "Makefile"].map(cf));
    expect(g.map((x) => [x.label, x.files.length])).toEqual([["(root)", 2], ["docs", 2], ["z", 2], ["a", 1]]);
    expect(g.find((x) => x.label === "z")?.files.map((f) => f.path)).toEqual(["z/a", "z/b"]);
  });
  it("is deterministic regardless of input order", () => {
    const a = groupByTopDir(["b/1", "a/1", "c/1", "c/2"].map(cf));
    const b = groupByTopDir(["c/2", "a/1", "c/1", "b/1"].map(cf));
    expect(a).toEqual(b);
  });
});

describe("classifyFiles", () => {
  const pipelines = [pipe("pipelines/a", { definitionFile: file("pipelines/a/pipeline.yml") }), pipe("pipelines/b")];
  it("separates definitions, in-pipeline files and the lane", () => {
    const c = classifyFiles(pipelines, [file("pipelines/a/macros/m.sql"), file("pipelines/a/requirements.txt"), file("pipelines/ab/x"), file("README.md"), file("docs/a.md"), file("pipelines/b/README.md")]);
    expect(c.definitions.get("pipelines/a")?.path).toBe("pipelines/a/pipeline.yml");
    expect(c.inPipeline.get("pipelines/a")?.map((f) => f.path)).toEqual(["pipelines/a/macros/m.sql", "pipelines/a/requirements.txt"]);
    expect(c.inPipeline.get("pipelines/b")?.map((f) => f.path)).toEqual(["pipelines/b/README.md"]);
    const lanePaths = c.lane.flatMap((g) => g.files.map((f) => f.path));
    expect(lanePaths.slice().sort()).toEqual(["README.md", "docs/a.md", "pipelines/ab/x"]);
    expect(c.all.map((f) => f.path)).toEqual(["pipelines/a/pipeline.yml", "pipelines/a/macros/m.sql", "pipelines/a/requirements.txt", "pipelines/b/README.md", ...lanePaths]);
    expect(c.byId.get(fileId("README.md"))?.placement).toEqual({ kind: "lane", groupKey: "root" });
  });
  it("places a rename by its new path", () => {
    const into = classifyFiles(pipelines, [file("pipelines/a/new.sql", { status: "renamed", oldPath: "scripts/old.sql" })]);
    expect(into.inPipeline.get("pipelines/a")?.[0]?.path).toBe("pipelines/a/new.sql");
    expect(into.lane).toEqual([]);
    const out = classifyFiles(pipelines, [file("scripts/new.sql", { status: "renamed", oldPath: "pipelines/a/old.sql" })]);
    expect(out.inPipeline.size).toBe(0);
    expect(out.lane[0]?.label).toBe("scripts");
  });
  it("keeps a path that appears in both places once, as the definition", () => {
    const c = classifyFiles(pipelines, [file("pipelines/a/pipeline.yml")]);
    expect(c.all).toHaveLength(1);
    expect(c.all[0]?.placement.kind).toBe("definition");
  });
  it("handles a root pipeline: nothing reaches the lane", () => {
    const c = classifyFiles([pipe("."), pipe("nested")], [file("README.md"), file("nested/x.txt")]);
    expect(c.lane).toEqual([]);
    expect(c.inPipeline.get(".")?.map((f) => f.path)).toEqual(["README.md"]);
    expect(c.inPipeline.get("nested")?.map((f) => f.path)).toEqual(["nested/x.txt"]);
  });
});

describe("collapseFiles", () => {
  const xs = Array.from({ length: 13 }, (_, i) => i);
  it("collapses only above 12", () => {
    expect(collapseFiles(xs.slice(0, 12), false)).toEqual({ shown: xs.slice(0, 12), hidden: 0 });
    expect(collapseFiles(xs, false)).toEqual({ shown: xs.slice(0, 11), hidden: 2 });
  });
  it("shows everything once expanded", () => {
    expect(collapseFiles(xs, true)).toEqual({ shown: xs, hidden: 0 });
  });
});

describe("threadsByFile", () => {
  const th = (path: string): Thread => ({ id: path, path, line: 1, startLine: null, side: "RIGHT", isResolved: false, isOutdated: false, diffHunk: "", comments: [] });
  const asset = { id: "a", files: [file("pipelines/a/assets/x.sql")], path: "pipelines/a/assets/x.sql" } as unknown as AssetNode;
  it("maps threads to their file card, by new or old path, and leaves asset paths alone", () => {
    const renamed: ChangedFile = { ...cf("new.txt"), file: file("new.txt", { oldPath: "old.txt", status: "renamed" }) };
    const m = threadsByFile([cf("README.md"), renamed], [asset], [th("README.md"), th("old.txt"), th("pipelines/a/assets/x.sql"), th("nowhere")]);
    expect(m.get(fileId("README.md"))?.length).toBe(1);
    expect(m.get(fileId("new.txt"))?.length).toBe(1);
    expect(m.size).toBe(2);
  });
});

describe("searchFiles / labels / links", () => {
  it("ranks file-name matches first", () => {
    const hits = searchFiles(["docs/readme/a.md", "README.md", "src/x.go"].map(cf), "readme");
    expect(hits.map((f) => f.path)).toEqual(["README.md", "docs/readme/a.md"]);
    expect(searchFiles([cf("a")], "  ")).toEqual([]);
  });
  it("labels renames old → new", () => {
    expect(fileLabel(file("b", { oldPath: "a" }))).toBe("a → b");
    expect(fileLabel(file("b"))).toBe("b");
  });
  it("builds the Files-tab URL only from a pull request URL", async () => {
    const u = await githubFileUrl("https://github.com/acme/repo/pull/12", "a/b.txt");
    expect(u).toMatch(/^https:\/\/github\.com\/acme\/repo\/pull\/12\/files#diff-[0-9a-f]{64}$/);
    expect(await githubFileUrl("https://example.com", "a")).toBeNull();
  });
});
