// @vitest-environment jsdom

import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import CatalogTable, { headerShadow } from "./CatalogTable";
import { COLUMN_COOKIE, defaultColumnPrefs, parseColumnPrefs, toggleColumn } from "@/lib/columns";
import type { ArtifactInfo } from "@/lib/types";
import type { ListParams } from "@/lib/arti";
import { RailModeShell } from "@/lib/rail-context";
import { bookmarkCatalogCache as cache } from "@/lib/catalog-cache";

// Mutable so a test can put the component in a different view (e.g. the
// single-slug drill-in, which renders an extra `actions` header cell).
// vi.hoisted because the mock factory runs at import time, before any plain
// module-level `let` has been initialized.
const nav = vi.hoisted(() => ({ search: "", pushed: [] as string[] }));

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: (href: string) => nav.pushed.push(href), refresh: () => {} }),
  useSearchParams: () => new URLSearchParams(nav.search),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const row = (over: Partial<ArtifactInfo> = {}): ArtifactInfo => ({
  artifact_id: "11111111-2222-3333-4444-555555555555",
  artifact_type: "TEXT",
  named_slug: "weekly-report",
  version: 3,
  title: "Weekly report",
  description: "how the week went",
  content_type: "text/markdown",
  size_bytes: 2048,
  sha256: null,
  creator: "sam@example.com",
  written_via: null,
  written_via_name: null,
  scopes: ["topic:platform"],
  labels: ["report"],
  allowed_access: ["*"],
  allowed_write: null,
  metadata: {},
  created_at: "2026-07-30T10:00:00Z",
  modified_at: "2026-07-31T10:00:00Z",
  deleted_at: null,
  url: "http://arti/s/weekly-report/3",
  comment_count: 4,
  open_thread_count: 1,
  ...over,
});

