// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { mountCommentsOverlay, type CommentsApi } from "./commentsOverlay";
import type { ThreadDTO } from "./arti";
import { MAX_SECONDS, type Dictation, type DictationHandlers } from "./dictation";

class TestResizeObserver {
  observe() {}
  disconnect() {}
}

const thread = (anchor: ThreadDTO["anchor"], id: string): ThreadDTO => ({
  id,
  anchor,
  status: "open",
  created_by: "test@example.com",
  created_at: "2026-01-01T00:00:00Z",
  comments: [
    {
    id: `${id}-comment`,
      author: "test@example.com",
      author_name: "Test",
      body: "Test comment",
      created_at: "2026-01-01T00:00:00Z",
    },
  ],
});

describe("comments overlay reflow", () => {
  afterEach(() => {
    document.documentElement.innerHTML = "";
    vi.restoreAllMocks();
  });

  it("repositions text cards and wires rendered Mermaid media after asynchronous replacement", async () => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      callback(0);
      return 0;
    });
    let markTop = 120;
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML =
      '<p>Before diagram</p><div class="mermaid" data-arti-zoom data-mermaid-placeholder><pre>flowchart TD</pre></div><img src="image.png" alt="Later image"><p>Below diagram</p>';
    document.body.append(doc);
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (this.matches("article")) return new DOMRect(0, 0, 800, 1000);
      if (this.matches("mark")) return new DOMRect(0, markTop, 100, 20);
      if (this.matches(".mermaid")) {
        const rendered = this.hasAttribute("data-mermaid-rendered");
        return new DOMRect(100, 300, 400, rendered ? 200 : 20);
      }
      if (this.matches("img")) return new DOMRect(100, 700, 400, 200);
      return new DOMRect(0, 0, 100, 20);
    });

    const api: CommentsApi = {
      list: async () => ({
        threads: [
          thread({ type: "text", quote: "Below diagram" }, "text-thread"),
          thread({ type: "pin", media: 1, rx: 0.5, ry: 0.5 }, "pin-thread"),
        ],
      }),
      create: vi.fn(),
      reply: vi.fn(),
      resolve: vi.fn(),
      reopen: vi.fn(),
      del: vi.fn(),
      edit: vi.fn(),
    };
    const dispose = mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      allowPin: true,
      api,
    });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    const card = document.querySelector<HTMLElement>("[data-tid='text-thread']")!;
    const before = card.style.top;
    const pin = document.querySelector<HTMLElement>("[data-pintid='pin-thread']")!;
    const pinBefore = `${pin.style.left},${pin.style.top}`;

    markTop = 420;
    const media = doc.querySelector<HTMLElement>(".mermaid")!;
    media.innerHTML = "<svg><text>Rendered</text></svg>";
    media.dataset.mermaidRendered = "true";
    await new Promise((resolve) => setTimeout(resolve, 300));

    expect(card.style.top).not.toBe(before);
    expect(`${pin.style.left},${pin.style.top}`).toBe(pinBefore);
    media.click();
    expect(document.querySelector(".ac-lb svg text")?.textContent).toBe("Rendered");
    dispose();
  });

  it("drags the control rail vertically and remembers the position globally", async () => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      callback(0);
      return 0;
    });
    localStorage.removeItem("arti-cmt-rail-y");
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>Some prose</p>";
    document.body.append(doc);
    const api: CommentsApi = {
      list: async () => ({ threads: [] }),
      create: vi.fn(),
      reply: vi.fn(),
      resolve: vi.fn(),
      reopen: vi.fn(),
      del: vi.fn(),
      edit: vi.fn(),
    };
    const mount = () =>
      mountCommentsOverlay({
        container: doc,
        artifactId: "artifact",
        me: { email: "test@example.com", name: "Test", is_admin: false },
        allowPin: true,
        api,
      });

    let dispose = mount();
    await Promise.resolve();
    const rail = () => document.querySelector<HTMLElement>(".ac-fabs")!;
    // Default: centered by the stylesheet, no inline top.
    expect(rail().style.top).toBe("");

    const grip = document.querySelector<HTMLElement>("[data-rail-grip]")!;
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 300, 26, 100));
    grip.dispatchEvent(new MouseEvent("pointerdown", { clientY: 300, bubbles: true }));
    window.dispatchEvent(new MouseEvent("pointermove", { clientY: 380 }));
    window.dispatchEvent(new MouseEvent("pointerup", { clientY: 380 }));
    const moved = rail().style.top;
    expect(moved).not.toBe("");
    expect(rail().style.transform).toBe("none");
    expect(localStorage.getItem("arti-cmt-rail-y")).toBeTruthy();

    // Remount (a different artifact) — the position is a screen preference, so
    // it comes back.
    dispose();
    dispose = mount();
    await Promise.resolve();
    expect(rail().style.top).toBe(moved);

    // The click that ends a mouse drag must NOT recenter the rail (detail>=1).
    document.querySelector<HTMLElement>("[data-rail-grip]")!.dispatchEvent(new MouseEvent("click", { bubbles: true, detail: 1 }));
    expect(rail().style.top).toBe(moved);

    // Arrow keys nudge, and only while the handle itself has focus.
    const withGrip = document.querySelector<HTMLElement>("[data-rail-grip]")!;
    const nudge = new KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true, cancelable: true });
    withGrip.dispatchEvent(nudge);
    expect(nudge.defaultPrevented).toBe(true); // page scroll suppressed, but only here
    expect(rail().style.top).not.toBe(moved);
    const scroll = new KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true, cancelable: true });
    rail().querySelector<HTMLElement>('[data-fab="comments"]')!.dispatchEvent(scroll);
    expect(scroll.defaultPrevented).toBe(false); // the other rail buttons still scroll

    // Dragging far past the top edge stores the CLAMPED position, not the raw
    // one: an out-of-range fraction is rejected on load, which used to snap the
    // rail back to center on the next mount.
    withGrip.dispatchEvent(new MouseEvent("pointerdown", { clientY: 300, bubbles: true }));
    window.dispatchEvent(new MouseEvent("pointermove", { clientY: -4000 }));
    window.dispatchEvent(new MouseEvent("pointerup", { clientY: -4000 }));
    const parked = rail().style.top;
    const stored = Number(localStorage.getItem("arti-cmt-rail-y"));
    expect(stored).toBeGreaterThan(0);
    expect(stored).toBeLessThan(1);
    dispose();
    dispose = mount();
    await Promise.resolve();
    expect(rail().style.top).toBe(parked); // survived the remount

    // Keyboard activation (Enter/Space → click with detail 0) recenters, and so
    // does a double-click.
    document.querySelector<HTMLElement>("[data-rail-grip]")!.dispatchEvent(new MouseEvent("click", { bubbles: true, detail: 0 }));
    expect(rail().style.top).toBe("");
    expect(localStorage.getItem("arti-cmt-rail-y")).toBeNull();
    dispose();
  });

  it("opens the comment named by the ?comment= param when the page's hash belongs to the document", async () => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      callback(0);
      return 0;
    });
    HTMLElement.prototype.scrollIntoView = vi.fn();
    window.history.replaceState(null, "", "/?ctx=fullpage&comment=text-thread-comment#slide=3");
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>Below diagram</p>";
    document.body.append(doc);

    const dispose = mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      allowPin: true,
      api: {
        list: async () => ({ threads: [thread({ type: "text", quote: "Below diagram" }, "text-thread")] }),
        create: vi.fn(),
        reply: vi.fn(),
        resolve: vi.fn(),
        reopen: vi.fn(),
        del: vi.fn(),
        edit: vi.fn(),
      },
    });
    await vi.waitFor(() =>
      expect(document.querySelector("[data-tid='text-thread']")?.classList.contains("ac-active")).toBe(true),
    );
    dispose();
    window.history.replaceState(null, "", "/");
  });

  it("cycles a text card lean → full → icon → lean when its body is clicked", async () => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      callback(0);
      return 0;
    });
    // jsdom has no layout, so scrollIntoView (called when a thread opens) is unimplemented.
    HTMLElement.prototype.scrollIntoView = vi.fn();
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>Below diagram</p>";
    document.body.append(doc);

    const api: CommentsApi = {
      list: async () => ({ threads: [thread({ type: "text", quote: "Below diagram" }, "text-thread")] }),
      create: vi.fn(),
      reply: vi.fn(),
      resolve: vi.fn(),
      reopen: vi.fn(),
      del: vi.fn(),
      edit: vi.fn(),
    };
    const dispose = mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      allowPin: true,
      api,
    });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();

    const cardBody = () => document.querySelector<HTMLElement>("[data-tid='text-thread']");
    // lean: a collapsed card with no reply box.
    expect(cardBody()!.classList.contains("ac-active")).toBe(false);
    expect(cardBody()!.querySelector(".ac-reply")).toBeNull();

    // lean → full
    cardBody()!.click();
    expect(cardBody()!.classList.contains("ac-active")).toBe(true);
    expect(cardBody()!.querySelector(".ac-reply")).not.toBeNull();

    // A click on the comment TEXT does not collapse straight away — it waits a
    // double-click interval so word-select still works.
    vi.useFakeTimers();
    const selection = vi.spyOn(window, "getSelection").mockReturnValue(null);
    cardBody()!.querySelector<HTMLElement>(".ac-text")!.click();
    expect(cardBody()!.classList.contains("ac-active")).toBe(true); // still open

    // …and if a selection lands during that wait (i.e. it WAS a double-click),
    // the collapse is abandoned and the card stays open with the word selected.
    const text = cardBody()!.querySelector<HTMLElement>(".ac-text")!;
    selection.mockReturnValue({
      isCollapsed: false,
      rangeCount: 1,
      getRangeAt: () => ({ commonAncestorContainer: text }),
    } as unknown as Selection);
    vi.advanceTimersByTime(500);
    expect(cardBody()!.classList.contains("ac-active")).toBe(true);

    // A pending collapse must not survive a click on a control: clicking into
    // the reply box after a text click has to cancel it, or the card tucks
    // itself away mid-reply.
    selection.mockReturnValue(null);
    cardBody()!.querySelector<HTMLElement>(".ac-text")!.click();
    cardBody()!.querySelector<HTMLTextAreaElement>(".ac-reply textarea")!.click();
    vi.advanceTimersByTime(2000);
    expect(cardBody()!.classList.contains("ac-active")).toBe(true);

    // A plain single click on the text, with no selection following, collapses
    // once the wait is over — but not before.
    cardBody()!.querySelector<HTMLElement>(".ac-text")!.click();
    vi.advanceTimersByTime(400);
    expect(cardBody()).not.toBeNull(); // still there inside a real double-click window
    vi.advanceTimersByTime(200);
    expect(cardBody()).toBeNull();
    vi.useRealTimers();

    // icon → lean, then full again, to check the non-text path collapses with
    // no wait at all.
    document.querySelector<HTMLElement>("[data-mintid='text-thread']")!.click();
    expect(cardBody()!.classList.contains("ac-active")).toBe(false);
    expect(cardBody()!.querySelector(".ac-reply")).toBeNull();
    cardBody()!.click();
    expect(cardBody()!.classList.contains("ac-active")).toBe(true);

    // full → icon, immediately: this click lands on the card itself, not on
    // selectable text.
    cardBody()!.click();
    expect(cardBody()).toBeNull();
    const marker = document.querySelector<HTMLElement>("[data-mintid='text-thread']")!;
    expect(marker).not.toBeNull();

    // icon → lean
    marker.click();
    expect(cardBody()!.classList.contains("ac-active")).toBe(false);
    expect(cardBody()!.querySelector(".ac-reply")).toBeNull();
    dispose();
  });
});

