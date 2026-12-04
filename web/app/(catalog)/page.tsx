import { headers } from "next/headers";
import BookmarkCatalog from "@/components/BookmarkCatalog";
import { SearchRailProvider } from "@/lib/rail-context";
import { getMe, listArtifacts } from "@/lib/arti";
import { catalogListParams } from "@/lib/catalog";
import { columnCookieFrom, parseColumnPrefs } from "@/lib/columns";
import type { Me } from "@/lib/types";

export const dynamic = "force-dynamic";

type SP = Record<string, string | string[] | undefined>;

function pick(sp: SP, k: string): string | undefined {
  const v = sp[k];
  if (Array.isArray(v)) return v[0];
  return v;
}

export default async function Home({
  searchParams,
}: {
  searchParams: Promise<SP>;
}) {
  const sp = await searchParams;
  const h = await headers();
  const cookie = h.get("cookie") ?? undefined;

  const pageNum = Math.max(1, parseInt(pick(sp, "page") ?? "1", 10) || 1);
  const params = catalogListParams((k) => pick(sp, k));

  let total = 0;
  let hasMore = false;
  let rows: Awaited<ReturnType<typeof listArtifacts>>["artifacts"] = [];
  let err = "";
  // me gates the archive/unarchive controls (creator-or-admin). Null if the
  // identity lookup fails — controls simply won't render.
  const [list, meRes] = await Promise.allSettled([
    listArtifacts({ ...params, total: "skip" }, cookie),
    getMe(cookie),
  ]);
  if (list.status === "fulfilled") {
    total = list.value.total;
    hasMore = !!list.value.has_more;
    rows = list.value.artifacts;
  } else {
    err = list.reason instanceof Error ? list.reason.message : String(list.reason);
  }
  const me: Me | null = meRes.status === "fulfilled" ? meRes.value : null;

  return (
    <SearchRailProvider>
      {/* The catalog is an app-shell page, not a document page: it owns the
          viewport height and scrolls *inside* itself. That is what lets the
          table header stay pinned — a `position: sticky` thead sticks to its
          nearest scrollport, and the table already needs a horizontal
          scroll wrapper (many optional columns), so the wrapper is the
          scrollport whether we like it or not. Making that wrapper the
          vertical scroller too is what gives it something to stick to; with
          document-level scrolling the header would just ride away. The
          pagination bar comes along for free — it now stays visible instead
          of living 50 rows down. h-dvh (not vh) so mobile browser chrome
          doesn't hide the bottom bar; -3rem for SideNav's fixed mobile top
          bar, which the layout's pt-12 accounts for. */}
      <main className="flex h-[calc(100dvh-3rem)] flex-col overflow-hidden md:h-dvh">
        {err ? (
          <div className="shrink-0 border-b border-rose-200 bg-rose-50 px-6 py-2 text-xs text-rose-700">
            error: {err}
          </div>
        ) : null}
        <BookmarkCatalog
          rows={rows}
          total={total}
          hasMore={hasMore}
          countParams={params}
          page={pageNum}
          me={me}
          // Column layout is read from the request's own cookie so the server
          // renders the user's columns directly. Handing it to the client as
          // initial state instead (localStorage, or a useEffect) would paint
          // the default layout first and visibly reshuffle on hydration.
          initialColumns={parseColumnPrefs(columnCookieFrom(cookie))}
        />
      </main>
    </SearchRailProvider>
  );
}