describe("CatalogTable columns", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    document.cookie = `${COLUMN_COOKIE}=; path=/; max-age=0`;
    nav.search = "";
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    nav.search = "";
  });

  const render = (initialColumns = defaultColumnPrefs(), rows = [row()]) => {
    act(() => {
      root.render(
        <CatalogTable rows={rows} total={rows.length} page={1} me={null} initialColumns={initialColumns} />,
      );
    });
  };

  const headers = () =>
    Array.from(container.querySelectorAll("thead th")).map((th) =>
      (th.textContent ?? "").replace(/[↑↓⋮]/g, "").trim(),
    );

  const menuItems = () =>
    Array.from(document.querySelectorAll('[role="menuitemcheckbox"]')) as HTMLButtonElement[];

  it("renders the default columns and no opt-in ones", () => {
    render();
    expect(headers()).toContain("title");
    expect(headers()).toContain("scope · labels");
    expect(headers()).not.toContain("views");
    expect(headers()).not.toContain("comments");
    expect(headers()).not.toContain("id");
  });

  it("closes the column menu when its button is pressed again", () => {
    render();
    const button = container.querySelector<HTMLButtonElement>('button[aria-label="choose columns"]')!;
    const press = () =>
      act(() => {
        button.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
        button.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
        button.click();
      });
    press();
    expect(menuItems().length).toBeGreaterThan(0);
    expect(button.getAttribute("aria-expanded")).toBe("true");
    press();
    expect(menuItems()).toHaveLength(0);
    expect(button.getAttribute("aria-expanded")).toBe("false");
    act(() => {
      button.click();
    });
    act(() => {
      document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    });
    expect(menuItems()).toHaveLength(0);
  });

  it("preserves chosen columns while hiding empty copy during loading", () => {
    render(defaultColumnPrefs(), []);
    act(() => container.querySelector("thead")!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, clientX: 40, clientY: 40 })));
    act(() => menuItems().find((button) => button.title.startsWith("comments on this version"))!.click());
    expect(headers()).toContain("comments");
    const table = container.querySelector("table");
    act(() => root.render(<CatalogTable rows={[]} total={0} page={1} me={null} initialColumns={defaultColumnPrefs()} loading />));
    expect(container.querySelector("table")).toBe(table);
    expect(headers()).toContain("comments");
    expect(container.textContent).not.toContain("no artifacts");
    act(() => root.render(<CatalogTable rows={[]} total={0} page={1} me={null} initialColumns={defaultColumnPrefs()} />));
    expect(headers()).toContain("comments");
    expect(container.textContent).toContain("no artifacts");
  });

  it.each([{ total: 200, hasMore: false }, { total: -1, hasMore: true }])("hides stale pagination and counts while loading with %j", ({ total, hasMore }) => {
    nav.search = "page=3";
    act(() => root.render(<CatalogTable rows={[row()]} total={total} hasMore={hasMore} page={3} me={null} />));
    const table = container.querySelector("table");
    expect(container.querySelector("nav")!.textContent).toContain("page 3");
    expect(container.querySelector("nav a")).not.toBeNull();
    nav.search = "q=bookmarked%3Ame";
    act(() => root.render(<CatalogTable rows={[row()]} total={total} hasMore={hasMore} page={3} me={null} loading />));
    expect(container.querySelector("table")).toBe(table);
    expect(container.querySelector("tbody")!.textContent).toContain("Weekly report");
    expect(container.querySelector("nav")!.textContent?.trim()).toBe("");
    expect(container.querySelector("nav a")).toBeNull();
    act(() => root.render(<CatalogTable rows={[row()]} total={1} page={1} me={null} />));
    expect(container.querySelector("table")).toBe(table);
    expect(container.querySelector("nav")!.textContent?.replace(/\s+/g, " ").trim()).toContain("showing 1–1 of 1");
    expect(container.querySelector("nav a")).toBeNull();
  });

  it("shows the page before the total, then fetches the total for the same filters", async () => {
    let release!: (r: Response) => void;
    const fetchMock = vi.fn(() => new Promise<Response>((res) => (release = res)));
    vi.stubGlobal("fetch", fetchMock);
    const footer = () => container.querySelector("nav")!.textContent!.replace(/\s+/g, " ").trim();
    act(() => {
      root.render(
        <CatalogTable
          rows={[row()]}
          total={-1}
          hasMore
          countParams={{ q: "label:report", limit: 50 }}
          page={1}
          me={null}
          initialColumns={defaultColumnPrefs()}
        />,
      );
    });
    expect(footer()).toContain("showing 1–1");
    expect(footer()).not.toContain(" of ");
    expect(footer()).toContain("next →");
    const url = String((fetchMock.mock.calls[0] as unknown[])[0]);
    expect(url).toContain("total=only");
    expect(url).toContain("q=label%3Areport");
    await act(async () => {
      release(new Response(JSON.stringify({ artifacts: [], total: 7 }), { status: 200 }));
    });
    expect(footer()).toContain("showing 1–1 of 7");

    const rerender = (countParams: ListParams, page: number) =>
      act(() => {
        root.render(
          <CatalogTable
            rows={[row()]}
            total={-1}
            hasMore
            countParams={countParams}
            page={page}
            me={null}
            initialColumns={defaultColumnPrefs()}
          />,
        );
      });
    rerender({ q: "label:report", limit: 50, offset: 50, order_by: "title", order_dir: "asc" }, 2);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(footer()).toContain("of 7");

    rerender({ q: "label:other", limit: 50 }, 1);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(footer()).not.toContain(" of ");
    vi.unstubAllGlobals();
  });

  it("aborts superseded counts and the active count on unmount", async () => {
    const signals: AbortSignal[] = [];
    vi.stubGlobal("fetch", vi.fn((_url: string, init: RequestInit) => {
      signals.push(init.signal as AbortSignal);
      return new Promise(() => {});
    }));
    const update = (q: string) => act(() => root.render(
      <CatalogTable rows={[row()]} total={-1} page={1} countParams={{ q }} />,
    ));
    update("bookmarked:me");
    expect(signals[0].aborted).toBe(false);
    update("label:report");
    expect(signals[0].aborted).toBe(true);
    expect(signals[1].aborted).toBe(false);
    act(() => root.render(<div />));
    expect(signals[1].aborted).toBe(true);
    vi.unstubAllGlobals();
  });

  it("re-counts the total after archiving a row", async () => {
    const bookmarked = { q: "bookmarked:me" };
    cache.seed("a", {}, { artifacts: [row()], total: 1 });
    cache.seed("a", bookmarked, { artifacts: [row()], total: 1 });
    cache.setVisible("a", bookmarked);
    nav.search = "slug=weekly-report";
    vi.stubGlobal("confirm", () => true);
    const counts = [3, 2];
    const fetchMock = vi.fn(async (url: string) =>
      url.includes("total=only")
        ? new Response(JSON.stringify({ artifacts: [], total: counts.shift() }), { status: 200 })
        : new Response(null, { status: 204 }),
    );
    vi.stubGlobal("fetch", fetchMock);
    const footer = () => container.querySelector("nav")!.textContent!.replace(/\s+/g, " ").trim();
    await act(async () => {
      root.render(
        <CatalogTable
          rows={[row()]}
          total={-1}
          countParams={{ slug: "weekly-report", limit: 50 }}
          page={1}
          me={{ email: "sam@example.com", name: "Sam", is_admin: false, permissions: [] }}
          initialColumns={defaultColumnPrefs()}
        />,
      );
    });
    expect(footer()).toContain("of 3");
    const archive = Array.from(container.querySelectorAll<HTMLButtonElement>("tbody button")).find(
      (b) => b.title === "archive this version",
    )!;
    await act(async () => {
      archive.click();
    });
    expect(fetchMock.mock.calls.filter(([u]) => String(u).includes("total=only"))).toHaveLength(2);
    expect(footer()).toContain("of 2");
    expect(cache.read("a", {})).toBeUndefined();
    expect(cache.read("a", bookmarked)?.artifacts).toEqual([row()]);
    vi.unstubAllGlobals();
  });

  it("distinguishes unavailable view counts from an observed zero", () => {
    const columns = defaultColumnPrefs();
    columns.hidden = columns.order.filter((key) => key !== "views");
    render(columns, [row(), row({ artifact_id: "22222222-3333-4444-5555-666666666666", view_count: 0, view_count_30d: 0 })]);
    const cells = Array.from(container.querySelectorAll("tbody tr")).map((tr) =>
      tr.querySelector("td:nth-child(2)")!,
    );
    expect(cells[0].textContent).toContain("—");
    expect(cells[1].textContent).toContain("0");
    expect(cells[1].querySelector("[title]")?.getAttribute("title")).toBe(
      "0 views · 0 in the last 30 days",
    );
  });

  it("bookmarks a row's whole slug, and rolls the bookmark back when the server refuses", async () => {
    nav.search = "slug=weekly-report";
    const rows = [row(), row({ artifact_id: "22222222-3333-4444-5555-666666666666", version: 2 })];
    const bookmarks = () =>
      Array.from(container.querySelectorAll<HTMLButtonElement>("tbody button[aria-pressed]")).map((b) =>
        b.getAttribute("aria-pressed"),
      );
    for (const [status, want] of [[200, "true"], [500, "false"]] as const) {
      await act(async () => root.unmount());
      root = createRoot(container);
      const fetchMock = vi
        .fn()
        .mockResolvedValue(new Response(JSON.stringify({ count: 1, bookmarked: true }), { status }));
      vi.stubGlobal("fetch", fetchMock);
      render(defaultColumnPrefs(), rows);
      expect(bookmarks()).toEqual(["false", "false"]);
      await act(async () => {
        container.querySelector<HTMLButtonElement>("tbody button[aria-pressed]")!.click();
      });
      expect(fetchMock.mock.calls[0][0]).toContain("/bookmark");
      expect(fetchMock.mock.calls[0][1].method).toBe("PUT");
      expect(bookmarks()).toEqual([want, want]);
      expect(container.querySelector("tbody button[aria-pressed]")!.textContent).toBe(status === 200 ? "1" : "");
      vi.unstubAllGlobals();
    }
  });

  it("renders a column layout supplied by the server without a client re-shuffle", () => {
    // This is the SSR path: page.tsx parses the cookie and passes prefs in, so
    // the very first render must already honor them.
    render(toggleColumn(defaultColumnPrefs(), "comments"));
    expect(headers()).toContain("comments");
    // ● marks the unresolved thread; 4 is the comment count.
    const cells = Array.from(container.querySelectorAll("tbody td")).map((td) => td.textContent);
    expect(cells.join("|")).toContain("4");
  });

  it("opens the column menu on right-click and toggles a column on, persisting to the cookie", () => {
    render();
    const thead = container.querySelector("thead") as HTMLElement;
    act(() => {
      thead.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, clientX: 40, clientY: 40 }));
    });

    const item = menuItems().find((b) => b.title.startsWith("comments on this version"));
    expect(item, "menu lists every registry column").toBeTruthy();
    expect(item!.getAttribute("aria-checked")).toBe("false");

    act(() => item!.click());

    expect(headers()).toContain("comments");
    // Persistence: the cookie the next SSR render will read back.
    const restored = parseColumnPrefs(
      document.cookie.split(";").map((c) => c.trim()).find((c) => c.startsWith(`${COLUMN_COOKIE}=`))?.slice(COLUMN_COOKIE.length + 1),
    );
    expect(restored.hidden).not.toContain("comments");
  });

  it("hides the MIME subline under `type` once the content type has its own column", () => {
    render();
    const typeCellText = Array.from(container.querySelectorAll("tbody td"))
      .map((td) => td.textContent ?? "")
      .join("|");
    expect(typeCellText).toContain("text/markdown"); // subline present by default

    render(toggleColumn(defaultColumnPrefs(), "content_type"));
    const occurrences = Array.from(container.querySelectorAll("tbody td")).filter((td) =>
      (td.textContent ?? "").includes("text/markdown"),
    );
    expect(occurrences.length, "MIME type must not be shown twice in one row").toBe(1);
  });

  it("shows an em dash, not 0, when the server did not compute comment counts", () => {
    render(toggleColumn(defaultColumnPrefs(), "comments"), [
      row({ comment_count: undefined, open_thread_count: undefined }),
    ]);
    const cells = Array.from(container.querySelectorAll("tbody td")).map((td) => td.textContent);
    expect(cells).toContain("—");
  });

  // The drill-in is one document's version history, where "which version was
  // the discussion on?" is the point — so it pins `comments` on even though
  // the catalog keeps it opt-in.
  it("pins the comments column in the single-slug drill-in", () => {
    nav.search = "slug=weekly-report";
    render(); // default prefs: comments is hidden everywhere else
    expect(headers()).toContain("comments");
    const cells = Array.from(container.querySelectorAll("tbody td")).map((td) => td.textContent);
    expect(cells.join("|")).toContain("4");
  });

  it("leaves the stored pref alone while a column is pinned", () => {
    nav.search = "slug=weekly-report";
    render();
    const thead = container.querySelector("thead") as HTMLElement;
    act(() => {
      thead.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, clientX: 40, clientY: 40 }));
    });
    const item = menuItems().find((b) => b.title.startsWith("comments on this version"));
    // Reads as on, and as locked — an enabled checkbox here would appear to do
    // nothing, since the view shows the column either way.
    expect(item!.getAttribute("aria-checked")).toBe("true");
    expect(item!.disabled, "a pinned column's menu row must not be clickable").toBe(true);

    // Pinning is a view decision, not a preference: no cookie is written, so
    // navigating back to the catalog still finds comments hidden.
    expect(document.cookie).not.toContain(COLUMN_COOKIE);
  });

  it("gives every column a resize grip and a <col> to size", () => {
    render();
    const grips = container.querySelectorAll('thead [role="separator"]');
    const colCount = container.querySelectorAll("colgroup col").length;
    expect(grips.length).toBe(headers().length - 2); // every column but the bookmark and ⋮ cells
    expect(colCount).toBe(grips.length + 2);
  });
});

