import type { PRRef } from "../types";

export const refKey = (ref: PRRef | null): string => (ref ? `${ref.repo}#${ref.number}` : "local");

/** Small insertion-ordered LRU: the most recently used key is last. */
class Lru<V> {
  private readonly map = new Map<string, V>();
  constructor(private readonly capacity: number) {}
  get(key: string): V | undefined {
    const v = this.map.get(key);
    if (v === undefined) return undefined;
    this.map.delete(key);
    this.map.set(key, v);
    return v;
  }
  peek(key: string): V | undefined {
    return this.map.get(key);
  }
  set(key: string, v: V): void {
    this.map.delete(key);
    this.map.set(key, v);
    while (this.map.size > this.capacity) {
      const oldest = this.map.keys().next();
      if (oldest.done) break;
      this.map.delete(oldest.value);
    }
  }
  delete(key: string): void {
    this.map.delete(key);
  }
  keys(): string[] {
    return [...this.map.keys()];
  }
}

export interface ReviewCacheOptions {
  /** reviews the user actually opened (default 5) */
  capacity?: number;
  /** reviews only prefetched on hover; kept apart so hovering a long list cannot evict opened ones (default 4) */
  prefetchCapacity?: number;
  /** concurrent background prefetches (default 2) */
  maxInFlight?: number;
  /** prefetches waiting for a slot; the oldest is dropped beyond this (default 4) */
  maxQueued?: number;
}

/**
 * In-memory client cache of resolved reviews. Opened reviews live in a 5-entry LRU; prefetched ones in a separate
 * small LRU and are promoted when opened. Prefetches are deduplicated, capped at `maxInFlight` and never aborted.
 */
export class ReviewCache<V> {
  private readonly opened: Lru<V>;
  private readonly prefetched: Lru<V>;
  private readonly flying = new Map<string, Promise<V>>();
  private queue: { key: string; run: () => Promise<V> }[] = [];
  private readonly maxInFlight: number;
  private readonly maxQueued: number;
  private active = 0;

  constructor(o: ReviewCacheOptions = {}) {
    this.opened = new Lru(o.capacity ?? 5);
    this.prefetched = new Lru(o.prefetchCapacity ?? 4);
    this.maxInFlight = o.maxInFlight ?? 2;
    this.maxQueued = o.maxQueued ?? 4;
  }

  /** The cached value, if any. Marks it as recently used. */
  get(key: string): V | undefined {
    return this.opened.get(key) ?? this.prefetched.get(key);
  }

  /** Stores a review the user opened (also what a revalidation refreshes). */
  keep(key: string, v: V): void {
    this.prefetched.delete(key);
    this.opened.set(key, v);
  }

  /** The promise of a background prefetch that has not settled yet. */
  inflight(key: string): Promise<V> | undefined {
    return this.flying.get(key);
  }

  /** Opened keys, least recently used first. */
  openedKeys(): string[] {
    return this.opened.keys();
  }

  get activeCount(): number {
    return this.active;
  }
  get queuedCount(): number {
    return this.queue.length;
  }

  /** Starts `run` in the background unless that key is cached, running or queued. */
  prefetch(key: string, run: () => Promise<V>): void {
    if (this.opened.peek(key) !== undefined || this.prefetched.peek(key) !== undefined) return;
    if (this.flying.has(key) || this.queue.some((q) => q.key === key)) return;
    this.queue.push({ key, run });
    if (this.queue.length > this.maxQueued) this.queue.shift();
    this.pump();
  }

  private pump(): void {
    while (this.active < this.maxInFlight) {
      const next = this.queue.shift();
      if (!next) return;
      this.active++;
      const p = next.run();
      this.flying.set(next.key, p);
      const done = () => {
        this.active--;
        this.flying.delete(next.key);
        this.pump();
      };
      p.then(
        (v) => {
          // an opened copy (possibly newer) wins over a prefetched one
          if (this.opened.peek(next.key) === undefined) this.prefetched.set(next.key, v);
          done();
        },
        done,
      );
    }
  }
}
