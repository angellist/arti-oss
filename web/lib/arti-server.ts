import { cache } from "react";
import { getBySlug, getMeta } from "./arti";

// Per-request memoised reads, so generateMetadata and the page share one fetch.
export const getBySlugOnce = cache(getBySlug);
export const getMetaOnce = cache(getMeta);