// The overlay is injected into pages it doesn't own — a served HTML artifact is
// arbitrary author markup with no reset, so box-sizing is the CSS default of
// content-box unless our own stylesheet says otherwise. Every fixed size in the
// overlay's CSS is written as a border-box total (CARD_WIDTH is the width
// commentsGeometry.ts computes the doc shift from, padding and border
// included), and the edit composer is `width:100%` inside the card's text
// column. Under content-box the card rendered 26px wider than the shift
// compensated for and the composer's border hung out over the card's own — so
// the reset is load-bearing, and jsdom (no preflight either) is exactly the
// content-box host that catches its removal.
describe("comments overlay box-sizing", () => {
  afterEach(() => {
    document.documentElement.innerHTML = "";
    vi.restoreAllMocks();
  });

  it("sizes its own chrome as border-box on a host page that has no reset", async () => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    // jsdom has no layout, so opening a thread would throw on its scroll-into-view.
    Element.prototype.scrollIntoView ??= () => {};
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>Quoted text</p>";
    document.body.append(doc);
    // Sanity: the host page really is content-box, so a pass below is our CSS.
    expect(getComputedStyle(doc).boxSizing).toBe("content-box");

    const api: CommentsApi = {
      list: async () => ({ threads: [thread({ type: "text", quote: "Quoted text" }, "text-thread")] }),
      create: vi.fn(),
      reply: vi.fn(),
      resolve: vi.fn(),
      reopen: vi.fn(),
      del: vi.fn(),
      edit: vi.fn(),
    };
    const dispose = mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      api,
    });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    const card = document.querySelector<HTMLElement>("[data-tid='text-thread']")!;
    card.click(); // open the thread → full card with the reply composer
    document.querySelector<HTMLElement>("[data-editc]")!.click(); // → edit composer

    expect(getComputedStyle(document.querySelector(".ac-card")!).boxSizing).toBe("border-box");
    expect(getComputedStyle(document.querySelector(".ac-edit-input")!).boxSizing).toBe("border-box");
    expect(getComputedStyle(document.querySelector(".ac-fabs")!).boxSizing).toBe("border-box");
    dispose();
  });
});

