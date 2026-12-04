// Standalone entry bundled (esbuild) to public/comments-embed.js and
// injected by arti-server into served HTML package pages. It runs INSIDE
// the (sandboxed) prototype page, so it anchors comments on the real DOM
// and talks to the comments API with a scoped bearer token (the page
// can't send the session cookie).
import { mountCommentsOverlay, type CommentsApi } from "../lib/commentsOverlay";
import { connectParentDictation } from "../lib/dictationBridge";
import { copyPermalinkViaParent } from "../lib/framePermalink";
import type { ThreadDTO } from "../lib/arti";

type CommentWriteResponse = { thread: ThreadDTO; mentions_sent?: string[]; mentions_unreachable?: string[] };

declare global {
  interface Window {
    __ARTI_COMMENTS__?: { artifactId: string; token: string; me?: { email: string; name?: string; picture?: string }; dictation?: boolean };
  }
}

const cfg = window.__ARTI_COMMENTS__;
if (cfg && cfg.artifactId && cfg.token) {
  const base = "/api/embed";
  const headers = { Authorization: `Bearer ${cfg.token}`, "Content-Type": "application/json" };

  async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
    const resp = await fetch(base + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: "omit", // bearer token, never the cookie
    });
    if (!resp.ok && resp.status !== 204) throw new Error(await resp.text());
    return (resp.status === 204 ? undefined : await resp.json()) as T;
  }

  const api: CommentsApi = {
    list: (id) => call("GET", `/artifacts/${id}/comments`),
    create: async (id, anchor, b) => (await call<CommentWriteResponse>("POST", `/artifacts/${id}/comments`, { anchor, body: b })).thread,
    reply: (tid, b) => call("POST", `/comments/${tid}/replies`, { body: b }),
    resolve: (tid) => call<void>("POST", `/comments/${tid}/resolve`),
    reopen: (tid) => call<void>("POST", `/comments/${tid}/reopen`),
    del: (tid, cid) => call<void>("DELETE", `/comments/${tid}/comments/${cid}`),
    edit: (tid, cid, b) => call("PUT", `/comments/${tid}/comments/${cid}`, { body: b }),
    people: (id, q) => call("GET", `/artifacts/${id}/comments/people?q=${encodeURIComponent(q)}`),
    // No grantRead: this bundle runs INSIDE the sandboxed page it comments on,
    // and that page can read the token above out of window.__ARTI_COMMENTS__.
    // Commenting on its own artifact is all that token has ever authorized —
    // changing who can read the doc is not something author-supplied HTML gets
    // to do on its viewer's behalf. The server refuses it on this surface too
    // (can_grant is false for every embed caller), so the menu simply never
    // offers a no-access suggestion here.
  };

  const start = () =>
    mountCommentsOverlay({
      container: document.body, // the served page itself is the content
      artifactId: cfg.artifactId,
      me: cfg.me ? { email: cfg.me.email, name: cfg.me.name, picture: cfg.me.picture, is_admin: false } : null,
      allowPin: true, // it's an HTML page → pins allowed
      api,
      dictation: cfg.dictation ? connectParentDictation() : undefined,
      copyLink: window.parent !== window ? copyPermalinkViaParent : undefined,
    });

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", start);
  else start();
}

// keep the type import referenced for the bundler
export type _T = ThreadDTO;