// The header pins to the top of the row area while the rows scroll under it.
// That only works because the catalog is an app shell: the table's wrapper is
// the one scrolling box (it has to be — it already scrolls horizontally, and a
// sticky cell sticks to its nearest scrollport, not to the document). These
// tests pin that structure, because it is invisible in a screenshot and easy
// to undo by "simplifying" a class list.
describe("CatalogTable sticky header", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    document.cookie = `${COLUMN_COOKIE}=; path=/; max-age=0`;
    nav.search = "";
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    nav.search = "";
  });

  const render = (page = 1, rows = [row()]) => {
    act(() => {
      root.render(
        <CatalogTable
          rows={rows}
          total={rows.length}
          page={page}
          me={null}
          initialColumns={defaultColumnPrefs()}
        />,
      );
    });
  };

  const scroller = () =>
    container.querySelector("div.overflow-auto") as HTMLDivElement | null;

  it("scrolls the rows in one box that the header can stick to", () => {
    render();
    const box = scroller();
    expect(box, "the rows need exactly one scrolling ancestor").toBeTruthy();
    // Both axes on the same element: vertical for the sticky header, and
    // horizontal because the columns can sum past the viewport.
    expect(box!.className).toContain("overflow-auto");
    // Bounded height, or it grows with the rows and never scrolls.
    expect(box!.className).toContain("flex-1");
    expect(box!.className, "min-height:auto would defeat flex-1").toContain("min-h-0");
    expect(box!.contains(container.querySelector("table"))).toBe(true);
    // Keyboard users must be able to scroll it (Safari won't focus it on its own).
    expect(box!.getAttribute("tabindex")).toBe("0");
  });

  it("keeps the shell a bounded column so the scroll box has room to be bounded", () => {
    render();
    const shell = container.firstElementChild as HTMLElement;
    expect(shell.className).toContain("flex-col");
    expect(shell.className).toContain("min-h-0");
    // The chrome above and below the scroll box must not be squeezed by it.
    expect((container.querySelector("nav") as HTMLElement).className).toContain("shrink-0");
  });

  it("pins every header cell, including the ⋮ and drill-in actions cells", () => {
    nav.search = "slug=weekly-report"; // drill-in adds the actions header
    render();
    const ths = Array.from(container.querySelectorAll("thead th"));
    expect(ths.map((t) => t.textContent).join("|")).toContain("actions");
    for (const th of ths) {
      expect(th.className, `${th.textContent} must be sticky`).toContain("sticky");
      expect(th.className).toContain("top-0");
      // Opaque, or the rows scroll through the header. The <thead>'s own
      // background is no help: it scrolls out from under a pinned cell.
      expect(th.className, `${th.textContent} must be opaque`).toContain("bg-neutral-50");
    }
  });

  it("draws the header rule as a shadow, since a collapsed border would stay behind", () => {
    render();
    const thead = container.querySelector("thead") as HTMLElement;
    expect(thead.className, "the rule moved to the cells").not.toContain("border-b");
    for (const th of Array.from(container.querySelectorAll("thead th"))) {
      expect((th as HTMLElement).style.boxShadow).toContain("inset 0 -1px 0 0");
    }
  });

  it("rewinds the scroll box when the rows are swapped out by a navigation", () => {
    render(1);
    const box = scroller()!;
    box.scrollTop = 420;
    // Paging is a URL navigation (?page=2), which is what the rewind keys off
    // — the prop follows the URL, never moves on its own.
    nav.search = "page=2";
    render(2);
    expect(box.scrollTop, "page 2 must open at the top of the list").toBe(0);
  });
});

