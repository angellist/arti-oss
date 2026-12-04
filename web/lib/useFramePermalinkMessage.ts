"use client";

import { useEffect, type RefObject } from "react";
import { handleFramePermalinkMessage } from "./framePermalink";

export function useFramePermalinkMessage(iframeRef: RefObject<HTMLIFrameElement | null>): void {
  useEffect(() => {
    const onMessage = (e: MessageEvent) => void handleFramePermalinkMessage(e, iframeRef.current);
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [iframeRef]);
}