// The card's three states differ by exactly what they add: the bubble is a
// count, the concise card is the WHOLE thread, and the full card is the concise
// card plus a composer — whose buttons stay out of the way until you engage it.
describe("comments overlay card states", () => {
  afterEach(() => {
    document.documentElement.innerHTML = "";
    vi.restoreAllMocks();
  });

  const twoComments = (id: string): ThreadDTO => {
    const t = thread({ type: "text", quote: "Quoted text" }, id);
    t.comments.push({
      id: `${id}-comment-2`,
      author: "other@example.com",
      author_name: "Other",
      body: "Second comment",
      created_at: "2026-01-01T00:05:00Z",
    });
    return t;
  };

  const mount = (api: CommentsApi) => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { cb(0); return 0; });
    HTMLElement.prototype.scrollIntoView = vi.fn();
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>Quoted text</p>";
    document.body.append(doc);
    const dispose = mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      api,
    });
    return dispose;
  };

  const api = (over: Partial<CommentsApi> = {}): CommentsApi => ({
    list: async () => ({ threads: [twoComments("text-thread")] }),
    create: vi.fn(),
    reply: vi.fn(),
    resolve: vi.fn(),
    reopen: vi.fn(),
    del: vi.fn(),
    edit: vi.fn(),
    ...over,
  });

  it("shows the whole thread in the concise card, with no composer and no buttons", async () => {
    const dispose = mount(api());
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();

    const card = document.querySelector<HTMLElement>("[data-tid='text-thread']")!;
    expect(card.classList.contains("ac-active")).toBe(false);
    // Every message, not a one-line preview with a "+n more" to click through.
    expect(card.querySelectorAll(".ac-cmt").length).toBe(2);
    expect(card.textContent).toContain("Second comment");
    expect(card.querySelector(".ac-reply")).toBeNull();
    expect(card.querySelector(".ac-acts")).toBeNull();
    // ONE control cluster, not two that merely line up: the first comment's own
    // actions, a hairline, then ✓ resolve and – minimize. Every control is a
    // direct member of that single flex line (bar the grouped comment actions),
    // so they can't drift out of alignment.
    const rows = card.querySelectorAll<HTMLElement>(".ac-cmt");
    // It rides the first comment's ROW, not the card — a card-anchored offset
    // only lands on the name line of a text card (a pin card puts a chip band
    // there first).
    const corner = rows[0].querySelector<HTMLElement>(".ac-cmt-acts.ac-lead")!;
    expect(corner).not.toBeNull();
    expect(card.querySelector(".ac-card-acts")).toBeNull();
    expect([...corner.children].map((c) => c.className)).toEqual(["ac-grp", "ac-ico ac-resolve", "ac-ico"]);
    const grp = corner.querySelector<HTMLElement>(".ac-grp")!;
    expect([...grp.querySelectorAll("button")].map((b) => b.className)).toEqual(["ac-ico ac-edit", "ac-ico ac-del", "ac-ico ac-link"]);
    expect(grp.lastElementChild!.className).toBe("ac-sep");
    expect(corner.querySelector("[data-resolve]")).not.toBeNull();
    expect(corner.querySelector("[data-min]")).not.toBeNull();
    // The second row keeps a plain cluster of its own (link only: it isn't mine
    // to edit or delete), with no card-level controls in it.
    expect(rows[1].querySelector(".ac-cmt-acts")!.className).toBe("ac-cmt-acts");
    expect(rows[1].querySelectorAll(".ac-cmt-acts button").length).toBe(1);
    dispose();
  });

  it("resolves from the concise card's corner without cycling its state", async () => {
    const resolve = vi.fn(async () => {});
    const dispose = mount(api({ resolve }));
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();

    document.querySelector<HTMLElement>("[data-resolve='text-thread']")!.click();
    await Promise.resolve();
    expect(resolve).toHaveBeenCalledWith("text-thread");
    // Resolved threads leave the margin entirely — the click did not merely
    // open the card (which is what a missing stopPropagation would have done).
    expect(document.querySelector("[data-tid='text-thread']")).toBeNull();
    dispose();
  });

  it("reveals the reply button only once the composer is engaged, and enables it only with text", async () => {
    const reply = vi.fn(async () => ({
      id: "new", author: "test@example.com", author_name: "Test", body: "Sent", created_at: "2026-01-01T00:10:00Z",
    }));
    const dispose = mount(api({ reply }));
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();

    const card = () => document.querySelector<HTMLElement>("[data-tid='text-thread']")!;
    // concise → full: the composer appears, its button row does not.
    card().querySelector<HTMLElement>(".ac-text")!.click();
    expect(card().classList.contains("ac-active")).toBe(true);
    const ta = card().querySelector<HTMLTextAreaElement>("[data-reply]")!;
    const send = () => card().querySelector<HTMLButtonElement>("[data-send]")!;
    expect(card().querySelectorAll(".ac-cmt").length).toBe(2); // same thread as concise
    expect(card().classList.contains("ac-composing")).toBe(false);
    expect(send().disabled).toBe(true);

    // focus → the row shows, still disabled because there's nothing to send.
    ta.focus();
    ta.dispatchEvent(new FocusEvent("focus"));
    expect(card().classList.contains("ac-composing")).toBe(true);
    expect(send().disabled).toBe(true);
    // Enter on an empty composer is a no-op, not an empty reply.
    ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    expect(reply).not.toHaveBeenCalled();

    // type → enabled; clear → disabled again.
    ta.value = "A reply";
    ta.dispatchEvent(new Event("input"));
    expect(send().disabled).toBe(false);
    ta.value = "   ";
    ta.dispatchEvent(new Event("input"));
    expect(send().disabled).toBe(true);

    // blur with an empty composer tucks the row away again.
    ta.value = "";
    ta.blur();
    ta.dispatchEvent(new FocusEvent("blur"));
    expect(card().classList.contains("ac-composing")).toBe(false);
    dispose();
  });
});

// A pin thread's card opens with an .ac-chip band, so anything positioned off
// the CARD at a fixed offset lands on the chip rather than on the comment it
// acts on. The cluster therefore rides the first comment's row.
describe("comments overlay pin card chrome", () => {
  afterEach(() => {
    document.documentElement.innerHTML = "";
    vi.restoreAllMocks();
  });

  it("aligns the pin card's controls on its first comment, not on the chip band", async () => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { cb(0); return 0; });
    HTMLElement.prototype.scrollIntoView = vi.fn();
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = '<img src="image.png" alt="An image">';
    document.body.append(doc);
    const dispose = mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      allowPin: true,
      api: {
        list: async () => ({ threads: [thread({ type: "pin", media: 0, rx: 0.5, ry: 0.5 }, "pin-thread")] }),
        create: vi.fn(), reply: vi.fn(), resolve: vi.fn(), reopen: vi.fn(), del: vi.fn(), edit: vi.fn(),
      },
    });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    // A pin thread's card shows only while its pin is open (it floats by the
    // pin rather than sitting in the margin column).
    document.querySelector<HTMLElement>("[data-pintid='pin-thread']")!.click();

    const card = document.querySelector<HTMLElement>("[data-tid='pin-thread']")!;
    expect(card.querySelector(".ac-chip")).not.toBeNull();
    const lead = card.querySelector<HTMLElement>(".ac-cmt-acts.ac-lead")!;
    expect(lead).not.toBeNull();
    // Inside the comment row — so it self-aligns on the name line whatever the
    // card renders above it — and nothing is anchored to the card itself.
    expect(lead.parentElement!.className).toContain("ac-cmt");
    expect(card.querySelector(".ac-card-acts")).toBeNull();
    // Resolve is available; minimize is text-only (a pin has no margin bubble).
    expect(lead.querySelector("[data-resolve]")).not.toBeNull();
    expect(lead.querySelector("[data-min]")).toBeNull();
    dispose();
  });
});