describe("headerShadow", () => {
  it("always draws the header rule", () => {
    expect(headerShadow(false, false)).toBe("inset 0 -1px 0 0 var(--color-neutral-200)");
  });

  it("layers the reorder drop mark on top of the rule instead of replacing it", () => {
    const before = headerShadow(true, false);
    expect(before).toContain("inset 0 -1px 0 0"); // rule survives the drag
    expect(before).toContain("inset 2px 0 0 0 rgb(37 99 235)");
    expect(headerShadow(false, true)).toContain("inset -2px 0 0 0 rgb(37 99 235)");
  });
});

describe("CatalogTable resize grip vs the sticky header", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    document.cookie = `${COLUMN_COOKIE}=; path=/; max-age=0`;
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    act(() => {
      root.render(
        <CatalogTable rows={[row()]} total={1} page={1} me={null} initialColumns={defaultColumnPrefs()} />,
      );
    });
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
  });

  // A sticky cell is always a stacking context, so nothing inside a header
  // cell can paint (or be hit) above the *next* header cell. The grip used to
  // hang 4px past the border and lost exactly those 4px to its neighbour —
  // grabbing them started a reorder drag instead of a resize.
  it("keeps the grip inside its own cell", () => {
    const grips = Array.from(
      container.querySelectorAll('thead [role="separator"]'),
    ) as HTMLElement[];
    expect(grips.length).toBeGreaterThan(0);
    for (const g of grips) {
      expect(g.className, "no overhang into the next sticky cell").not.toMatch(/right-\[-/);
      expect(g.className).toContain("right-0");
    }
  });
});

