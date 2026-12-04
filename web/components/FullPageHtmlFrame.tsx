"use client";

import { useEffect, useRef, useSyncExternalStore } from "react";
import { fileParamSearch, resolvePackageEntry } from "@/lib/viewer";
import { useHtmlFitZoom } from "@/lib/useViewport";
import { useExternalLinkMessage } from "@/lib/useExternalLinkMessage";
import { useAppConsentMessage } from "@/lib/useAppConsentMessage";
import { useDictationBridge } from "@/lib/useDictationBridge";
import { useFramePermalinkMessage } from "@/lib/useFramePermalinkMessage";
import { withCommentParam } from "@/lib/framePermalink";
import { useFrameHashMessage } from "@/lib/useFrameHashMessage";

// The full-page HTML iframe, plus the listener that keeps the browser URL
// (?file=<path>) in sync as the reader follows in-content links from one
// package file to another.
//
// Why a listener at all: the iframe is served CSP `sandbox` WITHOUT
// allow-same-origin (an opaque origin), so the parent CANNOT read
// iframe.contentWindow.location to see where an in-content click navigated.
// arti-server instead injects a tiny reporter into every served package HTML
// page (injectFileNavReporter) that postMessages its own file path on load;
// this component receives that and rewrites the URL. It never touches the
// iframe — the iframe already navigated itself — so there's no reload/flash.
//
// Sandbox rationale lives in FullPageView (the parent) — kept identical here.
const noSubscribe = () => () => {};
const noHash = () => null;

export default function FullPageHtmlFrame({
  src,
  srcDoc,
  title,
  entries,
  entryPoint,
  initialFile,
  zoom = 1,
}: {
  src?: string;
  srcDoc?: string;
  title: string;
  // Manifest entries for validation; absent for a non-package HTML artifact
  // (no sibling files ⇒ no in-content file navigation to track).
  entries?: Array<{ path: string; content_type: string }>;
  entryPoint?: string | null;
  initialFile?: string;
  // Text-scale multiplier for the framed document (the viewer's text-size
  // control / the `?ts=` param an embedder sends). See the render comment.
  zoom?: number;
}) {
  const iframeRef = useRef<HTMLIFrameElement>(null);
  // The file currently reflected in the URL. Seeded from what the server
  // resolved for this load, so the entry document's own on-load report is a
  // no-op and chained navigations don't rewrite the URL redundantly.
  const currentFile = useRef<string | null>(initialFile ?? null);
  useExternalLinkMessage(iframeRef);
  useAppConsentMessage(iframeRef);
  useDictationBridge(iframeRef);
  useFramePermalinkMessage(iframeRef);
  // Sender contract: a package document posts its fragment only after its load
  // event, so its file-nav report (a script at </body>) always lands first and
  // the rewrite below never races a mirror from the same document.
  useFrameHashMessage(iframeRef);

  // The page's #fragment (a deck slide) is for the framed document, which cannot
  // read our URL. Server HTML carries no src, so the one load includes it; it is
  // read once, so it never sends in-content navigation back to the entry file.
  const firstHash = useRef<string | null>(null);
  const hash = useSyncExternalStore(
    noSubscribe,
    () => (firstHash.current ??= window.location.hash),
    noHash,
  );
  const firstSearch = useRef<string | null>(null);
  const search = useSyncExternalStore(
    noSubscribe,
    () => (firstSearch.current ??= window.location.search),
    noHash,
  );

  // Fit-to-width on a narrow viewport (see htmlFitZoom). 1 on the server, so
  // the SSR markup is the desktop one and only the client ever scales down.
  const fit = useHtmlFitZoom();

  useEffect(() => {
    // No sibling files (single HTML artifact / srcDoc fallback) ⇒ nothing to
    // track. Installed once on mount so it's ready before any user-initiated
    // navigation (the initial on-load report, which we'd skip anyway, may race
    // ahead of this — that's fine).
    if (!entries || entries.length === 0) return;
    const onMessage = (e: MessageEvent) => {
      // Accept ONLY the reporter posted by our own content frame. A nested
      // iframe the package might create posts from a different source and is
      // rejected. (Origin can't be checked — the opaque-origin page's origin is
      // "null" — so we bind to the frame identity, like the APP OAuth bridge.)
      if (!iframeRef.current || e.source !== iframeRef.current.contentWindow) return;
      const data = e.data as { source?: unknown; path?: unknown } | null;
      if (!data || data.source !== "arti-file-nav" || typeof data.path !== "string") return;
      // Resolve the reported raw path exactly as the server does, and require it
      // to be a real manifest entry: a hostile page can at worst point the URL
      // at another real file in the same package, never a bogus path.
      const entry = resolvePackageEntry(entries, data.path);
      if (!entry || entry.path === currentFile.current) return;
      currentFile.current = entry.path;
      const search = fileParamSearch(window.location.search, entry.path, entryPoint ?? null);
      window.history.replaceState(null, "", window.location.pathname + search);
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [entries, entryPoint]);

  // Text scale for an HTML body is `zoom` on the FRAME ELEMENT, not something
  // injected into the document — the document is CSP-sandboxed into an opaque
  // origin, so neither the inherited `--arti-text-scale` var nor any stylesheet
  // of ours reaches it. Zooming from out here also means the scale SURVIVES
  // in-content navigation: a package link that walks to a sibling file (or any
  // in-page location change) re-uses this same element, whereas anything keyed
  // to the URL or injected into the served bytes would be lost on the first
  // click. `zoom` (not `transform: scale`) so the content reflows into the
  // wider layout viewport instead of being drawn small in the old one.
  //
  // Dimensions: the fixed `.arti-fullpage-layer` moves to a WRAPPER and the
  // frame fills it with h-full/w-full. Percentage lengths resolve inside the
  // zoomed coordinate space (so the rendered box still exactly covers the
  // layer), while the viewport-unit height this used to carry would not — a
  // `calc(100dvh …)` height gets multiplied by the zoom and leaves a strip of
  // background along the bottom. Browsers without `zoom` (Firefox < 126) simply
  // render at 1× — the sizing is unaffected either way.
  return (
    <div className="arti-fullpage-layer bg-white">
      <iframe
        ref={iframeRef}
        sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox allow-top-navigation-by-user-activation allow-downloads"
        data-src={src}
        {...(src ? (hash === null || search === null ? {} : { src: withCommentParam(src, search) + hash }) : { srcDoc })}
        title={title}
        className="block h-full w-full border-0 bg-white"
        // The reader's text scale and the fit-to-width factor are one zoom:
        // both change how large the authored layout renders, and the frame has
        // one such property.
        style={zoom * fit === 1 ? undefined : { zoom: zoom * fit }}
      />
    </div>
  );
}