// A served HTML page keeps its own key bindings — a deck pages on Space, an
// editor moves on ArrowDown — and the overlay is injected INTO that page, so
// without isolation those bindings fire while the reader is typing a comment
// (and a page handler that calls preventDefault eats the character outright).
describe("comments overlay keyboard isolation", () => {
  afterEach(() => {
    document.documentElement.innerHTML = "";
    vi.restoreAllMocks();
  });

  const mount = (api: CommentsApi) => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { cb(0); return 0; });
    HTMLElement.prototype.scrollIntoView = vi.fn();
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>Quoted text</p>";
    document.body.append(doc);
    const dispose = mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      api,
    });
    return { dispose, doc };
  };

  const api = (over: Partial<CommentsApi> = {}): CommentsApi => ({
    list: async () => ({ threads: [thread({ type: "text", quote: "Quoted text" }, "text-thread")] }),
    create: vi.fn(), reply: vi.fn(), resolve: vi.fn(), reopen: vi.fn(), del: vi.fn(), edit: vi.fn(),
    ...over,
  });

  // The page's bindings, in every place a page actually puts them: bubble and
  // capture on document, and both phases on window. Registered after the
  // overlay mounts, which is the hard case — a window/capture listener sits on
  // the same node and phase as the shield, so only stopImmediatePropagation
  // keeps it from running.
  const pageKeys = () => {
    const seen: string[] = [];
    const bubble = (e: Event) => seen.push(`doc-bubble:${(e as KeyboardEvent).key}`);
    const capture = (e: Event) => seen.push(`doc-capture:${(e as KeyboardEvent).key}`);
    const win = (e: Event) => seen.push(`win:${(e as KeyboardEvent).key}`);
    const winCapture = (e: Event) => seen.push(`win-capture:${(e as KeyboardEvent).key}`);
    document.addEventListener("keydown", bubble);
    document.addEventListener("keydown", capture, true);
    window.addEventListener("keydown", win);
    window.addEventListener("keydown", winCapture, true);
    return {
      seen,
      off: () => {
        document.removeEventListener("keydown", bubble);
        document.removeEventListener("keydown", capture, true);
        window.removeEventListener("keydown", win);
        window.removeEventListener("keydown", winCapture, true);
      },
    };
  };

  const openComposer = async () => {
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    document.querySelector<HTMLElement>("[data-tid='text-thread'] .ac-text")!.click();
    return document.querySelector<HTMLTextAreaElement>("[data-reply]")!;
  };

  // The @-menu is consulted by the keyboard shield, not by each composer's own
  // handler, because the shield is the only node every composer keystroke is
  // guaranteed to reach and the only one that runs BEFORE the two handlers it
  // re-delivers to. Consulted lower down, Enter picked a suggestion and then
  // also sent the comment, and Escape closed the menu and then cancelled the
  // draft behind it.
  const withPeople = (over: Partial<CommentsApi> = {}) =>
    api({
      people: async () => ({ people: [{ email: "alice@x.com", can_read: true }], can_grant: false, min_query: 2 }),
      ...over,
    });

  const openMenu = async (ta: HTMLTextAreaElement, text = "hi @ali") => {
    ta.focus();
    ta.value = text;
    ta.setSelectionRange(text.length, text.length);
    ta.dispatchEvent(new Event("input", { bubbles: true }));
    await new Promise((r) => setTimeout(r, 260)); // the menu's own debounce
    return document.querySelectorAll(".ac-mm-row").length;
  };

  it("lets the @-menu take Enter without also sending the comment", async () => {
    const reply = vi.fn(async () => ({
      id: "new", author: "test@example.com", author_name: "Test", body: "sent", created_at: "2026-01-01T00:10:00Z",
    }));
    const { dispose } = mount(withPeople({ reply }));
    await Promise.resolve();
    const ta = await openComposer();
    expect(await openMenu(ta)).toBe(1);

    ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
    expect(reply).not.toHaveBeenCalled();
    expect(ta.value).toBe("hi @alice@x.com ");

    // Menu closed: the same key now belongs to the composer again.
    ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
    expect(reply).toHaveBeenCalledTimes(1);
    dispose();
  });

  it("lets the @-menu take Escape without it reaching the overlay behind it", async () => {
    // Escape is the key with a second owner: the overlay spends it cancelling
    // a draft or leaving pin mode. Pin mode is the observable stand-in here —
    // with the menu open, the key must not reach that handler at all.
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { cb(0); return 0; });
    HTMLElement.prototype.scrollIntoView = vi.fn();
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>Quoted text</p>";
    document.body.append(doc);
    const dispose = mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      allowPin: true,
      api: withPeople(),
    });
    await Promise.resolve();

    const pinFab = () => document.querySelector<HTMLElement>("[data-fab='pin']")!;
    const ta = await openComposer();
    pinFab().click();
    expect(pinFab().getAttribute("aria-pressed")).toBe("true");
    expect(await openMenu(ta)).toBe(1);

    ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
    expect(document.querySelectorAll(".ac-mm-row")).toHaveLength(0); // the menu closed
    expect(pinFab().getAttribute("aria-pressed")).toBe("true"); // and nothing else did
    expect(ta.value).toBe("hi @ali");

    // Menu closed: the same key now belongs to the overlay again.
    ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
    expect(pinFab().getAttribute("aria-pressed")).toBe("false");
    dispose();
  });

  it("hides keystrokes typed into a comment box from the page's own handlers", async () => {
    const { dispose } = mount(api());
    await Promise.resolve();
    const ta = await openComposer();
    const page = pageKeys();

    for (const key of [" ", "ArrowDown", "ArrowUp", "PageDown", "k"]) {
      const e = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true });
      ta.dispatchEvent(e);
      // Not merely unhandled — uncancelled, so the character still reaches the
      // textarea. A page handler is what used to swallow it.
      expect(e.defaultPrevented).toBe(false);
    }
    expect(page.seen).toEqual([]);

    page.off();
    dispose();
  });

  it("still delivers the composer's own Enter-to-send while the page is shut out", async () => {
    const reply = vi.fn(async () => ({
      id: "new", author: "test@example.com", author_name: "Test", body: "Sent", created_at: "2026-01-01T00:10:00Z",
    }));
    const { dispose } = mount(api({ reply }));
    await Promise.resolve();
    const ta = await openComposer();
    const page = pageKeys();

    ta.value = "A reply";
    ta.dispatchEvent(new Event("input"));
    const e = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
    ta.dispatchEvent(e);

    expect(reply).toHaveBeenCalledWith("text-thread", "A reply");
    expect(e.defaultPrevented).toBe(true); // no stray newline in the box
    expect(page.seen).toEqual([]); // and the page never saw Enter either

    page.off();
    dispose();
  });

  it("leaves keys typed outside the overlay to the page", async () => {
    const { dispose, doc } = mount(api());
    await Promise.resolve();
    const page = pageKeys();

    doc.dispatchEvent(new KeyboardEvent("keydown", { key: " ", bubbles: true, cancelable: true }));

    expect(page.seen).toEqual(["win-capture: ", "doc-capture: ", "doc-bubble: ", "win: "]);
    page.off();
    dispose();
  });

  it("nudges the rail from the focused grip without the page seeing the arrows", async () => {
    const { dispose } = mount(api());
    await Promise.resolve();
    const fabs = document.querySelector<HTMLElement>(".ac-fabs")!;
    vi.spyOn(fabs, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 400, 44, 100));
    const grip = document.querySelector<HTMLElement>("[data-rail-grip]")!;
    const page = pageKeys();

    grip.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true, cancelable: true }));

    expect(fabs.style.top).toBe("384px"); // 400 − one 16px step
    expect(page.seen).toEqual([]);
    page.off();
    dispose();
  });

  it("stops shielding after teardown", async () => {
    const { dispose } = mount(api());
    await Promise.resolve();
    await openComposer();
    dispose();
    // Teardown removes the real chrome from the DOM, so dispatch from a stand-in
    // that still matches the chrome selector: if the window-capture listener had
    // outlived the overlay, it would swallow this too.
    const ghost = document.createElement("div");
    ghost.className = "ac-layer";
    ghost.innerHTML = "<textarea></textarea>";
    document.documentElement.append(ghost);
    const page = pageKeys();

    ghost.querySelector("textarea")!.dispatchEvent(
      new KeyboardEvent("keydown", { key: " ", bubbles: true, cancelable: true }),
    );

    expect(page.seen).toEqual(["win-capture: ", "doc-capture: ", "doc-bubble: ", "win: "]);
    page.off();
  });
});

