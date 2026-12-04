// @vitest-environment jsdom

import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, expect, it, vi } from "vitest";
import BookmarkCatalog from "./BookmarkCatalog";
import { listArtifacts } from "@/lib/arti";
import { BOOKMARK_NAVIGATION, bookmarkCatalogCache as cache } from "@/lib/catalog-cache";
import { catalogListParams } from "@/lib/catalog";
import type { ArtifactInfo, ArtifactListResponse, Me } from "@/lib/types";

const nav = vi.hoisted(() => ({ query: "", listeners: new Set<() => void>(), commits: [] as string[][] }));
vi.mock("next/navigation", async () => {
  const { useMemo, useSyncExternalStore } = await import("react");
  return { useSearchParams: () => {
    const query = useSyncExternalStore((fn) => { nav.listeners.add(fn); return () => { nav.listeners.delete(fn); }; }, () => nav.query);
    return useMemo(() => new URLSearchParams(query), [query]);
  } };
});
vi.mock("@/lib/arti", () => ({ listArtifacts: vi.fn() }));
vi.mock("./CatalogTable", async () => {
  const { useLayoutEffect, useState } = await import("react");
  return { default: function Table({ rows, loading }: { rows: ArtifactInfo[]; loading?: boolean }) {
    const [columns, setColumns] = useState("default");
    useLayoutEffect(() => { nav.commits.push(rows.map((row) => row.artifact_id)); });
    return <div data-columns={columns}><button aria-label="Change columns" onClick={() => setColumns("custom")} />{rows.length ? rows.map((r) => r.artifact_id).join(",") : loading ? null : "no artifacts"}</div>;
  } };
});
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

beforeEach(() => { vi.clearAllMocks(); nav.commits = []; nav.query = ""; });

it.each([{ rows: [] }, { rows: [{ artifact_id: "ordinary" }] }])("preserves the mounted table and column state during an uncached toggle from %j", async ({ rows }) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  const me = { email: "reader@example.com", permissions: [] } as unknown as Me;
  let resolve!: (value: ArtifactListResponse) => void;
  vi.mocked(listArtifacts).mockImplementation(() => new Promise((r) => { resolve = r; }));
  const push = vi.spyOn(window.history, "pushState").mockImplementation((_data, _unused, href) => {
    nav.query = String(href).split("?")[1] ?? "";
    nav.listeners.forEach((listener) => listener());
  });
  try {
    await act(async () => root.render(<BookmarkCatalog rows={rows as ArtifactInfo[]} total={rows.length} page={1} me={me} countParams={catalogListParams(() => undefined)} />));
    const table = container.querySelector('[data-columns]')!;
    act(() => table.querySelector("button")!.click());
    expect(table.getAttribute("data-columns")).toBe("custom");
    act(() => window.dispatchEvent(new CustomEvent(BOOKMARK_NAVIGATION, { detail: "/?q=bookmarked%3Ame", cancelable: true })));
    expect(container.querySelector('[data-columns]')).toBe(table);
    expect(table.getAttribute("data-columns")).toBe("custom");
    expect(container.querySelector('[role="status"]')?.textContent).toBe("Loading artifacts…");
    expect(container.querySelector('[aria-busy="true"]')).not.toBeNull();
    expect(container.textContent).not.toContain("no artifacts");
    if (rows.length) expect(container.textContent).toContain("ordinary");
    await act(async () => resolve({ artifacts: [], total: 0 }));
    expect(container.querySelector('[role="status"]')).toBeNull();
    expect(container.textContent).toBe("no artifacts");
    expect(container.querySelector('[data-columns]')).toBe(table);
    expect(table.getAttribute("data-columns")).toBe("custom");
  } finally { act(() => root.unmount()); push.mockRestore(); }
});

