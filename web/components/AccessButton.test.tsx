// @vitest-environment jsdom

import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import AccessButton from "./AccessButton";

vi.mock("@/lib/arti", () => ({
  listGroups: async () => [],
  listIdpGroups: async () => [],
  MIN_PEOPLE_QUERY: 2,
  searchPeople: async () => [],
  updateArtifactAccess: async () => ({}),
  transferArtifactOwner: async () => ({}),
  listShares: async () => [],
  sameEmail: (a: string, b: string) => a.toLowerCase() === b.toLowerCase(),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

describe("AccessButton defaultOpen", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    document.body.innerHTML = "";
    window.history.replaceState(null, "", "/");
  });

  const render = (defaultOpen: boolean) =>
    act(() =>
      root.render(
        <AccessButton
          artifactID="a1"
          access={["*"]}
          hasOtherVersions
          canShare={false}
          isOwner={false}
          actorIsOwner={false}
          onSaved={() => {}}
          defaultOpen={defaultOpen}
        />,
      ),
    );
  const dialogOpen = () => Array.from(document.querySelectorAll("h2")).some((h) => h.textContent === "Access");

  it("stays closed by default", () => {
    render(false);
    expect(dialogOpen()).toBe(false);
  });

  it("opens on first render and drops ?access=1 when closed", () => {
    window.history.replaceState(null, "", "/s/dash?access=1&x=2");
    render(true);
    expect(dialogOpen()).toBe(true);
    const close = Array.from(document.querySelectorAll("button")).find((b) => /close|cancel|done/i.test(b.textContent + (b.getAttribute("aria-label") ?? "")));
    act(() => close!.click());
    expect(dialogOpen()).toBe(false);
    expect(window.location.search).toBe("?x=2");
  });
});