// The overlay's chrome is drawn light — translucent white cards over near-black
// text — and it is injected into whatever page is being commented on. Over a
// dark served artifact the blur mixes that dark page into the white, so the
// card lands as a flat gray slab with washed-out text; `ac-dark` on <html>
// swaps the palette. It must key off the HOST page, not the OS preference:
// arti's own viewer is light-only and has to stay light on a dark machine.
describe("comments overlay host theme", () => {
  afterEach(() => {
    document.documentElement.innerHTML = "";
    document.documentElement.className = "";
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  const mount = (paint: (body: HTMLElement) => void) => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { cb(0); return 0; });
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>Quoted text</p>";
    document.body.append(doc);
    paint(document.body);
    return mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      api: {
        list: async () => ({ threads: [thread({ type: "text", quote: "Quoted text" }, "text-thread")] }),
        create: vi.fn(), reply: vi.fn(), resolve: vi.fn(), reopen: vi.fn(), del: vi.fn(), edit: vi.fn(),
      },
    });
  };

  it("switches to the dark palette on a dark page and reverts on teardown", async () => {
    const dispose = mount((body) => { body.style.background = "#1a1a1a"; });
    await Promise.resolve();

    expect(document.documentElement.classList.contains("ac-dark")).toBe(true);

    dispose();
    // The flag lives on the shared <html>, so a disposed overlay must not leave
    // the page (or the overlay that replaces it) wearing it.
    expect(document.documentElement.classList.contains("ac-dark")).toBe(false);
  });

  it("stays light on a light page even when the OS prefers dark", async () => {
    // arti's viewer is light-only, so the OS preference must not get a vote:
    // the page's own white background is the answer.
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener() {}, removeEventListener() {} }));
    const dispose = mount((body) => { body.style.background = "#ffffff"; });
    await Promise.resolve();

    expect(document.documentElement.classList.contains("ac-dark")).toBe(false);
    dispose();
  });

  it("ignores a dark OS on a page that never declared a color scheme", async () => {
    // Nothing painted, default ink: what shows through is the UA canvas, and
    // the canvas stays WHITE on a dark machine for a page that never opted in.
    // Reading the preference here would put dark chrome on a white page.
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener() {}, removeEventListener() {} }));
    const dispose = mount(() => {});
    await Promise.resolve();

    expect(document.documentElement.classList.contains("ac-dark")).toBe(false);
    dispose();
  });

  it("follows a dark OS once the page has opted into both schemes", async () => {
    // `color-scheme: light dark` is arti's own served-markdown stylesheet: the
    // page hands the canvas to the OS preference, so the overlay follows it.
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener() {}, removeEventListener() {} }));
    const dispose = mount(() => { document.documentElement.style.colorScheme = "light dark"; });
    await Promise.resolve();

    expect(document.documentElement.classList.contains("ac-dark")).toBe(true);
    dispose();
    document.documentElement.style.colorScheme = "";
  });

  // A real Window stands in for the parent so both sides of the exchange are
  // identity-checked against the same object the code compares.
  const fakeParent = () => {
    const frame = document.createElement("iframe");
    document.body.append(frame);
    const parent = frame.contentWindow!;
    const posted: unknown[] = [];
    vi.spyOn(parent, "postMessage").mockImplementation((data: unknown) => posted.push(data));
    vi.spyOn(window, "parent", "get").mockReturnValue(parent);
    return { parent, posted };
  };

  it("reports the measured theme to a parent frame", async () => {
    // The full-page viewer's exit bubble wears this same capsule surface from
    // the PARENT document, where the sandboxed page's background is
    // unreadable — so it gets this measurement rather than its own guess.
    const { posted } = fakeParent();
    const dispose = mount((body) => { body.style.background = "#1a1a1a"; });
    await Promise.resolve();

    expect(posted).toEqual([{ source: "arti-theme", dark: true }]);
    dispose();
  });

  it("answers a theme query from the parent, and stops on teardown", async () => {
    const { parent, posted } = fakeParent();
    const dispose = mount((body) => { body.style.background = "#1a1a1a"; });
    await Promise.resolve();
    posted.length = 0;

    const query = (source: Window) =>
      window.dispatchEvent(new MessageEvent("message", { data: { source: "arti-theme-query" }, source }));
    query(parent);
    expect(posted, "the parent may hydrate its listener after our mount").toEqual([
      { source: "arti-theme", dark: true },
    ]);

    // Anyone other than the parent gets no answer.
    const other = document.createElement("iframe");
    document.body.append(other);
    query(other.contentWindow!);
    expect(posted).toHaveLength(1);

    dispose();
    query(parent);
    expect(posted).toHaveLength(1);
  });

  it("reads the page's text color when nothing paints a background", async () => {
    // An app that backgrounds a full-bleed wrapper leaves body/html transparent,
    // so the background says nothing — but light ink still means a dark page.
    const dispose = mount((body) => { body.style.color = "#e6e6e6"; });
    await Promise.resolve();

    expect(document.documentElement.classList.contains("ac-dark")).toBe(true);
    dispose();
  });
});

// The margin column hugs the DOCUMENT, not the viewport's right edge: a card
// and the bubble it collapses into share one left edge, parked just past the
// prose, so a thread doesn't jump sideways as it is tucked away and brought
// back. It gives up that alignment with the text only when the window is too
// narrow to hold the whole card beside it.
describe("comments overlay margin column", () => {
  afterEach(() => {
    document.documentElement.innerHTML = "";
    vi.restoreAllMocks();
  });

  // CARD_FOOTPRINT / SHIFT_GAP, restated here on purpose: a test that imported
  // the constants would move with them and stop asserting the placement.
  const CAP = 422;
  const GAP = 20;
  // RAIL_FOOTPRINT, likewise restated: all a bubble has to clear.
  const RAIL = 42;

  const mount = (opts: { viewportWidth: number; docRight: number; threads: ThreadDTO[]; topbar?: boolean }) => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { cb(0); return 0; });
    HTMLElement.prototype.scrollIntoView = vi.fn();
    localStorage.removeItem("arti-cmt-min:artifact"); // minimized threads persist per artifact
    Object.defineProperty(window, "innerWidth", { value: opts.viewportWidth, configurable: true });
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>Quoted text</p>";
    document.body.append(doc);
    // Only the in-app viewer (which has a toolbar) moves its document at all.
    if (opts.topbar) {
      const tb = document.createElement("div");
      tb.dataset.artiTopbar = "";
      tb.innerHTML = "<div></div>";
      document.body.append(tb);
    }
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (this.matches("article")) return new DOMRect(100, 0, opts.docRight - 100, 1000);
      if (this.matches("mark")) return new DOMRect(100, 120, 200, 20);
      return new DOMRect(0, 0, 100, 20);
    });
    return mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      api: {
        list: async () => ({ threads: opts.threads }),
        create: vi.fn(), reply: vi.fn(), resolve: vi.fn(), reopen: vi.fn(), del: vi.fn(), edit: vi.fn(),
      },
    });
  };

  const textThread = thread({ type: "text", quote: "Quoted text" }, "text-thread");

  it("parks the card beside the prose, and its bubble on the same edge", async () => {
    const dispose = mount({ viewportWidth: 1440, docRight: 700, threads: [textThread] });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();

    const card = document.querySelector<HTMLElement>("[data-tid='text-thread']")!;
    expect(card.style.left).toBe(`${700 + GAP}px`);
    expect(card.style.right, "left-positioned, or the two edges can't agree").toBe("auto");

    document.querySelector<HTMLElement>("[data-min='text-thread']")!.click();
    const bubble = document.querySelector<HTMLElement>("[data-mintid='text-thread']")!;
    expect(bubble.style.left).toBe(card.style.left);
    dispose();
  });

  it("stops at the card column's own edge once the window is too narrow", async () => {
    // A near-full-width doc on a 900px window: hugging it would run the card
    // off-screen, so the column stops where a whole card still fits and takes
    // the overlap with the text instead.
    const dispose = mount({ viewportWidth: 900, docRight: 880, threads: [textThread] });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();

    const card = document.querySelector<HTMLElement>("[data-tid='text-thread']")!;
    expect(card.style.left).toBe(`${900 - CAP}px`);
    dispose();
  });

  // The bug behind this: the bubble is a seventh of a card's width, and capping
  // both at the card column parked it on the prose while the gutter beside it
  // was still empty — the window in the report had ~180px of margin left.
  it("leaves the bubble in a gutter the card no longer fits in", async () => {
    const dispose = mount({ viewportWidth: 900, docRight: 880, threads: [textThread] });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    document.querySelector<HTMLElement>("[data-min='text-thread']")!.click();

    const bubble = document.querySelector<HTMLElement>("[data-mintid='text-thread']")!;
    expect(bubble.style.left).toBe(`${900 - RAIL}px`);
    dispose();
  });

  // Nothing is left to slide into, so the doc gives up text width instead.
  it("pads the text in when the window leaves no gutter at all", async () => {
    const dispose = mount({ viewportWidth: 900, docRight: 880, threads: [textThread], topbar: true });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();

    const root = document.documentElement;
    expect(root.classList.contains("ac-gutter")).toBe(true);
    expect(Number.parseInt(root.style.getPropertyValue("--ac-gutter"), 10)).toBeGreaterThan(0);
    dispose();
    expect(root.classList.contains("ac-gutter")).toBe(false);
  });

  it("shows a bare bubble for a one-comment thread, and a count only past it", async () => {
    const twoComments = thread({ type: "text", quote: "Quoted text" }, "text-thread");
    twoComments.comments.push({
      id: "second", author: "other@example.com", author_name: "Other",
      body: "Second comment", created_at: "2026-01-01T00:05:00Z",
    });
    const one = mount({ viewportWidth: 1440, docRight: 700, threads: [textThread] });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    document.querySelector<HTMLElement>("[data-min='text-thread']")!.click();
    expect(document.querySelector("[data-mintid='text-thread'] .ac-min-n")).toBeNull();
    one();

    document.documentElement.innerHTML = "";
    const two = mount({ viewportWidth: 1440, docRight: 700, threads: [twoComments] });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    document.querySelector<HTMLElement>("[data-min='text-thread']")!.click();
    expect(document.querySelector("[data-mintid='text-thread'] .ac-min-n")!.textContent).toBe("2");
    two();
  });

  it("collapses an open card into its bubble on a click outside it", async () => {
    const dispose = mount({ viewportWidth: 1440, docRight: 700, threads: [textThread] });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    vi.spyOn(window, "getSelection").mockReturnValue(null);
    document.querySelector<HTMLElement>("[data-tid='text-thread']")!.click(); // → open

    document.body.click();
    expect(document.querySelector("[data-tid='text-thread']")).toBeNull();
    expect(document.querySelector("[data-mintid='text-thread']")).not.toBeNull();
    dispose();
  });

  it("leaves a thread alone when its card is not on screen", async () => {
    // `active` outlives its card: the rail's own toggles leave the id set with
    // nothing drawn, and a click on the page then has no card to dismiss.
    const dispose = mount({ viewportWidth: 1440, docRight: 700, threads: [textThread] });
    await Promise.resolve();
    const comments = document.querySelector<HTMLElement>("[data-fab='comments']")!;
    comments.click();
    vi.spyOn(window, "getSelection").mockReturnValue(null);
    document.querySelector<HTMLElement>("[data-tid='text-thread']")!.click(); // → open
    comments.click(); // hide comments — the card goes, `active` stays

    document.body.click();
    comments.click(); // show them again
    expect(document.querySelector("[data-mintid='text-thread']"), "no bubble the reader never asked for").toBeNull();
    expect(document.querySelector("[data-tid='text-thread']")).not.toBeNull();
    dispose();
  });

  it("leaves a card holding an unsent reply open", async () => {
    const dispose = mount({ viewportWidth: 1440, docRight: 700, threads: [textThread] });
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    vi.spyOn(window, "getSelection").mockReturnValue(null);
    document.querySelector<HTMLElement>("[data-tid='text-thread']")!.click();
    const ta = document.querySelector<HTMLTextAreaElement>("[data-reply='text-thread']")!;
    ta.value = "half a thought";
    ta.dispatchEvent(new Event("input"));

    document.body.click();
    expect(document.querySelector("[data-tid='text-thread']")).not.toBeNull();
    dispose();
  });
});

