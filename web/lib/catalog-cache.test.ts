import { afterEach, describe, expect, it, vi } from "vitest";
import { CatalogCache, CATALOG_STALE_MS, catalogKey } from "./catalog-cache";
import type { ArtifactInfo, ArtifactListResponse } from "./types";

const page = (ids: string[] = []): ArtifactListResponse => ({ artifacts: ids.map((artifact_id) => ({ artifact_id, named_slug: "shared" }) as ArtifactInfo), total: -1, has_more: false });
const params = { q: "bookmarked:me", limit: 50 };

afterEach(() => vi.restoreAllMocks());

describe("CatalogCache", () => {
  it("keeps the visible entry stale on full invalidation until a refresh replaces it", async () => {
    const c = new CatalogCache();
    c.seed("a", {}, page(["ordinary"]));
    c.seed("a", params, page(["bookmarked"]));
    c.setVisible("a", params);
    c.invalidateAll();
    expect(c.read("a", {})).toBeUndefined();
    expect(c.read("a", params)?.artifacts[0].artifact_id).toBe("bookmarked");
    const fetcher = vi.fn().mockResolvedValue(page());
    await c.load("a", params, fetcher);
    expect(fetcher).toHaveBeenCalledOnce();
    expect(c.read("a", params)?.artifacts).toEqual([]);
    c.invalidateAll(false);
    expect(c.read("a", params)).toBeUndefined();
  });

  it("invalidates all views and discards pending results after membership changes", async () => {
    const c = new CatalogCache();
    c.seed("a", {}, page(["old"]));
    c.seed("a", params, page(["old"]));
    let resolve!: (value: ArtifactListResponse) => void;
    let signal!: AbortSignal;
    const pending = c.load("a", params, (s) => { signal = s; return new Promise((r) => { resolve = r; }); }, true);
    c.invalidateAll();
    expect(signal.aborted).toBe(true);
    expect(c.read("a", {})).toBeUndefined();
    expect(c.read("a", params)).toBeUndefined();
    resolve(page(["stale"]));
    await pending;
    expect(c.read("a", params)).toBeUndefined();
    await c.load("a", params, async () => page());
    expect(c.read("a", params)?.artifacts).toEqual([]);
  });

  it("retains the visible bookmarked view as stale while dropping off-screen membership", async () => {
    const c = new CatalogCache();
    c.seed("a", params, page(["id"]));
    c.seed("a", { ...params, offset: 50 }, page(["other"]));
    c.setVisible("a", params);
    const finish = c.beginBookmarkMutation("id");
    expect(c.read("a", params)?.artifacts[0].artifact_id).toBe("id");
    expect(c.read("a", { ...params, offset: 50 })).toBeUndefined();
    const fetcher = vi.fn().mockResolvedValue(page());
    await c.load("a", params, fetcher);
    expect(fetcher).not.toHaveBeenCalled();
    finish({ bookmarked: false, count: 0 });
    expect(c.read("a", params)?.artifacts[0].bookmarked).toBe(false);
    await c.load("a", params, fetcher);
    expect(fetcher).toHaveBeenCalledOnce();
    expect(c.read("a", params)?.artifacts).toEqual([]);
  });

  it("canonicalizes keys and bounds cached pages", () => {
    expect(catalogKey({ limit: 50, q: "x" })).toBe(catalogKey({ q: "x", limit: 50 }));
    const c = new CatalogCache(2);
    c.seed("a", {}, page(["original"]));
    c.seed("a", params, page(["bookmarked"]));
    c.seed("a", { q: "third" }, page());
    expect(c.read("a", {})).toBeUndefined();
    expect(c.read("a", params)?.artifacts[0].artifact_id).toBe("bookmarked");
  });

  it("never shares results across users, including late requests", async () => {
    const c = new CatalogCache();
    let resolve!: (value: ArtifactListResponse) => void;
    const pending = c.load("a", params, () => new Promise((r) => { resolve = r; }));
    c.seed("b", params, page(["b"]));
    resolve(page(["a"]));
    await pending;
    expect(c.read("a", params)).toBeUndefined();
    expect(c.read("b", params)?.artifacts[0].artifact_id).toBe("b");
  });

  it("deduplicates prefetches, serves cached rows and revalidates after 30 seconds", async () => {
    const c = new CatalogCache();
    const now = vi.spyOn(Date, "now").mockReturnValue(0);
    const fetcher = vi.fn().mockResolvedValue(page(["first"]));
    const first = c.load("a", params, fetcher);
    expect(c.load("a", params, fetcher)).toBe(first);
    await first;
    await c.load("a", params, fetcher);
    expect(fetcher).toHaveBeenCalledTimes(1);
    now.mockReturnValue(CATALOG_STALE_MS);
    fetcher.mockResolvedValue(page(["new"]));
    const refresh = c.load("a", params, fetcher);
    expect(c.read("a", params)?.artifacts[0].artifact_id).toBe("first");
    await refresh;
    expect(c.read("a", params)?.artifacts[0].artifact_id).toBe("new");
  });

  it("caches empty successes but not errors, and retries failures", async () => {
    const c = new CatalogCache();
    const fetcher = vi.fn().mockRejectedValueOnce(new Error("offline")).mockResolvedValue(page());
    await expect(c.load("a", params, fetcher)).rejects.toThrow("offline");
    expect(c.read("a", params)).toBeUndefined();
    await c.load("a", params, fetcher);
    expect(c.read("a", params)?.artifacts).toEqual([]);
  });

  it("invalidates membership before and after mutations and rejects late prefetches", async () => {
    const c = new CatalogCache();
    c.seed("a", {}, page(["id"]));
    c.seed("a", params, page(["id"]));
    let resolve!: (value: ArtifactListResponse) => void;
    let signal!: AbortSignal;
    const pending = c.load("a", params, (s) => { signal = s; return new Promise((r) => { resolve = r; }); }, true);
    const finish = c.beginBookmarkMutation("id");
    expect(signal.aborted).toBe(true);
    expect(c.read("a", params)).toBeUndefined();
    expect(c.read("a", {})?.artifacts).toHaveLength(1);
    const fetcher = vi.fn().mockResolvedValue(page());
    await c.load("a", params, fetcher);
    expect(fetcher).not.toHaveBeenCalled();
    resolve(page(["stale"]));
    await pending;
    expect(c.read("a", params)).toBeUndefined();
    finish({ count: 0, bookmarked: false });
    expect(c.read("a", {})?.artifacts[0].bookmarked).toBe(false);
    await c.load("a", params, fetcher);
    expect(c.read("a", params)?.artifacts).toEqual([]);
  });

  it("waits for overlapping mutations, including a failed mutation", async () => {
    const c = new CatalogCache();
    c.seed("a", {}, page());
    const finishA = c.beginBookmarkMutation("a");
    const finishB = c.beginBookmarkMutation("b");
    const fetcher = vi.fn().mockResolvedValue(page());
    finishA();
    await c.load("a", params, fetcher);
    expect(fetcher).not.toHaveBeenCalled();
    finishB();
    await c.load("a", params, fetcher);
    expect(fetcher).toHaveBeenCalledOnce();
  });
});