it.each([{ rows: [] }, { rows: [{ artifact_id: "ordinary" }] }])("shows fetch errors without misleading empty copy after a toggle from %j", async ({ rows }) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  const me = { email: "reader@example.com", permissions: [] } as unknown as Me;
  let reject!: (error: Error) => void;
  vi.mocked(listArtifacts).mockImplementation(() => new Promise((_resolve, r) => { reject = r; }));
  const push = vi.spyOn(window.history, "pushState").mockImplementation((_data, _unused, href) => {
    nav.query = String(href).split("?")[1] ?? "";
    nav.listeners.forEach((listener) => listener());
  });
  try {
    await act(async () => root.render(<BookmarkCatalog rows={rows as ArtifactInfo[]} total={rows.length} page={1} me={me} countParams={catalogListParams(() => undefined)} />));
    act(() => window.dispatchEvent(new CustomEvent(BOOKMARK_NAVIGATION, { detail: "/?q=bookmarked%3Ame", cancelable: true })));
    await act(async () => reject(new Error("offline")));
    expect(container.querySelector('[role="alert"]')?.textContent).toBe("offline");
    expect(container.querySelector('[role="status"]')).toBeNull();
    expect(container.textContent).not.toContain("no artifacts");
    if (rows.length) expect(container.textContent).toContain("ordinary");
  } finally { act(() => root.unmount()); push.mockRestore(); }
});

it("commits matching server rows on a new page before passive cache seeding", async () => {
  const container = document.createElement("div");
  const root = createRoot(container);
  const me = { email: "reader@example.com", permissions: [] } as unknown as Me;
  vi.mocked(listArtifacts).mockImplementation(() => new Promise(() => {}));
  try {
    await act(async () => root.render(<BookmarkCatalog rows={[{ artifact_id: "first" } as ArtifactInfo]} total={1} page={1} me={me} countParams={catalogListParams(() => undefined)} />));
    nav.commits = [];
    nav.query = "page=2";
    await act(async () => {
      nav.listeners.forEach((listener) => listener());
      root.render(<BookmarkCatalog rows={[{ artifact_id: "second" } as ArtifactInfo]} total={1} page={2} me={me} countParams={catalogListParams((key) => key === "page" ? "2" : undefined)} />);
    });
    expect(nav.commits.length).toBeGreaterThan(0);
    expect(nav.commits.every((rows) => rows.join(",") === "second")).toBe(true);
    expect(container.querySelector('[role="status"]')).toBeNull();
  } finally { act(() => root.unmount()); }
});

it("clears catalog views and aborts prefetches when leaving for another page", async () => {
  const root = createRoot(document.createElement("div"));
  const me = { email: "reader@example.com", permissions: [] } as unknown as Me;
  const user = JSON.stringify([me.email, me.permissions]);
  const params = catalogListParams(() => undefined);
  vi.mocked(listArtifacts).mockImplementation(() => new Promise(() => {}));
  try {
    await act(async () => root.render(<BookmarkCatalog rows={[{ artifact_id: "old" } as ArtifactInfo]} total={1} page={1} me={me} countParams={params} />));
    expect(cache.read(user, params)?.artifacts).toHaveLength(1);
    const signal = vi.mocked(listArtifacts).mock.calls[0][2]!;
    act(() => root.render(<div>Another page</div>));
    expect(cache.read(user, params)).toBeUndefined();
    expect(signal.aborted).toBe(true);
  } finally { act(() => root.unmount()); }
});

it("keeps toggled rows visible after archive invalidation until refreshed server rows arrive", async () => {
  const container = document.createElement("div");
  const root = createRoot(container);
  const me = { email: "reader@example.com", permissions: [] } as unknown as Me;
  const rows = [{ artifact_id: "ordinary" }, { artifact_id: "bookmarked" }] as ArtifactInfo[];
  vi.mocked(listArtifacts).mockResolvedValue({ artifacts: [rows[1]], total: 1 });
  const push = vi.spyOn(window.history, "pushState").mockImplementation((_data, _unused, href) => {
    nav.query = String(href).split("?")[1] ?? "";
    nav.listeners.forEach((listener) => listener());
  });
  try {
    await act(async () => root.render(<BookmarkCatalog rows={rows} total={2} page={1} me={me} countParams={catalogListParams(() => undefined)} />));
    act(() => window.dispatchEvent(new CustomEvent(BOOKMARK_NAVIGATION, { detail: "/?q=bookmarked%3Ame", cancelable: true })));
    expect(container.textContent).toBe("bookmarked");
    act(() => cache.invalidateAll());
    expect(container.textContent).toBe("bookmarked");
    expect(container.querySelector('[role="status"]')).toBeNull();
    const query = new URLSearchParams(nav.query);
    await act(async () => root.render(<BookmarkCatalog rows={[]} total={0} page={1} me={me} countParams={catalogListParams((key) => query.get(key))} />));
    expect(container.textContent).toBe("no artifacts");
  } finally { act(() => root.unmount()); push.mockRestore(); }
});