// A composer that opens — or grows — below the fold is unusable: the Comment
// button and the last line you typed are off-screen, and the card is pinned to
// its paragraph so scrolling isn't obvious. The overlay scrolls the page by the
// overflow, and only ever in response to an edit; scroll and resize must not
// trigger it, or a reader could never scroll an open card away.
describe("comments overlay keeps the open composer in view", () => {
  afterEach(() => {
    document.documentElement.innerHTML = "";
    vi.restoreAllMocks();
  });

  const belowFold = new DOMRect(720, 600, 344, 300); // bottom 900, in a 768px window

  const mount = (cardRect: DOMRect) => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { cb(0); return 0; });
    HTMLElement.prototype.scrollIntoView = vi.fn();
    localStorage.removeItem("arti-cmt-min:artifact");
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>Quoted text</p>";
    document.body.append(doc);
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (this.matches("article")) return new DOMRect(100, 0, 600, 1000);
      if (this.matches("mark")) return new DOMRect(100, 120, 200, 20);
      if (this.matches(".ac-card")) return cardRect;
      return new DOMRect(0, 0, 100, 20);
    });
    return mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      api: {
        list: async () => ({ threads: [thread({ type: "text", quote: "Quoted text" }, "text-thread")] }),
        create: vi.fn(), reply: vi.fn(), resolve: vi.fn(), reopen: vi.fn(), del: vi.fn(), edit: vi.fn(),
      },
    });
  };

  const typeInto = () => {
    vi.spyOn(window, "getSelection").mockReturnValue(null);
    document.querySelector<HTMLElement>("[data-tid='text-thread']")!.click(); // → open
    const ta = document.querySelector<HTMLTextAreaElement>("[data-reply='text-thread']")!;
    ta.value = "a reply long enough to grow the box";
    ta.dispatchEvent(new Event("input"));
  };

  it("scrolls by the overflow when the card hangs below the window", async () => {
    const scrollBy = vi.spyOn(window, "scrollBy").mockImplementation(() => {});
    const dispose = mount(belowFold);
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();

    typeInto();
    // 900 (bottom) + 16 (gap) - 768 (window) — enough to clear the fold, and no
    // more: the card's own top stays put below the header.
    expect(scrollBy).toHaveBeenCalledWith({ top: 148, behavior: "smooth" });
    dispose();
  });

  it("does not scroll for a card that already fits, or on a plain scroll", async () => {
    const scrollBy = vi.spyOn(window, "scrollBy").mockImplementation(() => {});
    const dispose = mount(new DOMRect(720, 100, 344, 200));
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();

    typeInto();
    expect(scrollBy).not.toHaveBeenCalled();
    dispose();
  });

  it("leaves an open card where the reader scrolled it", async () => {
    const scrollBy = vi.spyOn(window, "scrollBy").mockImplementation(() => {});
    const dispose = mount(belowFold);
    await Promise.resolve();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    vi.spyOn(window, "getSelection").mockReturnValue(null);
    document.querySelector<HTMLElement>("[data-tid='text-thread']")!.click();
    scrollBy.mockClear();

    window.dispatchEvent(new Event("scroll"));
    window.dispatchEvent(new Event("resize"));
    expect(scrollBy, "a card that springs back would take the page hostage").not.toHaveBeenCalled();
    dispose();
  });
});

describe("comments overlay lightbox sizing", () => {
  afterEach(() => {
    document.documentElement.innerHTML = "";
    vi.restoreAllMocks();
  });

  const open = async (svg: string) => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { cb(0); return 0; });
    Object.defineProperty(window, "innerWidth", { value: 1900, configurable: true });
    Object.defineProperty(window, "innerHeight", { value: 1000, configurable: true });
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = `<div class="mermaid" data-arti-zoom>${svg}</div>`;
    document.body.append(doc);
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 900, 150));
    const api: CommentsApi = {
      list: async () => ({ threads: [] }),
      create: vi.fn(),
      reply: vi.fn(),
      resolve: vi.fn(),
      reopen: vi.fn(),
      del: vi.fn(),
      edit: vi.fn(),
    };
    const dispose = mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      allowPin: true,
      api,
    });
    await new Promise((resolve) => setTimeout(resolve, 0));
    doc.querySelector<HTMLElement>(".mermaid")!.click();
    return { dispose, visual: () => document.querySelector<HTMLElement>(".ac-lb svg")! };
  };

  it("fills the window width with a wide diagram instead of capping it at the page column", async () => {
    const { dispose, visual } = await open('<svg viewBox="0 0 1200 200"><text>Wide</text></svg>');
    const w = parseFloat(visual().style.width);
    expect(w).toBeGreaterThan(1700);
    expect(w).toBeLessThanOrEqual(1900 * 0.98);
    dispose();
  });

  it("limits a tall diagram by the window height so it is not cropped", async () => {
    const { dispose, visual } = await open('<svg viewBox="0 0 400 800"><text>Tall</text></svg>');
    const w = parseFloat(visual().style.width);
    expect(w * 2, "rendered height clears the 64px chrome bands").toBeLessThanOrEqual(1000 - 128 - 36);
    dispose();
  });

  it("zooms past the fit size so small text can be read by scrolling, and back", async () => {
    const { dispose, visual } = await open('<svg viewBox="0 0 1200 200"><text>Wide</text></svg>');
    const fit = parseFloat(visual().style.width);
    const zoom = document.querySelector<HTMLElement>(".ac-lb-zoom")!;
    zoom.click();
    expect(parseFloat(visual().style.width)).toBeGreaterThan(fit * 1.5);
    zoom.click();
    expect(parseFloat(visual().style.width)).toBe(fit);
    dispose();
  });
});