describe("CatalogTable review fixes", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    document.cookie = `${COLUMN_COOKIE}=; path=/; max-age=0`;
    nav.search = "";
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    nav.search = "";
  });

  // jsdom implements PointerEvent but not the pointer-capture methods the
  // resize grip calls, so they are stubbed per element rather than the
  // component being made defensive about a real browser API.
  const firstGrip = () => {
    const g = container.querySelector('thead [role="separator"]') as HTMLElement;
    Object.assign(g, {
      setPointerCapture: () => {},
      hasPointerCapture: () => false,
      releasePointerCapture: () => {},
    });
    return g;
  };

  const render = (rows = [row()], initialColumns = defaultColumnPrefs()) => {
    act(() => {
      root.render(
        <CatalogTable rows={rows} total={rows.length} page={1} me={null} initialColumns={initialColumns} />,
      );
    });
  };

  // A thread whose comments were all deleted is still open — pgstore counts it
  // that way on purpose — so zero comments can coexist with an open thread.
  it("marks an open thread even when every comment in it was deleted", () => {
    render([row({ comment_count: 0, open_thread_count: 1 })], toggleColumn(defaultColumnPrefs(), "comments"));
    const cell = Array.from(container.querySelectorAll("tbody td")).find((td) =>
      (td.textContent ?? "").includes("●"),
    );
    expect(cell, "the amber unresolved marker must still show at 0 comments").toBeTruthy();
    expect(cell!.querySelector("[title]")?.getAttribute("title")).toContain("1 unresolved thread");
  });

  it("still shows a plain 0 when there is nothing outstanding", () => {
    render([row({ comment_count: 0, open_thread_count: 0 })], toggleColumn(defaultColumnPrefs(), "comments"));
    const texts = Array.from(container.querySelectorAll("tbody td")).map((td) => td.textContent);
    expect(texts).toContain("0");
    expect(texts.join("|")).not.toContain("●");
  });

  // The browser fires pointercancel when it takes the gesture over (a touch
  // that becomes a pan of the scroll box). Without a listener the drag never
  // ends: the column stays dimmed and the next pointerup anywhere completes a
  // reorder the user abandoned.
  it("abandons a reorder on pointercancel instead of leaving it armed", () => {
    render();
    const th = container.querySelector('thead th[data-col="title"]') as HTMLElement;
    const order = () =>
      Array.from(container.querySelectorAll("thead th[data-col]")).map((e) =>
        e.getAttribute("data-col"),
      );
    const before = order();

    act(() => {
      th.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 0, clientX: 100 }));
      window.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, clientX: 400 }));
    });
    expect(th.className, "the dragged column dims while the drag is live").toContain("opacity-40");

    act(() => {
      window.dispatchEvent(new PointerEvent("pointercancel", { bubbles: true, clientX: 400 }));
    });
    expect(th.className, "cancel must clear the drag state").not.toContain("opacity-40");
    expect(order(), "a cancelled drag must not reorder").toEqual(before);

    // Listeners are gone: a stray pointerup no longer finishes the drag.
    act(() => {
      window.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, clientX: 400 }));
    });
    expect(order()).toEqual(before);
    expect(document.cookie).not.toContain(`${COLUMN_COOKIE}=`);
  });


  // A click is not a resize. beginResize seeds the width from what is on
  // screen, which is usually wider than the stored value (the table is
  // min-w-full and stretches columns to fill), so committing on a bare click
  // pinned the column at its stretched width and stopped it flexing.
  it("does not persist a width when the grip is clicked but never dragged", () => {
    render();
    const grip = firstGrip();
    act(() => {
      grip.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 0, clientX: 200 }));
      grip.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, clientX: 200 }));
    });
    expect(document.cookie, "a click must leave no width preference").not.toContain(
      `${COLUMN_COOKIE}=`,
    );
  });

  it("still persists a width when the grip is actually dragged", () => {
    render();
    const grip = firstGrip();
    act(() => {
      grip.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 0, clientX: 200 }));
      // A wide drag on purpose: jsdom reports every rect as 0×0, so the seed
      // width clamps to the column minimum and a small delta would clamp
      // straight back to it — indistinguishable from not having moved.
      grip.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, clientX: 900 }));
      grip.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, clientX: 900 }));
    });
    expect(document.cookie).toContain(`${COLUMN_COOKIE}=`);
  });

  it("rewinds the scroll box when a filter toggle swaps the rows out", () => {
    render();
    const box = container.querySelector("div.overflow-auto") as HTMLDivElement;
    box.scrollTop = 300;
    nav.search = "arch=1"; // show-archived toggle: same page, different rows
    render();
    expect(box.scrollTop, "toggling a filter must return to the top").toBe(0);
  });
});

