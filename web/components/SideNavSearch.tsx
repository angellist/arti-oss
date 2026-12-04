"use client";

import { BookmarkIcon } from "./BookmarkButton";
import { BOOKMARK_NAVIGATION } from "@/lib/catalog-cache";
import { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { getAggregates, getMeShared } from "@/lib/arti";
import { ATTACHMENTS_KEY } from "@/lib/catalog";
import { catalogURL, useOpenSearch, useStickyFilter } from "@/lib/catalog-nav";
import type { AggregatesResponse, Me } from "@/lib/types";
import SideNavSettings from "./SideNavSettings";
import { SearchIcon } from "./SearchIcon";

const TOP_LABELS = 30;
const TOP_MY_LABELS = 20;
const TOP_SCOPES = 6;
const TOP_CONTENT_TYPES = 10;

// The active catalog filter (type + q + attachments) is sticky: the rail stays mounted
// when you open a doc (/s/…, /a/…) whose URL carries no filter, so without
// this the chips would snap back to "all" the moment you enter a doc view.
// The last catalog filter is persisted to localStorage (see catalog-nav) and
// shown while off the catalog.

// Two families in one row. The uppercase values are real artifact_types; the
// lowercase ones are pseudo-types the server resolves to a content_type glob
// (see ApplyTypeFilter), so the rail can offer one-click filtering for the body
// shapes people look for without anyone typing content_type syntax.
//
// Which pseudo-types earn a chip is a question about the corpus, so it was
// measured rather than guessed (prod /aggregates, 2026-07-30): markdown 7,658 ·
// html 499 · json 155 · image 68 · diagram 2. `diagram` is here despite the
// count because it's a brand-new authoring kind that only just became creatable.
// PDF (2 artifacts) does NOT get a chip — the server still resolves the
// pseudo-type, so `type:pdf` works as a search token, it just isn't worth a slot
// in the row. `application/zip` is common (156) but those are PACKAGEs, which
// already have their own chip.
//
// For exact content-type values and their live counts, the "content types"
// section below is driven straight off the aggregate.
const TYPES = [
  { value: "", label: "all" },
  { value: "TEXT", label: "TEXT" },
  { value: "PACKAGE", label: "PACKAGE" },
  { value: "APP", label: "APP" },
  { value: "ATTACHMENT", label: "ATTACHMENT" },
  { value: "MAP", label: "MAP" },
  { value: "MARKDOWN", label: "markdown" },
  { value: "DIAGRAM", label: "diagram" },
  { value: "HTML", label: "html" },
  { value: "JSON", label: "json" },
  { value: "IMAGE", label: "image" },
] as const;

// A four-pane glyph for the APPS rail link — same stroke weight and size as
// SearchIcon / UploadButton's arrow so the rail links read as one set.
export function AppsIcon({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <rect x="3" y="3" width="7" height="7" rx="1.5" />
      <rect x="14" y="3" width="7" height="7" rx="1.5" />
      <rect x="3" y="14" width="7" height="7" rx="1.5" />
      <rect x="14" y="14" width="7" height="7" rx="1.5" />
    </svg>
  );
}

// Tri is the state of a tri-state filter chip: not applied, filtered-to, or
// excluded. Scope and label chips cycle off → pos → neg → off on click.
type Tri = "off" | "pos" | "neg";

// FilterRow is one tri-state chip in the scope / label lists. A leading ✓
// (pos) or − (neg) marks the state; the column is always reserved so the
// labels stay left-aligned across states. neg is rose, matching the `-`
// negation it writes into the query.
function FilterRow({
  label,
  count,
  state,
  onClick,
}: {
  label: string;
  count?: number;
  state: Tri;
  onClick: () => void;
}) {
  const tone =
    state === "pos"
      ? "bg-blue-100 font-medium text-blue-800"
      : state === "neg"
        ? "bg-rose-100 font-medium text-rose-800"
        : "text-neutral-700 hover:bg-neutral-100";
  const countTone =
    state === "pos"
      ? "text-blue-700/70"
      : state === "neg"
        ? "text-rose-700/70"
        : "text-neutral-400";
  const title =
    state === "pos"
      ? "filtering to this — click to exclude"
      : state === "neg"
        ? "excluding this — click to clear"
        : "click to filter, again to exclude";
  return (
    <li>
      <button
        type="button"
        onClick={onClick}
        title={title}
        className={
          "flex w-full items-center justify-between gap-2 rounded px-1 py-0.5 text-[12px] transition " +
          tone
        }
      >
        <span className="flex min-w-0 items-center gap-1">
          <span className="w-2 shrink-0 text-center" aria-hidden>
            {state === "pos" ? "✓" : state === "neg" ? "−" : ""}
          </span>
          <span className="truncate">{label}</span>
        </span>
        {count === undefined ? null : (
          <span className={"shrink-0 text-[11px] " + countTone}>{count}</span>
        )}
      </button>
    </li>
  );
}

// CollapsibleSection — a sidebar section with a triangle toggle to collapse/expand.
// Collapsed state is persisted in localStorage under the given key.
function CollapsibleSection({
  title,
  storageKey,
  defaultCollapsed = false,
  children,
}: {
  title: string;
  storageKey: string;
  defaultCollapsed?: boolean;
  children: React.ReactNode;
}) {
  const [collapsed, setCollapsed] = useState(defaultCollapsed);

  useEffect(() => {
    try {
      const stored = window.localStorage.getItem(storageKey);
      if (stored === "1") setCollapsed(true);
      else if (stored === "0") setCollapsed(false);
    } catch {
      // ignore
    }
  }, [storageKey]);

  const toggle = () => {
    setCollapsed((c) => {
      const next = !c;
      try {
        window.localStorage.setItem(storageKey, next ? "1" : "0");
      } catch {
        // ignore
      }
      return next;
    });
  };

  return (
    <section>
      <button
        type="button"
        onClick={toggle}
        className="mb-1.5 flex w-full items-center gap-1 text-[10px] font-semibold uppercase tracking-widest text-neutral-400 hover:text-neutral-600"
        aria-expanded={!collapsed}
      >
        <svg
          width="8"
          height="8"
          viewBox="0 0 10 10"
          fill="currentColor"
          aria-hidden="true"
          className={`shrink-0 transition-transform ${collapsed ? "" : "rotate-90"}`}
        >
          <polygon points="2,1 8,5 2,9" />
        </svg>
        {title}
      </button>
      {!collapsed ? children : null}
    </section>
  );
}

export default function SideNavSearch() {
  const router = useRouter();
  const sp = useSearchParams();
  const pathname = usePathname();
  const onCatalog = pathname === "/";
  const { type: currentType, q: currentQ, att: currentAtt = "" } = useStickyFilter();

  const [agg, setAgg] = useState<AggregatesResponse | null>(null);
  useEffect(() => {
    let live = true;
    getAggregates()
      .then((r) => {
        if (live) setAgg(r);
      })
      .catch(() => {
        if (live) setAgg({ scope_types: [], scopes: [], labels: [], content_types: [] });
      });
    return () => {
      live = false;
    };
  }, []);

  // Current user, used by the "Owned by Me" chip to toggle a
  // creator:<email> token. Null until loaded / if unauthenticated, in
  // which case the chip is hidden.
  const [me, setMe] = useState<Me | null>(null);
  useEffect(() => {
    let live = true;
    getMeShared()
      .then((m) => {
        if (live) setMe(m);
      })
      .catch(() => {
        if (live) setMe(null);
      });
    return () => {
      live = false;
    };
  }, []);

  // TODO(arti#56): the sticky store only carries type+q, so toggling a chip
  // from a doc view returns to the catalog with default sort.
  const current = { type: currentType, q: currentQ, att: currentAtt };
  const navigate = (params: Record<string, string | null>) => {
    router.push(catalogURL(onCatalog ? sp : null, current, params));
  };

  // The search box lives in a reveal-on-demand bar at the top of the listing
  // (see CatalogTable); useOpenSearch explains the catalog vs. elsewhere split.
  const openSearch = useOpenSearch(current);

  const setType = (t: string) => {
    navigate({ type: currentType === t ? null : t });
  };

  // ATTACHMENT is an include/exclude toggle, not a type filter: the catalog
  // hides attachments unless `att=1`. A legacy `type=ATTACHMENT` URL counts
  // as included, and clicking clears it back to the hidden default.
  const attachmentsShown = currentAtt === "1" || currentType === "ATTACHMENT";
  const toggleAttachments = () => {
    if (currentType === "ATTACHMENT") navigate({ type: null, [ATTACHMENTS_KEY]: null });
    else navigate({ [ATTACHMENTS_KEY]: attachmentsShown ? null : "1" });
  };

  // Toggle a field:value token in `q` — present? remove. absent? append.
  // Tokens are matched whole-word, so `label:memory` won't accidentally
  // collide with `label:memory-leak` or free text containing that string.
  const tokenActive = (token: string) =>
    currentQ.split(/\s+/).filter(Boolean).includes(token);

  const toggleToken = (token: string) => {
    const parts = currentQ.split(/\s+/).filter(Boolean);
    const idx = parts.indexOf(token);
    if (idx >= 0) parts.splice(idx, 1);
    else parts.push(token);
    const params = { q: parts.length > 0 ? parts.join(" ") : null };
    if (token === "bookmarked:me" && onCatalog) {
      const event = new CustomEvent(BOOKMARK_NAVIGATION, {
        detail: catalogURL(sp, current, params), cancelable: true,
      });
      if (!window.dispatchEvent(event)) return;
    }
    navigate(params);
  };

  // Tri-state for scope/label chips. The negated form is the same token with
  // a leading `-` (the server understands `-field:value`). Whole-token match
  // mirrors tokenActive, so a chip never confuses itself with a longer token.
  const tokenState = (token: string): Tri => {
    const parts = currentQ.split(/\s+/).filter(Boolean);
    if (parts.includes(token)) return "pos";
    if (parts.includes(`-${token}`)) return "neg";
    return "off";
  };

  // cycleToken advances a chip off → pos → neg → off, rewriting q in place so
  // the token keeps its position when flipping pos → neg.
  const cycleToken = (token: string) => {
    const neg = `-${token}`;
    const parts = currentQ.split(/\s+/).filter(Boolean);
    const iPos = parts.indexOf(token);
    const iNeg = parts.indexOf(neg);
    if (iPos >= 0) parts.splice(iPos, 1, neg);
    else if (iNeg >= 0) parts.splice(iNeg, 1);
    else parts.push(token);
    navigate({ q: parts.length > 0 ? parts.join(" ") : null });
  };

  return (
    <div className="space-y-5 text-sm">
      {/* Search / Apps / Settings are one group of rail links — same
          type scale, leading icon, and a row rhythm tighter than the section
          gap but still breathing.
          The pl-2 puts each row's 12px icon on the same vertical centerline as
          the 28px arti logo above it (rail padding 16 + 8 + 6 = 30 = 16 + 14),
          so the rail reads as one column of glyphs the way a compact icon rail does. */}
      <nav className="space-y-2.5 pl-2">
        {/* SEARCH reveals the full-width search bar at the top of the listing
            (CatalogTable) rather than living in the rail. */}
        <button
          type="button"
          onClick={openSearch}
          className="flex w-full items-center gap-1.5 text-[10px] font-semibold uppercase tracking-widest text-neutral-400 transition hover:text-neutral-600"
        >
          <SearchIcon className="h-3 w-3 shrink-0" />
          Search
        </button>

        {/* Browse All used to sit here; it now rides in the catalog's search
            bar (see CatalogTable), which frees this slot for the apps portal. */}
        <Link
          href="/apps"
          className={
            "flex w-full items-center gap-1.5 text-[10px] font-semibold uppercase tracking-widest transition " +
            (pathname === "/apps"
              ? "text-neutral-900"
              : "text-neutral-400 hover:text-neutral-600")
          }
        >
          <AppsIcon className="h-3 w-3 shrink-0" />
          Apps
        </Link>

        <SideNavSettings />
      </nav>

      <section>
        <h3 className="mb-1.5 text-[10px] font-semibold uppercase tracking-widest text-neutral-400">
          filters
        </h3>
        <div className="flex flex-wrap gap-1.5">
          {/* Attachments are visible to everyone now; only private
              app:couch-scoped rows are hidden from non-admins (server side). */}
          {TYPES.map((t) => {
            if (t.value === "ATTACHMENT") {
              return (
                <button
                  key={t.value}
                  type="button"
                  onClick={toggleAttachments}
                  aria-pressed={attachmentsShown}
                  title={
                    attachmentsShown
                      ? "attachments shown — click to hide"
                      : "attachments hidden — click to show"
                  }
                  className={
                    "rounded-md border px-2.5 py-0.5 text-[11px] transition " +
                    (attachmentsShown
                      ? "border-neutral-200 text-neutral-600 hover:bg-neutral-50"
                      : "border-dashed border-neutral-200 text-neutral-300 hover:text-neutral-500")
                  }
                >
                  {t.label}
                </button>
              );
            }
            const active = currentType === t.value;
            return (
              <button
                key={t.value || "all"}
                type="button"
                onClick={() => setType(t.value)}
                className={
                  "rounded-md px-2.5 py-0.5 text-[11px] transition " +
                  (active
                    ? "bg-neutral-200 text-neutral-800"
                    : "border border-neutral-200 text-neutral-600 hover:bg-neutral-50")
                }
              >
                {t.label}
              </button>
            );
          })}
          {/* "Owned by Me" filters to the caller's own artifacts by
              toggling a creator:<email> token in the same q box — the
              server already understands the creator: field. Hidden until
              we know who the caller is. */}
          {me?.email
            ? (() => {
                const token = `creator:${me.email}`;
                const active = tokenActive(token);
                return (
                  <button
                    type="button"
                    onClick={() => toggleToken(token)}
                    title={`creator:${me.email}`}
                    className={
                      "rounded-md px-2.5 py-0.5 text-[11px] transition " +
                      (active
                        ? "bg-neutral-200 text-neutral-800"
                        : "border border-neutral-200 text-neutral-600 hover:bg-neutral-50")
                    }
                  >
                    👤 Owned by Me
                  </button>
                );
              })()
            : null}
          {me?.email
            ? (() => {
                const token = "bookmarked:me";
                const active = tokenActive(token);
                return (
                  <button
                    type="button"
                    onClick={() => toggleToken(token)}
                    aria-pressed={active}
                    title={token}
                    className={
                      "rounded-md px-2.5 py-0.5 text-[11px] transition " +
                      (active
                        ? "bg-neutral-200 text-neutral-800"
                        : "border border-neutral-200 text-neutral-600 hover:bg-neutral-50")
                    }
                  >
                    <span className="inline-flex items-center gap-1"><BookmarkIcon filled={active} /> Bookmarked</span>
                  </button>
                );
              })()
            : null}
        </div>
      </section>

      {me?.email ? (
        <CollapsibleSection title="my popular labels" storageKey="arti.rail.my_labels">
          {agg === null ? (
            <p className="text-[11px] italic text-neutral-400">loading…</p>
          ) : !agg.my_labels?.length ? (
            <p className="text-[11px] italic text-neutral-400">none yet</p>
          ) : (
            <ul className="space-y-0.5">
              {agg.my_labels.slice(0, TOP_MY_LABELS).map((l) => {
                const token = `label:${l.label}`;
                return (
                  <FilterRow
                    key={l.label}
                    label={l.label}
                    state={tokenState(token)}
                    onClick={() => cycleToken(token)}
                  />
                );
              })}
            </ul>
          )}
        </CollapsibleSection>
      ) : null}

      <CollapsibleSection
        title="popular labels"
        storageKey="arti.rail.labels.v2"
        defaultCollapsed
      >
        {agg === null ? (
          <p className="text-[11px] italic text-neutral-400">loading…</p>
        ) : agg.labels.length === 0 ? (
          <p className="text-[11px] italic text-neutral-400">none yet</p>
        ) : (
          <ul className="space-y-0.5">
            {agg.labels.slice(0, TOP_LABELS).map((l) => {
              const token = `label:${l.label}`;
              return (
                <FilterRow
                  key={l.label}
                  label={l.label}
                  count={l.count}
                  state={tokenState(token)}
                  onClick={() => cycleToken(token)}
                />
              );
            })}
          </ul>
        )}
      </CollapsibleSection>

      <CollapsibleSection title="content types" storageKey="arti.rail.content_types">
        {agg === null ? (
          <p className="text-[11px] italic text-neutral-400">loading…</p>
        ) : agg.content_types.length === 0 ? (
          <p className="text-[11px] italic text-neutral-400">none yet</p>
        ) : (
          <ul className="space-y-0.5">
            {agg.content_types.slice(0, TOP_CONTENT_TYPES).map((c) => {
              const token = `content_type:${c.content_type}`;
              return (
                <FilterRow
                  key={c.content_type}
                  label={c.content_type}
                  count={c.count}
                  state={tokenState(token)}
                  onClick={() => cycleToken(token)}
                />
              );
            })}
          </ul>
        )}
      </CollapsibleSection>

      <CollapsibleSection title="scopes" storageKey="arti.rail.scopes">
        {agg === null ? (
          <p className="text-[11px] italic text-neutral-400">loading…</p>
        ) : agg.scope_types.length === 0 ? (
          <p className="text-[11px] italic text-neutral-400">none yet</p>
        ) : (
          <ul className="space-y-0.5">
            {agg.scope_types.slice(0, TOP_SCOPES).map((s) => {
              const token = `scope:${s.type}:*`;
              return (
                <FilterRow
                  key={s.type}
                  label={s.type}
                  count={s.count}
                  state={tokenState(token)}
                  onClick={() => cycleToken(token)}
                />
              );
            })}
          </ul>
        )}
      </CollapsibleSection>

      {(currentQ || currentType || currentAtt) && (
        <div className="pt-2">
          <Link
            href="/"
            className="text-[11px] text-neutral-500 hover:text-neutral-700"
          >
            × reset
          </Link>
        </div>
      )}
    </div>
  );
}
