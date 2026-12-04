"use client";

import { useEffect, type RefObject } from "react";

// The framed document runs in an opaque-origin sandbox and cannot touch the
// page URL, so it posts its own #fragment and the page mirrors it; the next
// load hands the fragment back in through the frame src. A document inside a
// package must post only after its load event, after its file-nav report.
const MAX_HASH = 4096;

export function handleFrameHashMessage(
  e: MessageEvent,
  frame: HTMLIFrameElement | null,
): void {
  if (!frame || e.source !== frame.contentWindow) return;
  const data = e.data as { source?: unknown; hash?: unknown } | null;
  if (!data || data.source !== "arti-hash" || typeof data.hash !== "string") return;
  const hash = data.hash === "#" ? "" : data.hash;
  if (hash !== "" && (!hash.startsWith("#") || hash.length > MAX_HASH)) return;
  if (/[\s<>"'`\\\x00-\x1f]/.test(hash)) return;
  if (hash === window.location.hash) return;
  window.history.replaceState(null, "", window.location.pathname + window.location.search + hash);
}

export function useFrameHashMessage(
  iframeRef: RefObject<HTMLIFrameElement | null>,
): void {
  useEffect(() => {
    const onMessage = (e: MessageEvent) => handleFrameHashMessage(e, iframeRef.current);
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [iframeRef]);
}