describe("CatalogTable reorder drag vs the sort click", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    document.cookie = `${COLUMN_COOKIE}=; path=/; max-age=0`;
    nav.search = "";
    nav.pushed = [];
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    nav.search = "";
    nav.pushed = [];
  });

  const render = () => {
    act(() => {
      root.render(
        <CatalogTable rows={[row()]} total={1} page={1} me={null} initialColumns={defaultColumnPrefs()} />,
      );
    });
  };

  // A drag that ends away from its own header never produces a click on any
  // sort button (a native click needs pointerdown and pointerup inside the
  // same element), so arming the suppression flag there leaves it stale — and
  // the next activation that DOESN'T pass through pointerdown, a keyboard
  // Enter on the sort button, gets silently eaten.
  it("does not swallow a keyboard sort after a drag that ends away from the source header", () => {
    render();
    const th = container.querySelector('thead th[data-col="title"]') as HTMLElement;
    act(() => {
      th.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 0, clientX: 100 }));
      window.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, clientX: 400 }));
      // Released over the row area: the pointerup's target is not the header.
      window.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, clientX: 400 }));
    });
    // Keyboard activation fires a click with no preceding pointerdown, so the
    // defensive clear in beginHeaderDrag never runs for it.
    const sortBtn = th.querySelector("button") as HTMLButtonElement;
    act(() => {
      sortBtn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(nav.pushed, "a sort after an abandoned drag must not be swallowed").toHaveLength(1);
  });

  // The case the flag exists for — do not regress it while fixing the above:
  // a drag that returns to its own sort button DOES produce a click (down and
  // up share the button), and that click must not re-sort the column.
  it("still swallows the click that ends a drag returning to its own sort button", () => {
    render();
    const th = container.querySelector('thead th[data-col="title"]') as HTMLElement;
    const sortBtn = th.querySelector("button") as HTMLButtonElement;
    act(() => {
      sortBtn.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 0, clientX: 100 }));
      window.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, clientX: 400 }));
      sortBtn.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, clientX: 100 }));
      // The browser fires this because pointerdown and pointerup share the button.
      sortBtn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(nav.pushed, "the click that ends a reorder drag must not sort").toHaveLength(0);
    // And the suppression is consumed, not left armed for the next activation.
    act(() => {
      sortBtn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(nav.pushed, "only the drag-ending click is suppressed").toHaveLength(1);
  });

  // The drag's finish closure captures prefs from the render that started the
  // gesture. Anything applied mid-drag (the column menu stays usable — it
  // opens on right-click, which never enters the drag path) must survive the
  // reorder commit.
  it("keeps a column toggled during the drag when the reorder commits", () => {
    render();
    const colOrder = () =>
      Array.from(container.querySelectorAll("thead th[data-col]")).map((e) => e.getAttribute("data-col"));
    const firstCol = colOrder()[0]!;
    const th = container.querySelector('thead th[data-col="type"]') as HTMLElement;

    act(() => {
      th.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 0, clientX: 100 }));
      // jsdom reports every rect as 0×0, so clientX 0 is the one coordinate
      // that lands "before" the first header — a valid drop target.
      window.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, clientX: 0 }));
    });

    // Mid-drag, toggle a column on through the menu.
    act(() => {
      (container.querySelector("thead") as HTMLElement).dispatchEvent(
        new MouseEvent("contextmenu", { bubbles: true, clientX: 40, clientY: 40 }),
      );
    });
    const item = (
      Array.from(document.querySelectorAll('[role="menuitemcheckbox"]')) as HTMLButtonElement[]
    ).find((b) => b.title.startsWith("comments on this version"))!;
    act(() => item.click());

    act(() => {
      window.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, clientX: 0 }));
    });

    const restored = parseColumnPrefs(
      document.cookie
        .split(";")
        .map((c) => c.trim())
        .find((c) => c.startsWith(`${COLUMN_COOKIE}=`))
        ?.slice(COLUMN_COOKIE.length + 1),
    );
    expect(restored.hidden, "the mid-drag toggle must survive the reorder commit").not.toContain("comments");
    expect(restored.order.indexOf("type"), "and the reorder itself must still commit").toBeLessThan(
      restored.order.indexOf(firstCol as never),
    );
  });
});

