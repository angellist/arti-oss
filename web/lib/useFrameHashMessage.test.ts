import { afterEach, describe, expect, it, vi } from "vitest";
import { handleFrameHashMessage } from "./useFrameHashMessage";

function page(hash = "") {
  const replaceState = vi.fn();
  vi.stubGlobal("window", {
    location: { pathname: "/s/map", search: "?v=full", hash },
    history: { replaceState },
  });
  return replaceState;
}

afterEach(() => vi.unstubAllGlobals());

describe("handleFrameHashMessage", () => {
  it("mirrors the frame's fragment onto the page URL, keeping path and query", () => {
    const contentWindow = {};
    const replaceState = page("#old");
    handleFrameHashMessage(
      { source: contentWindow, data: { source: "arti-hash", hash: "#cam=1,2&sel=fd:x" } } as MessageEvent,
      { contentWindow } as HTMLIFrameElement,
    );
    expect(replaceState).toHaveBeenCalledWith(null, "", "/s/map?v=full#cam=1,2&sel=fd:x");
  });

  it("clears the fragment when the frame reports an empty one", () => {
    const contentWindow = {};
    const replaceState = page("#old");
    handleFrameHashMessage(
      { source: contentWindow, data: { source: "arti-hash", hash: "#" } } as MessageEvent,
      { contentWindow } as HTMLIFrameElement,
    );
    expect(replaceState).toHaveBeenCalledWith(null, "", "/s/map?v=full");
  });

  it.each([
    ["the wrong frame", {}, { source: "arti-hash", hash: "#a" }],
    ["another message type", null, { source: "arti-file-nav", hash: "#a" }],
    ["a non-string hash", null, { source: "arti-hash", hash: 1 }],
    ["a value that is not a fragment", null, { source: "arti-hash", hash: "/elsewhere" }],
    ["a fragment with control or markup characters", null, { source: "arti-hash", hash: "#a<b>\n" }],
    ["an oversized fragment", null, { source: "arti-hash", hash: "#" + "x".repeat(5000) }],
    ["the fragment the page already has", null, { source: "arti-hash", hash: "#same" }],
  ])("ignores %s", (_name, wrongSource, data) => {
    const contentWindow = {};
    const replaceState = page("#same");
    handleFrameHashMessage(
      { source: wrongSource ?? contentWindow, data } as MessageEvent,
      { contentWindow } as HTMLIFrameElement,
    );
    expect(replaceState).not.toHaveBeenCalled();
  });
});
