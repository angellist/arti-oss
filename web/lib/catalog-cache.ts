import type { ArtifactListResponse } from "./types";
import type { ListParams } from "./arti";

export const CATALOG_STALE_MS = 30_000;
export const BOOKMARK_NAVIGATION = "arti:bookmark-navigation";
export const BOOKMARKS_CHANGED = "arti:bookmarks-changed";

export function catalogKey(params: ListParams): string {
  return JSON.stringify(params, Object.keys(params).sort());
}

function bookmarked(params: ListParams): boolean {
  return (params.q ?? "").split(/\s+/).includes("bookmarked:me");
}

type Entry = { params: ListParams; data: ArtifactListResponse; at: number };
type Pending = { controller: AbortController; promise: Promise<void> };

export class CatalogCache {
  private user = "";
  private entries = new Map<string, Entry>();
  private pending = new Map<string, Pending>();
  private listeners = new Set<() => void>();
  private mutations = 0;
  private visibleKey: string | undefined;

  constructor(private capacity = 8) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };

  private notify() { this.listeners.forEach((listener) => listener()); }

  private activate(user: string) {
    if (user === this.user) return;
    this.pending.forEach(({ controller }) => controller.abort());
    this.pending.clear();
    this.entries.clear();
    this.user = user;
    this.mutations = 0;
    this.visibleKey = undefined;
  }

  setVisible(user: string, params: ListParams) {
    this.activate(user);
    this.visibleKey = catalogKey(params);
  }

  invalidateAll(keepVisible = true) {
    this.pending.forEach(({ controller }) => controller.abort());
    this.pending.clear();
    for (const [key, entry] of this.entries) {
      if (keepVisible && key === this.visibleKey) this.entries.set(key, { ...entry, at: Date.now() - CATALOG_STALE_MS });
      else this.entries.delete(key);
    }
    this.notify();
  }

  read(user: string, params: ListParams): ArtifactListResponse | undefined {
    return user === this.user ? this.entries.get(catalogKey(params))?.data : undefined;
  }

  seed(user: string, params: ListParams, data: ArtifactListResponse) {
    this.activate(user);
    if (this.mutations && bookmarked(params)) return;
    const key = catalogKey(params);
    this.pending.get(key)?.controller.abort();
    this.pending.delete(key);
    this.entries.delete(key);
    this.entries.set(key, { params, data, at: Date.now() });
    while (this.entries.size > this.capacity) {
      this.entries.delete(this.entries.keys().next().value!);
    }
    this.notify();
  }

  load(user: string, params: ListParams, fetcher: (signal: AbortSignal) => Promise<ArtifactListResponse>, force = false): Promise<void> {
    this.activate(user);
    const key = catalogKey(params);
    if (this.mutations && bookmarked(params)) return Promise.resolve();
    const pending = this.pending.get(key);
    if (pending) return pending.promise;
    const cached = this.entries.get(key);
    if (!force && cached && Date.now() - cached.at < CATALOG_STALE_MS) return Promise.resolve();
    while (this.pending.size >= this.capacity) {
      const oldest = this.pending.keys().next().value!;
      this.pending.get(oldest)?.controller.abort();
      this.pending.delete(oldest);
    }
    const controller = new AbortController();
    const promise = fetcher(controller.signal).then((data) => {
      if (!controller.signal.aborted && this.user === user) this.seed(user, params, data);
    }).finally(() => {
      if (this.pending.get(key)?.controller === controller) this.pending.delete(key);
    });
    this.pending.set(key, { controller, promise });
    return promise;
  }

  beginBookmarkMutation(id: string) {
    const user = this.user;
    const target = [...this.entries.values()].flatMap((entry) => entry.data.artifacts).find((row) => row.artifact_id === id);
    this.mutations++;
    const invalidate = () => {
      for (const [key, entry] of this.entries) {
        if (bookmarked(entry.params)) {
          if (key === this.visibleKey) this.entries.set(key, { ...entry, at: Date.now() - CATALOG_STALE_MS });
          else this.entries.delete(key);
        }
      }
      for (const [key, request] of this.pending) {
        const params = JSON.parse(key) as ListParams;
        if (bookmarked(params)) {
          request.controller.abort();
          this.pending.delete(key);
        }
      }
      this.notify();
    };
    invalidate();
    return (state?: { count: number; bookmarked: boolean }) => {
      if (user !== this.user) return;
      this.mutations = Math.max(0, this.mutations - 1);
      if (target && state) {
        const targetKey = target.named_slug || target.artifact_id;
        for (const [key, entry] of this.entries) {
          const artifacts = entry.data.artifacts.map((row) =>
            (row.named_slug || row.artifact_id) === targetKey
              ? { ...row, bookmark_count: state.count, bookmarked: state.bookmarked } : row);
          this.entries.set(key, { ...entry, data: { ...entry.data, artifacts } });
        }
      }
      invalidate();
      if (typeof window !== "undefined") window.dispatchEvent(new Event(BOOKMARKS_CHANGED));
    };
  }
}

export const bookmarkCatalogCache = new CatalogCache();