// Revealing the search bar is a client-only concern: `find=1` is UI-only, so
// routing through it made every `/` wait on a full re-render of a
// force-dynamic page before the box appeared. These pin the box to the
// keypress and pin the no-navigation contract that makes it instant.
describe("CatalogTable search bar", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    nav.search = "";
    nav.pushed.length = 0;
    window.history.replaceState(null, "", "/");
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
  });

  // The open flag is shared with the rail's SEARCH item, so it lives in the
  // shell that spans both — the bar only opens under that provider.
  const render = () => {
    act(() => {
      root.render(
        <RailModeShell>
          <CatalogTable rows={[row()]} total={1} page={1} me={null} initialColumns={defaultColumnPrefs()} />
        </RailModeShell>,
      );
    });
  };

  const searchBox = () => container.querySelector('input[name="q"]') as HTMLInputElement | null;

  const pressSlash = () =>
    act(() => {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "/", bubbles: true }));
    });

  it("reveals and focuses the box on / without a router navigation", () => {
    render();
    expect(searchBox(), "the bar is hidden until asked for").toBeNull();

    pressSlash();

    expect(searchBox(), "/ must reveal the box in the same commit").not.toBeNull();
    expect(document.activeElement, "and put the caret in it").toBe(searchBox());
    expect(nav.pushed, "no navigation: find=1 never changed the row set").toEqual([]);
    expect(window.location.search, "the URL still records it, shallowly").toBe("?find=1");
  });

  it("closes an empty bar without a router navigation", () => {
    render();
    pressSlash();
    nav.pushed.length = 0;

    const close = Array.from(container.querySelectorAll("button")).find((b) =>
      (b.textContent ?? "").includes("close"),
    )!;
    act(() => close.click());

    expect(searchBox(), "the bar goes away").toBeNull();
    expect(nav.pushed, "nothing the server queried on changed").toEqual([]);
    expect(window.location.search, "and find=1 is dropped from the URL").toBe("");
  });

  it("still navigates when closing drops an active query", () => {
    nav.search = "q=budget";
    render();
    expect(searchBox(), "an active query keeps the bar visible on its own").not.toBeNull();

    const close = Array.from(container.querySelectorAll("button")).find((b) =>
      (b.textContent ?? "").includes("close"),
    )!;
    act(() => close.click());

    expect(nav.pushed, "clearing q changes the row set, so the server must re-query").toHaveLength(1);
    expect(nav.pushed[0]).not.toContain("q=budget");
  });

  // `page` survives a shallow open/close. The navigating paths all drop it
  // because they change the row set; these do not, so dropping it would leave
  // page 2's rows under a page-1 URL.
  it("leaves the page number alone when opening and closing shallowly", () => {
    nav.search = "page=2";
    window.history.replaceState(null, "", "/?page=2");
    render();

    pressSlash();
    expect(window.location.search, "opening keeps you on the page you were reading").toBe(
      "?page=2&find=1",
    );

    const close = Array.from(container.querySelectorAll("button")).find((b) =>
      (b.textContent ?? "").includes("close"),
    )!;
    act(() => close.click());
    expect(window.location.search, "and so does closing").toBe("?page=2");
    expect(nav.pushed, "neither touched the server").toEqual([]);
  });
});

