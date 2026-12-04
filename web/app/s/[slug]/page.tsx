import { headers } from "next/headers";
import { notFound } from "next/navigation";
import AccessDenied from "@/components/AccessDenied";
import ArtifactViewer from "@/components/ArtifactViewer";
import FullPageView from "@/components/FullPageView";
import EmbedViewerReport from "@/components/EmbedViewerReport";
import { ArtiError, fetchContent, fetchPackageFile, getDenialBySlug, getMe, listPackageFiles } from "@/lib/arti";
import { getBySlugOnce } from "@/lib/arti-server";
import { fullPageKind, isFullPageView, isTextualContentType, resolvePackageEntry, textScaleFromParam } from "@/lib/viewer";
import { PackageRailProvider, SearchRailProvider } from "@/lib/rail-context";

export const dynamic = "force-dynamic";

type SP = Record<string, string | string[] | undefined>;

export async function generateMetadata({
  params,
}: {
  params: Promise<{ slug: string }>;
}) {
  try {
    const { slug } = await params;
    const cookie = (await headers()).get("cookie") ?? undefined;
    const info = await getBySlugOnce(slug, undefined, cookie);
    return { title: info.title };
  } catch {
    return {};
  }
}

export default async function BySlug({
  params,
  searchParams,
}: {
  params: Promise<{ slug: string }>;
  searchParams: Promise<SP>;
}) {
  const { slug } = await params;
  const sp = await searchParams;
  const cookie = (await headers()).get("cookie") ?? undefined;

  let info;
  let me;
  try {
    [info, me] = await Promise.all([
      getBySlugOnce(slug, undefined, cookie),
      getMe(cookie).catch(() => ({ email: "", name: "", is_admin: false })),
    ]);
  } catch (e) {
    // The read gives the same 404 for a missing artifact and a restricted one,
    // so ask the denial route which it was: a payload means the reader followed
    // a real link and needs to know who to ask, anything else is a plain 404.
    if (e instanceof ArtiError && (e.status === 404 || e.status === 403)) {
      const denial = await getDenialBySlug(slug, undefined, cookie).catch(() => null);
      if (denial) return <AccessDenied info={denial} />;
      notFound();
    }
    throw e;
  }

  if (isFullPageView(sp)) {
    // One full-page URL shape for every artifact type: the normal-view URL +
    // ?v=full [+ &file=<path>]. For a PACKAGE/APP resolve the file (explicit
    // ?file=, else the manifest entry point) and read its content type from the
    // manifest — so HTML/image/pdf/binary render straight from the per-file URL
    // and the body is fetched ONLY for text-ish kinds (markdown/plain/json/…),
    // never slurping the zip or double-fetching an HTML body FullPageView discards.
    let filePath = typeof sp.file === "string" ? sp.file : undefined;
    let contentType = info.content_type;
    let entries: Array<{ path: string; content_type: string }> | undefined;
    let entryPoint: string | null = null;
    if (info.artifact_type === "PACKAGE" || info.artifact_type === "APP") {
      const m = await listPackageFiles(info.artifact_id, cookie);
      const entry = resolvePackageEntry(m.entries, filePath ?? m.entry_point ?? undefined);
      filePath = entry?.path ?? filePath ?? m.entry_point ?? undefined;
      contentType = entry?.content_type || "application/octet-stream";
      entries = m.entries;
      entryPoint = m.entry_point ?? null;
    }
    const kind = fullPageKind(contentType);
    const needsBody = kind === "markdown" || kind === "text" || kind === "diagram";
    const body = needsBody
      ? filePath
        ? (await fetchPackageFile(info.artifact_id, filePath, cookie)).body
        : (await fetchContent(info.artifact_id, cookie)).body
      : "";
    const textScale = textScaleFromParam(sp);
    return (
      <>
        <EmbedViewerReport slug={slug} id={info.artifact_id} version={info.version} latestVersion={info.version} />
        <FullPageView body={body} contentType={contentType} filePath={filePath} entries={entries} entryPoint={entryPoint} title={info.title} artifactID={info.artifact_id} me={me} info={info} textScale={textScale} commentsEnabled={info.comments_enabled !== false} />
      </>
    );
  }

  if (info.artifact_type === "PACKAGE" || info.artifact_type === "APP") {
    const m = await listPackageFiles(info.artifact_id, cookie);
    // Seed the initially-selected file from ?file= (resolved to the canonical
    // manifest entry, mirroring the server), so a shared /s/<slug>?file=<path>
    // deep-links to that file; fall back to the entry point.
    const initialSelected =
      resolvePackageEntry(m.entries, (typeof sp.file === "string" ? sp.file : undefined) ?? m.entry_point ?? undefined)?.path ??
      m.entry_point ??
      null;
    return (
      <PackageRailProvider manifest={m} initialSelected={initialSelected}>
        <main className="min-h-screen bg-white pb-12">
          <ArtifactViewer info={info} manifest={m} me={me} openAccess={[sp.access].flat().includes("1")} />
        </main>
      </PackageRailProvider>
    );
  }
  const needsBody = isTextualContentType(info.content_type);
  const body = needsBody ? (await fetchContent(info.artifact_id, cookie)).body : "";
  return (
    <SearchRailProvider>
      <main className="min-h-screen bg-white pb-12">
        <ArtifactViewer info={info} body={body} fullHref={`?v=full`} me={me} openAccess={[sp.access].flat().includes("1")} />
      </main>
    </SearchRailProvider>
  );
}
