import { describe, expect, it } from "vitest";
import { ReviewCache } from "./reviewCache";

function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}
const tick = () => new Promise((r) => setTimeout(r, 0));

describe("ReviewCache LRU", () => {
  it("keeps the 5 most recently used opened reviews", () => {
    const c = new ReviewCache<number>();
    for (let i = 1; i <= 5; i++) c.keep(`k${i}`, i);
    expect(c.get("k1")).toBe(1); // touch k1, so k2 is now the oldest
    c.keep("k6", 6);
    expect(c.get("k2")).toBeUndefined();
    expect(c.get("k1")).toBe(1);
    expect(c.openedKeys()).toHaveLength(5);
  });
  it("replaces an existing entry in place", () => {
    const c = new ReviewCache<string>({ capacity: 2 });
    c.keep("a", "old");
    c.keep("b", "b");
    c.keep("a", "new");
    c.keep("c", "c");
    expect(c.get("a")).toBe("new");
    expect(c.get("b")).toBeUndefined();
  });
});

describe("ReviewCache prefetch", () => {
  it("dedupes in-flight prefetches and caches the result", async () => {
    const c = new ReviewCache<string>();
    const d = deferred<string>();
    let runs = 0;
    const run = () => {
      runs++;
      return d.promise;
    };
    c.prefetch("a", run);
    c.prefetch("a", run);
    expect(runs).toBe(1);
    expect(c.inflight("a")).toBeDefined();
    d.resolve("A");
    await tick();
    expect(c.get("a")).toBe("A");
    expect(c.inflight("a")).toBeUndefined();
    c.prefetch("a", run);
    expect(runs).toBe(1); // cached: no second request
  });

  it("runs at most 2 at a time and starts queued ones as slots free", async () => {
    const c = new ReviewCache<string>();
    const ds = [deferred<string>(), deferred<string>(), deferred<string>()];
    const started: string[] = [];
    ["a", "b", "c"].forEach((k, i) =>
      c.prefetch(k, () => {
        started.push(k);
        return ds[i]!.promise;
      }),
    );
    expect(started).toEqual(["a", "b"]);
    expect(c.activeCount).toBe(2);
    expect(c.queuedCount).toBe(1);
    ds[0]!.resolve("A");
    await tick();
    expect(started).toEqual(["a", "b", "c"]);
    expect(c.activeCount).toBe(2);
  });

  it("drops the oldest queued prefetch beyond the queue limit", () => {
    const c = new ReviewCache<string>({ maxInFlight: 1, maxQueued: 2 });
    const started: string[] = [];
    for (const k of ["a", "b", "c", "d"]) c.prefetch(k, () => (started.push(k), new Promise<string>(() => undefined)));
    expect(started).toEqual(["a"]);
    expect(c.queuedCount).toBe(2); // b was dropped; c, d wait
  });

  it("frees the slot when a prefetch fails", async () => {
    const c = new ReviewCache<string>({ maxInFlight: 1 });
    const d = deferred<string>();
    c.prefetch("a", () => d.promise);
    c.prefetch("b", () => Promise.resolve("B"));
    d.reject(new Error("boom"));
    await tick();
    await tick();
    expect(c.get("a")).toBeUndefined();
    expect(c.get("b")).toBe("B");
  });

  it("promotes to opened on keep and does not let prefetches evict opened reviews", async () => {
    const c = new ReviewCache<string>({ capacity: 1, prefetchCapacity: 1 });
    c.keep("open", "O");
    c.prefetch("p1", () => Promise.resolve("1"));
    c.prefetch("p2", () => Promise.resolve("2"));
    await tick();
    await tick();
    expect(c.get("open")).toBe("O");
    expect(c.get("p1")).toBeUndefined();
    expect(c.get("p2")).toBe("2");
    c.keep("p2", "2b");
    expect(c.openedKeys()).toEqual(["p2"]);
  });

  it("does not overwrite an opened review with a late prefetch", async () => {
    const c = new ReviewCache<string>();
    const d = deferred<string>();
    c.prefetch("a", () => d.promise);
    c.keep("a", "fresh");
    d.resolve("stale");
    await tick();
    expect(c.get("a")).toBe("fresh");
  });
});