it("prefetches the first bookmarked view and restores previous rows without waiting on revalidation", async () => {
  const container = document.createElement("div");
  const root = createRoot(container);
  const all = [{ artifact_id: "ordinary" }, { artifact_id: "bookmarked" }] as ArtifactInfo[];
  const response = (artifacts: ArtifactInfo[]): ArtifactListResponse => ({ artifacts, total: -1, has_more: false });
  vi.mocked(listArtifacts).mockImplementation(async (params) => response(params?.q?.includes("bookmarked:me") ? [all[1]] : all));
  const push = vi.spyOn(window.history, "pushState").mockImplementation((_data, _unused, href) => {
    nav.query = String(href).split("?")[1] ?? "";
    nav.listeners.forEach((listener) => listener());
  });
  vi.useFakeTimers();
  try {
    await act(async () => root.render(<BookmarkCatalog rows={all} total={-1} countParams={catalogListParams(() => undefined)} page={1} me={{ email: "reader@example.com", permissions: [] } as unknown as Me} />));
    expect(container.textContent).toBe("ordinary,bookmarked");
    expect(listArtifacts).toHaveBeenCalledWith(expect.objectContaining({ q: "bookmarked:me -type:ATTACHMENT" }), undefined, expect.any(AbortSignal));
    expect(listArtifacts).toHaveBeenCalledTimes(1);
    act(() => window.dispatchEvent(new CustomEvent(BOOKMARK_NAVIGATION, { detail: "/?q=bookmarked%3Ame", cancelable: true })));
    expect(container.textContent).toBe("bookmarked");
    act(() => window.dispatchEvent(new CustomEvent(BOOKMARK_NAVIGATION, { detail: "/?", cancelable: true })));
    expect(container.textContent).toBe("ordinary,bookmarked");
    expect(listArtifacts).toHaveBeenCalledTimes(1);
    await act(async () => vi.advanceTimersByTime(5 * 60_000));
    expect(listArtifacts).toHaveBeenCalledTimes(1);
    vi.mocked(listArtifacts).mockImplementation(() => new Promise(() => {}));
    act(() => {
      const event = new CustomEvent(BOOKMARK_NAVIGATION, { detail: "/?q=bookmarked%3Ame", cancelable: true });
      expect(window.dispatchEvent(event)).toBe(false);
    });
    expect(container.textContent).toBe("bookmarked");
    expect(listArtifacts).toHaveBeenCalledTimes(3);
    act(() => window.dispatchEvent(new CustomEvent(BOOKMARK_NAVIGATION, { detail: "/?", cancelable: true })));
    expect(container.textContent).toBe("ordinary,bookmarked");
    act(() => window.dispatchEvent(new CustomEvent(BOOKMARK_NAVIGATION, { detail: "/?q=bookmarked%3Ame", cancelable: true })));
    act(() => {
      const finish = cache.beginBookmarkMutation("bookmarked");
      finish({ count: 0, bookmarked: false });
      window.dispatchEvent(new CustomEvent(BOOKMARK_NAVIGATION, { detail: "/?q=bookmarked%3Ame", cancelable: true }));
    });
    expect(container.textContent).toBe("bookmarked");
    vi.mocked(listArtifacts).mockRejectedValue(new Error("offline"));
    await act(async () => {
      const finish = cache.beginBookmarkMutation("bookmarked");
      finish();
    });
    expect(container.querySelector('[role="alert"]')?.textContent).toBe("offline");
    vi.mocked(listArtifacts).mockResolvedValue(response([]));
    await act(async () => {
      const finish = cache.beginBookmarkMutation("bookmarked");
      finish();
    });
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(container.textContent).toBe("no artifacts");
  } finally {
    act(() => root.unmount());
    push.mockRestore();
    vi.useRealTimers();
    nav.query = "";
  }
});
