// @vitest-environment jsdom

import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import SideNav from "./SideNav";
import { RailModeShell } from "@/lib/rail-context";

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
  useSearchParams: () => new URLSearchParams(""),
  usePathname: () => "/",
}));

vi.mock("@/lib/arti", () => ({
  getAggregates: async () => ({ scope_types: [], scopes: [], labels: [], content_types: [] }),
  getMeShared: async () => null,
  listApiKeys: async () => [],
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

function click(el: Element) {
  act(() => {
    el.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  });
}

describe("SideNav mobile drawer", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    act(() => {
      root.render(
        <RailModeShell>
          <SideNav />
        </RailModeShell>,
      );
    });
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
  });

  const drawer = () => document.querySelector('[aria-label="navigation drawer"]');
  const openDrawer = () => {
    const toggle = container.querySelector('[aria-label="open navigation"]');
    click(toggle as Element);
  };

  it("closes on a plain rail link so a navigation doesn't leave it covering the page", () => {
    openDrawer();
    expect(drawer()).not.toBeNull();
    const apps = Array.from(drawer()!.querySelectorAll("a")).find((a) => /apps/i.test(a.textContent ?? ""));
    click(apps as Element);
    expect(drawer()).toBeNull();
  });

  it("keeps the New trigger in the top bar, where click opens its menu without closing the drawer", () => {
    openDrawer();
    const bar = container.querySelector('[aria-label="mobile navigation bar"]')!;
    const newTrigger = bar.querySelector('[aria-label="New"]')!;
    expect(newTrigger.parentElement!.nextElementSibling).toBe(bar.querySelector('[aria-label="close navigation"]'));
    click(newTrigger);
    expect(drawer()).not.toBeNull();
    expect(document.querySelector('[role="menu"]')).not.toBeNull();
  });
});

describe("SideNav full rail header", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    window.localStorage.clear();
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    act(() => {
      root.render(
        <RailModeShell>
          <SideNav />
        </RailModeShell>,
      );
    });
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    window.localStorage.clear();
  });

  const rail = () => container.querySelector('[aria-label="navigation rail"]');

  it("places New immediately left of the collapse toggle, styled identically", () => {
    const collapse = rail()!.querySelector('[aria-label="collapse navigation"]')!;
    const newTrigger = collapse.previousElementSibling!.querySelector('[aria-label="New"]')!;
    expect(newTrigger.className).toBe(collapse.className);
  });

  it("opens on click and closes on a second click; hover does not open it", () => {
    const newTrigger = rail()!.querySelector('[aria-label="New"]')!;
    act(() => {
      newTrigger.dispatchEvent(new MouseEvent("mouseover", { bubbles: true }));
    });
    expect(document.querySelector('[role="menu"]')).toBeNull();
    click(newTrigger);
    expect(document.querySelector('[role="menu"]')).not.toBeNull();
    click(newTrigger);
    expect(document.querySelector('[role="menu"]')).toBeNull();
  });
});

describe("SideNav collapsed rail", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    window.localStorage.setItem("arti.rail.collapsed", "1");
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    act(() => {
      root.render(
        <RailModeShell>
          <SideNav />
        </RailModeShell>,
      );
    });
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    window.localStorage.clear();
  });

  const rail = () => container.querySelector('[aria-label="navigation rail (collapsed)"]');

  it("shows the logo as the expand control and every nav link as an icon", () => {
    expect(rail()).not.toBeNull();
    const labels = Array.from(rail()!.querySelectorAll("[aria-label]")).map((el) => el.getAttribute("aria-label"));
    expect(labels).toEqual(expect.arrayContaining(["expand navigation", "Search", "Apps", "Settings", "New", "Log Out"]));
    expect(rail()!.querySelector('img[src="/logo.png"]')).not.toBeNull();
  });

  it("expands when the logo is clicked", () => {
    click(rail()!.querySelector('[aria-label="expand navigation"]') as Element);
    expect(rail()).toBeNull();
    expect(container.querySelector('[aria-label="navigation rail"]')).not.toBeNull();
  });
});