// Phones get cards instead of the table (the columns sum past any phone
// width). Both renderings are in the DOM at once — which one you see is a CSS
// breakpoint — so these assert on the card container, and the table tests
// above assert on thead/tbody.
describe("CatalogTable mobile cards", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    document.cookie = `${COLUMN_COOKIE}=; path=/; max-age=0`;
    nav.search = "";
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    nav.search = "";
  });

  const render = (rows = [row()], me: Parameters<typeof CatalogTable>[0]["me"] = null) => {
    act(() => {
      root.render(
        <CatalogTable rows={rows} total={rows.length} page={1} me={me} initialColumns={defaultColumnPrefs()} />,
      );
    });
  };

  // The card list is the only child of this box, so scoping to it proves the
  // fields are on the CARD and not just somewhere in the table.
  const cards = () => container.querySelector("div.sm\\:hidden") as HTMLElement;
  const cardEls = () => Array.from(cards().children) as HTMLElement[];

  it("renders one card per row carrying every field the table spreads across columns", () => {
    render();
    expect(cardEls()).toHaveLength(1);
    const text = cards().textContent ?? "";
    expect(text).toContain("Weekly report"); // title
    expect(text).toContain("weekly-report"); // slug
    expect(text).toContain("v3"); // version
    expect(text).toContain("TEXT"); // type
    expect(text).toContain("report"); // label
    expect(text).toContain("topic:platform"); // scope
    expect(text).toContain("2 KB"); // size
    expect(text).toContain("text/markdown"); // content type
    // The title links to the version-pinned slug URL, like the table's does.
    const title = cards().querySelector("a") as HTMLAnchorElement;
    expect(title.getAttribute("href")).toBe("/s/weekly-report/3");
  });

  // The table's horizontal scroll came from its own width; hiding it below
  // `sm` is what removes the side-scroll, so the class is the contract.
  it("hides the table where the cards show, and vice versa", () => {
    render();
    const table = container.querySelector("table") as HTMLTableElement;
    expect(table.className).toContain("hidden");
    expect(table.className).toContain("sm:table");
    expect(cards().className).toContain("sm:hidden");
  });

  it("links an APP row to the running app from the card too", () => {
    render([row({ artifact_type: "APP", named_slug: "dash", version: 2 })]);
    const hrefs = Array.from(cards().querySelectorAll("a")).map((a) => a.getAttribute("href"));
    expect(hrefs).toContain("/app/dash/2");
  });

  it("falls back to the uuid when a row has no slug", () => {
    render([row({ named_slug: null, version: null })]);
    const text = cards().textContent ?? "";
    expect(text).toContain("11111111-2222-3333-4444-555555555555");
    const title = cards().querySelector("a") as HTMLAnchorElement;
    expect(title.getAttribute("href")).toBe("/a/11111111-2222-3333-4444-555555555555");
    // No "v" line for a version-less row — never "vnull".
    expect(text).not.toContain("null");
  });

  // Archive is a drill-in affordance in the table (its own actions column);
  // the card has to carry it in the same view, under the same permission.
  it("offers archive on the card only in the drill-in, and only to someone who may", () => {
    render();
    expect(cards().querySelector("button"), "no archive control on the plain listing").toBeNull();

    nav.search = "slug=weekly-report";
    render();
    const btn = cards().querySelector("button") as HTMLButtonElement;
    expect(btn.textContent).toContain("archive");
    expect(btn.disabled, "a stranger cannot archive someone else's artifact").toBe(true);

    // The row's own creator: canActOn is creator-or-admin, so this is the
    // non-admin half of that check.
    render([row()], { email: "sam@example.com", name: "Sam", is_admin: false, permissions: [] });
    expect((cards().querySelector("button") as HTMLButtonElement).disabled).toBe(false);
  });

  it("does not offer archive to a person a service principal credited", () => {
    nav.search = "slug=weekly-report";
    render([row({ asserted_by: "svc@sa.arti.invalid" })], { email: "sam@example.com", name: "Sam", is_admin: false, permissions: [] });
    expect((cards().querySelector("button") as HTMLButtonElement).disabled).toBe(true);
  });

  it("marks an archived row on the card and offers to restore it", () => {
    nav.search = "slug=weekly-report";
    render([row({ deleted_at: "2026-08-01T00:00:00Z" })]);
    const text = cards().textContent ?? "";
    expect(text).toContain("archived");
    expect(cards().querySelector("button")!.textContent).toContain("unarchive");
  });
});
