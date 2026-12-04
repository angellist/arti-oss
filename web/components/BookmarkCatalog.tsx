"use client";

import { useEffect, useMemo, useState, useSyncExternalStore, type ComponentProps } from "react";
import { useSearchParams } from "next/navigation";
import CatalogTable from "./CatalogTable";
import { listArtifacts } from "@/lib/arti";
import { catalogListParams } from "@/lib/catalog";
import { bookmarkCatalogCache as cache, BOOKMARK_NAVIGATION, BOOKMARKS_CHANGED, catalogKey } from "@/lib/catalog-cache";
import type { ArtifactListResponse } from "@/lib/types";

export default function BookmarkCatalog(props: ComponentProps<typeof CatalogTable>) {
  const sp = useSearchParams();
  const params = catalogListParams((key) => sp.get(key));
  const key = catalogKey(params);
  const user = props.me ? JSON.stringify([props.me.email, props.me.permissions]) : "";
  const initial = useMemo<ArtifactListResponse>(() => ({ artifacts: props.rows, total: props.total, has_more: props.hasMore }), [props.rows, props.total, props.hasMore]);
  const cached = useSyncExternalStore(cache.subscribe, () => cache.read(user, params), () => initial);
  const serverKey = props.countParams ? catalogKey(props.countParams) : "";
  const [failure, setFailure] = useState<{ key: string; message: string } | null>(null);

  useEffect(() => {
    cache.setVisible(user, JSON.parse(key) as typeof params);
  }, [user, key]);

  useEffect(() => () => cache.invalidateAll(false), []);

  useEffect(() => {
    if (user && props.countParams) cache.seed(user, props.countParams, initial);
  }, [user, serverKey, props.countParams, initial]);

  useEffect(() => {
    if (!user) return;
    const navigate = (event: Event) => {
      event.preventDefault();
      window.history.pushState(null, "", (event as CustomEvent<string>).detail);
    };
    window.addEventListener(BOOKMARK_NAVIGATION, navigate);
    return () => window.removeEventListener(BOOKMARK_NAVIGATION, navigate);
  }, [user]);

  useEffect(() => {
    if (!user) return;
    let live = true;
    const current = JSON.parse(key) as typeof params;
    const load = () => {
      void cache.load(user, current, (signal) => listArtifacts({ ...current, total: "skip" }, undefined, signal))
        .then(() => { if (live) setFailure(null); })
        .catch((error: unknown) => {
          if (live && !(error instanceof Error && error.name === "AbortError")) {
            setFailure({ key, message: error instanceof Error ? error.message : "Could not load artifacts" });
          }
        });
      const query = new URLSearchParams(sp.toString());
      const tokens = (query.get("q") ?? "").split(/\s+/).filter(Boolean);
      const hasBookmark = tokens.includes("bookmarked:me");
      if (hasBookmark) query.set("q", tokens.filter((token) => token !== "bookmarked:me").join(" "));
      else query.set("q", [...tokens, "bookmarked:me"].join(" "));
      query.delete("page");
      query.delete("slug");
      const alternate = catalogListParams((name) => query.get(name));
      void cache.load(user, alternate, (signal) => listArtifacts({ ...alternate, total: "skip" }, undefined, signal)).catch(() => {});
    };
    load();
    window.addEventListener(BOOKMARKS_CHANGED, load);
    return () => {
      live = false;
      window.removeEventListener(BOOKMARKS_CHANGED, load);
    };
  }, [user, key, sp]);

  const view = user ? cached ?? (key === serverKey ? initial : undefined) : initial;
  const [previous, setPrevious] = useState({ user, data: initial, key: serverKey });
  if (view && (previous.user !== user || previous.data !== view || previous.key !== key)) {
    setPrevious({ user, data: view, key });
  }
  const displayed = view ?? (previous.user === user ? previous.data : undefined);
  const displayedParams = view || !previous.key ? params : JSON.parse(previous.key) as typeof params;
  const message = failure?.key === key ? failure.message : null;
  return <>
    {message ? <p role="alert" className="p-3 text-sm text-red-600">{message}</p> : !view ? <p role="status" className="p-3 text-sm text-neutral-500">Loading artifacts…</p> : null}
    <div aria-busy={!view && !message} className={`flex min-h-0 flex-1 flex-col${!view ? " opacity-50" : ""}`}>
      <CatalogTable {...props} rows={displayed?.artifacts ?? []} total={displayed?.total ?? -1} hasMore={!!displayed?.has_more} countParams={displayedParams} page={Math.floor((displayedParams.offset ?? 0) / 50) + 1} loading={!view} />
    </div>
  </>;
}
