// The served-HTML frame cannot write the clipboard (it has no clipboard-write
// permission) and only knows its own raw URL, so it asks the arti page to copy
// a link to the page the reader is on. Author scripts can send this too; the
// most they get is a link to this same page on the clipboard.
const SRC = "arti-permalink";
const ID = /^[A-Za-z0-9_-]{1,64}$/;
const TIMEOUT_MS = 2000;
export const COMMENT_PARAM = "comment";

type ToParent = { source: typeof SRC; op: "copy"; req: number; cid: string };
type ToFrame = { source: typeof SRC; op: "result"; req: number; ok: boolean };

let nextReq = 0;

// copyPermalinkViaParent — the framed side. Rejects when the parent is not
// arti (no answer) or the copy failed.
export function copyPermalinkViaParent(cid: string): Promise<void> {
  return new Promise((resolve, reject) => {
    if (window.parent === window) return reject(new Error("not framed"));
    const req = ++nextReq;
    const done = (ok: boolean) => {
      window.removeEventListener("message", onMessage);
      clearTimeout(timer);
      if (ok) resolve();
      else reject(new Error("copy failed"));
    };
    const onMessage = (e: MessageEvent) => {
      if (e.source !== window.parent) return;
      const m = e.data as ToFrame | null;
      if (!m || m.source !== SRC || m.op !== "result" || m.req !== req) return;
      done(m.ok === true);
    };
    const timer = setTimeout(() => done(false), TIMEOUT_MS);
    window.addEventListener("message", onMessage);
    const msg: ToParent = { source: SRC, op: "copy", req, cid };
    window.parent.postMessage(msg, "*");
  });
}

// The id rides in the query because framed decks rewrite their own hash on load.
// Only the full-page view hands it on to the frame.
export function permalinkForPage(loc: { origin: string; pathname: string; search: string }, cid: string): string {
  const q = new URLSearchParams(loc.search);
  q.delete("view");
  q.set("v", "full");
  q.set(COMMENT_PARAM, cid);
  return `${loc.origin}${loc.pathname}?${q.toString()}`;
}

// commentParam reads a valid comment id from a query string, or null.
export function commentParam(search: string): string | null {
  const v = new URLSearchParams(search).get(COMMENT_PARAM);
  return v && ID.test(v) ? v : null;
}

export async function handleFramePermalinkMessage(
  e: MessageEvent,
  frame: HTMLIFrameElement | null,
): Promise<void> {
  if (!frame || e.source !== frame.contentWindow) return;
  const data = e.data as Partial<ToParent> | null;
  if (!data || data.source !== SRC || data.op !== "copy") return;
  if (typeof data.req !== "number" || typeof data.cid !== "string" || !ID.test(data.cid)) return;
  let ok = true;
  try {
    await navigator.clipboard.writeText(permalinkForPage(window.location, data.cid));
  } catch {
    ok = false;
  }
  const reply: ToFrame = { source: SRC, op: "result", req: data.req, ok };
  (e.source as Window).postMessage(reply, "*");
}

// withCommentParam forwards the page's comment id onto the frame src.
export function withCommentParam(src: string, pageSearch: string): string {
  const cid = commentParam(pageSearch);
  if (!cid) return src;
  return `${src}${src.includes("?") ? "&" : "?"}${COMMENT_PARAM}=${cid}`;
}