describe("comments overlay dictation", () => {
  afterEach(() => {
    localStorage.clear();
    document.documentElement.innerHTML = "";
    vi.restoreAllMocks();
  });

  const fakeDictation = () => {
    const d = {
      h: null as DictationHandlers | null,
      start: vi.fn((h: DictationHandlers) => { d.h = h; h.onState("recording"); }),
      stop: vi.fn(),
      cancel: vi.fn(),
    };
    return d;
  };

  const mount = async (dictation: Dictation, threads: ThreadDTO[], reply: CommentsApi["reply"] = vi.fn()) => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => { cb(0); return 0; });
    HTMLElement.prototype.scrollIntoView = vi.fn();
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<p>First quote</p><p>Second quote</p>";
    document.body.append(doc);
    const api: CommentsApi = {
      list: async () => ({ threads }), create: vi.fn(), reply, resolve: vi.fn(),
      reopen: vi.fn(), del: vi.fn(), edit: vi.fn(),
    };
    const dispose = mountCommentsOverlay({ container: doc, artifactId: "artifact", me: { email: "test@example.com", is_admin: false }, allowPin: true, api, dictation });
    await new Promise((r) => setTimeout(r, 0));
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click();
    return dispose;
  };
  const card = (id: string) => document.querySelector<HTMLElement>(`[data-tid='${id}']`)!;
  const openCard = (id: string) => card(id).querySelector<HTMLElement>(".ac-text")!.click();

  it("keeps an empty reply box's button row up while its mic is recording", async () => {
    const d = fakeDictation();
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")]);
    openCard("a");
    const ta = card("a").querySelector<HTMLTextAreaElement>("[data-reply]")!;
    ta.focus();
    const mic = card("a").querySelector<HTMLButtonElement>(".ac-mic")!;
    // The press must not take focus from the box: that blur is what hides the row.
    const down = new MouseEvent("mousedown", { bubbles: true, cancelable: true });
    mic.dispatchEvent(down);
    expect(down.defaultPrevented).toBe(true);
    // A real click lands on the glyph, which the press replaces mid-dispatch.
    mic.querySelector("svg")!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    expect(d.start).toHaveBeenCalledTimes(1);
    expect(card("a").classList.contains("ac-active")).toBe(true);
    // Even when the box does lose focus, a live clip keeps the row and the mic.
    ta.blur();
    expect(card("a").classList.contains("ac-composing")).toBe(true);
    expect(mic.dataset.state).toBe("recording");

    mic.click();
    expect(d.stop).toHaveBeenCalledTimes(1);
    d.h!.onState("working");
    d.h!.onText("ship it");
    d.h!.onState("idle");
    expect(ta.value).toBe("ship it");
    expect(card("a").querySelector<HTMLButtonElement>("[data-send]")!.disabled).toBe(false);
    dispose();
  });

  it("delivers a clip recorded across a re-render into the rebuilt reply box", async () => {
    const d = fakeDictation();
    const dispose = await mount(d, [
      thread({ type: "text", quote: "First quote" }, "a"),
      thread({ type: "text", quote: "Second quote" }, "b"),
    ]);
    openCard("a");
    const before = card("a").querySelector<HTMLTextAreaElement>("[data-reply]")!;
    card("a").querySelector<HTMLButtonElement>(".ac-mic")!.click();
    // Minimizing another thread re-renders the whole layer with innerHTML.
    card("b").querySelector<HTMLElement>("[data-min]")!.click();
    const after = card("a").querySelector<HTMLTextAreaElement>("[data-reply]")!;
    expect(after).not.toBe(before);
    expect(card("a").querySelector<HTMLButtonElement>(".ac-mic")!.dataset.state).toBe("recording");
    expect(card("a").classList.contains("ac-composing")).toBe(true);
    expect(d.cancel).not.toHaveBeenCalled();

    d.h!.onText("rebased");
    expect(after.value).toBe("rebased");
    dispose();
  });

  it("discards the clip on Escape and leaves the card open", async () => {
    const d = fakeDictation();
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")]);
    openCard("a");
    const ta = card("a").querySelector<HTMLTextAreaElement>("[data-reply]")!;
    ta.focus();
    card("a").querySelector<HTMLButtonElement>(".ac-mic")!.click();
    ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(d.cancel).toHaveBeenCalledTimes(1);
    expect(card("a").classList.contains("ac-active")).toBe(true);
    expect(card("a").querySelector<HTMLButtonElement>(".ac-mic")!.dataset.state).toBe("idle");
    dispose();
  });

  it("shows the mic as starting until capture begins, and a second press withdraws it", async () => {
    const d = { start: vi.fn(), stop: vi.fn(), cancel: vi.fn() };
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")]);
    openCard("a");
    const mic = () => card("a").querySelector<HTMLButtonElement>(".ac-mic")!;
    mic().click();
    expect(mic().dataset.state).toBe("starting");
    mic().click();
    expect(d.stop).not.toHaveBeenCalled();
    expect(d.cancel).toHaveBeenCalledTimes(1);
    expect(mic().dataset.state).toBe("idle");
    dispose();
  });

  it("spends Escape on a clip still transcribing, and nothing behind it", async () => {
    const d = fakeDictation();
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")]);
    openCard("a");
    const ta = card("a").querySelector<HTMLTextAreaElement>("[data-reply]")!;
    card("a").querySelector<HTMLButtonElement>(".ac-mic")!.click();
    d.h!.onState("working");
    const pinFab = () => document.querySelector<HTMLElement>("[data-fab='pin']")!;
    pinFab().click();
    expect(pinFab().getAttribute("aria-pressed")).toBe("true");
    ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(d.cancel).toHaveBeenCalledTimes(1);
    expect(pinFab().getAttribute("aria-pressed")).toBe("true");
    dispose();
  });

  it("shows the recording clock in the box's strip, and warns in the last twenty seconds", async () => {
    const d = fakeDictation();
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")]);
    openCard("a");
    card("a").querySelector<HTMLButtonElement>(".ac-mic")!.click();
    const strip = () => card("a").querySelector<HTMLButtonElement>(".ac-reply > .ac-strip")!;
    d.h!.onSeconds!(42);
    expect(strip().querySelector(".ac-rectime")!.textContent).toBe("0:42");
    expect(strip().hasAttribute("data-warn")).toBe(false);
    d.h!.onSeconds!(MAX_SECONDS - 14);
    expect(strip().querySelector(".ac-rectime")!.textContent).toBe("4:46 · 14s left");
    expect(strip().hasAttribute("data-warn")).toBe(true);
    dispose();
  });

  it("keeps the strip in the box from start to transcript, and stops from it", async () => {
    const d = fakeDictation();
    d.start.mockImplementation((h: DictationHandlers) => { d.h = h; });
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")]);
    openCard("a");
    const box = card("a").querySelector<HTMLElement>(".ac-reply")!;
    const strip = () => box.querySelector<HTMLButtonElement>(":scope > .ac-strip");
    expect(strip()).toBeNull();
    card("a").querySelector<HTMLButtonElement>(".ac-mic")!.click();
    expect(strip()!.dataset.state).toBe("starting");
    d.h!.onState("recording");
    expect(strip()!.dataset.state).toBe("recording");
    expect(card("a").querySelector<HTMLButtonElement>(".ac-mic")!.dataset.state).toBe("recording");
    strip()!.click();
    expect(d.stop).toHaveBeenCalledTimes(1);
    d.h!.onState("working");
    expect(strip()!.dataset.state).toBe("working");
    expect(strip()!.disabled).toBe(true);
    expect(strip()!.querySelector(".ac-rectime")!.textContent).toBe("Transcribing…");
    d.h!.onText("ship it");
    d.h!.onState("idle");
    expect(strip()).toBeNull();
    dispose();
  });

  it("moves the caret to the end when a clip starts", async () => {
    const d = fakeDictation();
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")]);
    openCard("a");
    const ta = card("a").querySelector<HTMLTextAreaElement>("[data-reply]")!;
    ta.value = "first line\nsecond line";
    ta.focus();
    ta.setSelectionRange(2, 2);
    card("a").querySelector<HTMLButtonElement>(".ac-mic")!.click();
    expect(document.activeElement).toBe(ta);
    expect(ta.selectionStart).toBe(ta.value.length);
    d.h!.onState("working");
    d.h!.onText("then rebase");
    d.h!.onState("idle");
    expect(ta.value).toBe("first line\nsecond line then rebase");
    dispose();
  });

  it("marks where the text will land, then tints the words that arrive", async () => {
    const d = fakeDictation();
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")]);
    openCard("a");
    const ta = card("a").querySelector<HTMLTextAreaElement>("[data-reply]")!;
    ta.value = "looks good";
    card("a").querySelector<HTMLButtonElement>(".ac-mic")!.click();
    const mark = () => card("a").querySelector<HTMLElement>(".ac-reply > .ac-mark");
    expect(mark()!.dataset.state).toBe("recording");
    d.h!.onState("working");
    expect(mark()!.dataset.state).toBe("working");
    d.h!.onText("ship it");
    d.h!.onState("idle");
    expect(mark()).toBeNull();
    expect(card("a").querySelector(".ac-reply > .ac-landed mark")!.textContent).toBe("ship it");
    dispose();
  });

  it("Reply mid-clip stops, transcribes, then sends the box with the transcript", async () => {
    const d = fakeDictation();
    const reply = vi.fn(async () => ({ id: "n", author: "test@example.com", author_name: "Test", body: "", created_at: "2026-01-01T00:00:00Z" }));
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")], reply);
    openCard("a");
    card("a").querySelector<HTMLButtonElement>(".ac-mic")!.click();
    const send = card("a").querySelector<HTMLButtonElement>("[data-send]")!;
    expect(send.disabled, "an empty box can still send what is being said").toBe(false);
    send.click();
    expect(d.stop).toHaveBeenCalledTimes(1);
    expect(reply).not.toHaveBeenCalled();
    d.h!.onState("working");
    d.h!.onText("ship it");
    expect(reply).not.toHaveBeenCalled();
    d.h!.onState("idle");
    expect(reply).toHaveBeenCalledTimes(1);
    expect(JSON.stringify(reply.mock.calls[0])).toContain("ship it");
    dispose();
  });

  it("Enter mid-clip does the same, and a failed transcript sends nothing", async () => {
    const d = fakeDictation();
    const reply = vi.fn();
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")], reply);
    openCard("a");
    const ta = card("a").querySelector<HTMLTextAreaElement>("[data-reply]")!;
    ta.value = "draft so far";
    ta.dispatchEvent(new Event("input"));
    card("a").querySelector<HTMLButtonElement>(".ac-mic")!.click();
    ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
    expect(d.stop).toHaveBeenCalledTimes(1);
    d.h!.onState("working");
    d.h!.onError("Could not transcribe");
    d.h!.onState("idle");
    expect(reply).not.toHaveBeenCalled();
    expect(ta.value).toBe("draft so far");
    dispose();
  });

  it("stops the mic when the composer it belongs to goes away", async () => {
    const d = fakeDictation();
    const dispose = await mount(d, [thread({ type: "text", quote: "First quote" }, "a")]);
    openCard("a");
    card("a").querySelector<HTMLButtonElement>(".ac-mic")!.click();
    document.querySelector<HTMLElement>("[data-fab='comments']")!.click(); // hide comments
    expect(d.cancel).toHaveBeenCalledTimes(1);
    dispose();
  });

  const selectText = (text: string) => {
    // jsdom lays nothing out, so a Range has no geometry of its own.
    Range.prototype.getBoundingClientRect = () => new DOMRect(10, 10, 80, 16);
    const node = [...document.querySelectorAll("[data-arti-doc] p")].find((p) => p.textContent === text)!.firstChild!;
    const range = document.createRange();
    range.selectNodeContents(node);
    window.getSelection()!.removeAllRanges();
    window.getSelection()!.addRange(range);
    document.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
    return new Promise((r) => setTimeout(r, 0));
  };
  const floatMic = () => document.querySelector<HTMLButtonElement>(".ac-float [data-float='voice']")!;

  it("opens the comment draft already recording from the selection's mic", async () => {
    const d = fakeDictation();
    const dispose = await mount(d, []);
    await selectText("First quote");
    expect(floatMic().hidden).toBe(false);
    floatMic().click();
    const draft = document.querySelector<HTMLElement>("[data-draft]")!;
    expect(draft.querySelector(".ac-q")!.textContent).toContain("First quote");
    expect(d.start).toHaveBeenCalledTimes(1);
    expect(draft.querySelector<HTMLButtonElement>(".ac-mic")!.dataset.state).toBe("recording");
    expect(draft.querySelector<HTMLButtonElement>(".ac-reply > .ac-strip")!.dataset.state).toBe("recording");

    d.h!.onText("needs a source");
    d.h!.onState("idle");
    const ta = document.querySelector<HTMLTextAreaElement>("[data-draftinput]")!;
    expect(ta.value).toBe("needs a source");
    expect(document.querySelector<HTMLButtonElement>("[data-draftsend]")!.disabled).toBe(false);
    dispose();
  });

  it("opens the comment draft without recording from the selection's Comment button", async () => {
    const d = fakeDictation();
    const dispose = await mount(d, []);
    await selectText("First quote");
    document.querySelector<HTMLButtonElement>(".ac-float [data-float='comment']")!.click();
    expect(document.querySelector("[data-draft]")).not.toBeNull();
    expect(d.start).not.toHaveBeenCalled();
    dispose();
  });

  it("re-clamps a showing float when the mic appears late", async () => {
    let ready!: (d: Dictation) => void;
    const dispose = await mount(new Promise<Dictation>((r) => (ready = r)) as unknown as Dictation, []);
    await selectText("First quote");
    const float = document.querySelector<HTMLElement>(".ac-float")!;
    expect(float.style.left).toBe("90px");
    Object.defineProperty(float, "offsetWidth", { configurable: true, value: 128 });
    ready(fakeDictation());
    await new Promise((r) => setTimeout(r, 0));
    expect(floatMic().hidden).toBe(false);
    expect(float.style.left).toBe("140px");
    dispose();
  });

  it("hides the selection's mic without a dictation", async () => {
    const dispose = await mount(undefined as unknown as Dictation, []);
    await selectText("First quote");
    expect(floatMic().hidden).toBe(true);
    dispose();
  });

  it("renders no mic without a dictation", async () => {
    const dispose = await mount(undefined as unknown as Dictation, [thread({ type: "text", quote: "First quote" }, "a")]);
    openCard("a");
    expect(document.querySelector(".ac-mic")).toBeNull();
    dispose();
  });
});

describe("comments overlay folded diff rows", () => {
  afterEach(() => {
    document.documentElement.innerHTML = "";
    vi.restoreAllMocks();
  });

  it("opens a collapsed details that holds a seeded highlight", async () => {
    vi.stubGlobal("ResizeObserver", TestResizeObserver);
    const doc = document.createElement("article");
    doc.dataset.artiDoc = "";
    doc.innerHTML = "<details class=\"arti-diff-fold\"><summary>⋯ 4 unchanged lines</summary><div>Quoted text</div></details>";
    document.body.append(doc);
    const api: CommentsApi = {
      list: async () => ({ threads: [thread({ type: "text", quote: "Quoted text" }, "text-thread")] }),
      create: vi.fn(),
      reply: vi.fn(),
      resolve: vi.fn(),
      reopen: vi.fn(),
      del: vi.fn(),
      edit: vi.fn(),
    };
    const dispose = mountCommentsOverlay({
      container: doc,
      artifactId: "artifact",
      me: { email: "test@example.com", name: "Test", is_admin: false },
      api,
    });
    await vi.waitFor(() => expect(doc.querySelector("mark.ac-hl")).not.toBeNull());
    expect(doc.querySelector("details")!.open).toBe(true);
    dispose();
  });
});
