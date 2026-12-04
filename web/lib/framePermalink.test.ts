import { afterEach, describe, expect, it, vi } from "vitest";
import { commentParam, copyPermalinkViaParent, handleFramePermalinkMessage, permalinkForPage, withCommentParam } from "./framePermalink";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const CID = "3f2a1c9e-0b7d-4e5f-9a1b-2c3d4e5f6a7b";

describe("permalinkForPage", () => {
  it("points at the full-page view so the hash reaches the framed comments", () => {
    expect(permalinkForPage({ origin: "https://arti.test", pathname: "/s/doc", search: "" }, CID)).toBe(
      `https://arti.test/s/doc?v=full&comment=${CID}`,
    );
  });

  it("keeps the file param and normalises view=fullpage", () => {
    expect(
      permalinkForPage({ origin: "https://arti.test", pathname: "/s/pkg", search: "?file=a%2Fb.html&view=fullpage" }, CID),
    ).toBe(`https://arti.test/s/pkg?file=a%2Fb.html&v=full&comment=${CID}`);
  });
});

describe("withCommentParam", () => {
  it("forwards a valid comment id onto the frame src", () => {
    expect(withCommentParam("/api/artifacts/a?ctx=fullpage", `?v=full&comment=${CID}`)).toBe(
      `/api/artifacts/a?ctx=fullpage&comment=${CID}`,
    );
  });

  it("drops a missing or malformed id", () => {
    expect(withCommentParam("/api/artifacts/a", "?v=full")).toBe("/api/artifacts/a");
    expect(withCommentParam("/api/artifacts/a", "?comment=%22%3E%3Cx")).toBe("/api/artifacts/a");
    expect(commentParam("?comment=")).toBeNull();
  });
});

describe("handleFramePermalinkMessage", () => {
  function host(writeText = vi.fn().mockResolvedValue(undefined)) {
    vi.stubGlobal("window", { location: { origin: "https://arti.test", pathname: "/s/doc", search: "?v=full" } });
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const contentWindow = { postMessage: vi.fn() };
    return { writeText, contentWindow, frame: { contentWindow } as unknown as HTMLIFrameElement };
  }

  it("copies the page's link and reports success to the frame", async () => {
    const { writeText, contentWindow, frame } = host();
    await handleFramePermalinkMessage(
      { source: contentWindow, data: { source: "arti-permalink", op: "copy", req: 7, cid: CID } } as unknown as MessageEvent,
      frame,
    );
    expect(writeText).toHaveBeenCalledWith(`https://arti.test/s/doc?v=full&comment=${CID}`);
    expect(contentWindow.postMessage).toHaveBeenCalledWith({ source: "arti-permalink", op: "result", req: 7, ok: true }, "*");
  });

  it("reports failure when the clipboard write is refused", async () => {
    const { contentWindow, frame } = host(vi.fn().mockRejectedValue(new Error("denied")));
    await handleFramePermalinkMessage(
      { source: contentWindow, data: { source: "arti-permalink", op: "copy", req: 1, cid: CID } } as unknown as MessageEvent,
      frame,
    );
    expect(contentWindow.postMessage).toHaveBeenCalledWith({ source: "arti-permalink", op: "result", req: 1, ok: false }, "*");
  });

  it.each([
    ["another window", { source: {}, cid: CID }],
    ["an id that is not a comment id", { cid: "x#evil?" }],
  ])("ignores %s", async (_n, over) => {
    const { writeText, contentWindow, frame } = host();
    const { source = contentWindow, cid } = over as { source?: unknown; cid: string };
    await handleFramePermalinkMessage(
      { source, data: { source: "arti-permalink", op: "copy", req: 1, cid } } as unknown as MessageEvent,
      frame,
    );
    expect(writeText).not.toHaveBeenCalled();
  });
});

describe("copyPermalinkViaParent", () => {
  function framed() {
    const listeners: Array<(e: MessageEvent) => void> = [];
    const parent = { postMessage: vi.fn() };
    vi.stubGlobal("window", {
      parent,
      addEventListener: (_t: string, f: (e: MessageEvent) => void) => listeners.push(f),
      removeEventListener: vi.fn(),
    });
    return { parent, deliver: (data: unknown) => listeners.forEach((f) => f({ source: parent, data } as unknown as MessageEvent)) };
  }

  it("resolves when the parent reports a successful copy", async () => {
    const { parent, deliver } = framed();
    const p = copyPermalinkViaParent(CID);
    const sent = parent.postMessage.mock.calls[0][0];
    expect(sent).toMatchObject({ source: "arti-permalink", op: "copy", cid: CID });
    deliver({ source: "arti-permalink", op: "result", req: sent.req, ok: true });
    await expect(p).resolves.toBeUndefined();
  });

  it("rejects when no arti parent answers", async () => {
    vi.useFakeTimers();
    framed();
    const p = copyPermalinkViaParent(CID);
    vi.advanceTimersByTime(2000);
    await expect(p).rejects.toThrow();
  });
});
