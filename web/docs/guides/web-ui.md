---
title: Using the web UI
order: 1
summary: Browse and filter the catalog, run apps, upload or write artifacts, view, edit and compare versions, go full-page, comment, and manage settings.
---

# Using the web UI

The catalog at the root of the site is the home base: a left rail for finding
things, a main table of artifacts, and a viewer for each one. Everything the
[CLI](command-line.md) does, you can do here.

## The left rail

The rail on the left is where you search and filter. At the top it holds four
entries — **Search**, **Apps** (the [apps portal](#apps)), **New** (write or
upload an artifact) and **Settings** (see [Settings](#settings)). Your account
sits at the foot of the rail, with **Log Out** in its menu. Drag the rail's
right edge to resize it, or collapse it to a narrow strip of icons; both are
remembered per browser. On a phone the rail becomes a drawer behind a menu
button. The rail runs in two modes.

### Search and filter (catalog mode)

Search lives in a **reveal-on-demand bar** at the top of the listing, not in the
rail. Open it with the **⌕ Search** item in the rail, press `/` anywhere on the
catalog, or just start typing while it's open. The full-width box takes free text
or `field:value` syntax; press **Enter** to run it, and **✕ close** to collapse
it. Two toggles ride alongside — **latest version only** and **show archived** —
and beside the box sit **Browse All** (see [Browse all](#browse-all)) and a `?`
link to the search syntax. See [Searching the catalog](search.md) for the full operator reference and
examples.

The rail itself holds the filter groups:

- **Filters** — two families in one row. The uppercase chips (`TEXT`, `PACKAGE`,
  `APP`, `MAP`) are artifact types; the lowercase ones (`markdown`,
  `diagram`, `html`, `json`, `image`) filter by *body* type, and are
  exactly the families the viewer renders differently. `all` clears it.
  `ATTACHMENT` is a show/hide toggle: the catalog hides attachments by default
  and the chip is grayed; click it to include them, click again to hide them.
  A type chip, a slug drill-in, or a `type:` / `content_type:` search token
  overrides the default, so `type:ATTACHMENT` still lists only attachments. When
  you're logged in, a `👤 Owned by Me` chip filters to artifacts you created,
  and `🔖 Bookmarked` to the documents you bookmarked (the `bookmarked:me` token).
  These lowercase names also work as `type:` search tokens (`type:diagram`) and
  in the REST/MCP/CLI list filters.
- **My popular labels** — when you're logged in, the top 20 labels on artifacts
  you created, ranked by how often you used them. Open by default. Each is a
  tri-state toggle: click once to filter to it, again to *exclude* it, again to
  clear. The rows show no count, since the filter spans everything you can read.
- **Popular labels** — the top labels by count across everything you can read,
  with the same toggle. Collapsed by default; click the heading to open it.
- **Content types** — the exact content-type values that exist, with live counts,
  when you want a specific one rather than a family. Same tri-state toggle.
- **Scopes** — the most common [scopes](../overview/concepts.md#scope) by count,
  with the same tri-state toggle.

Each of the label, content-type and scope groups collapses from its heading.

Filters and search compose, and the URL updates so a filtered view is shareable.
A `× reset` link appears whenever any filter is on.

### File tree (package mode)

Open a PACKAGE artifact and the rail switches to its file tree under a `FILES`
header. `index.html` is starred (`★`), markdown/HTML files are emphasized, and
the selected file is highlighted. `◂ back to catalog` returns to the list.

## Browse all

The **Browse All** button in the search bar (or the `/browse` URL directly) opens
a faceted index of the *whole* catalog rather than a filtered list. It shows every
distinct **type**, **label**, **scope**, **content type**, **owner** and
**creator**, each with a count. **Owner** counts the documents each person or
service owns; **creator** counts the ones they wrote. Pick a facet at the top,
choose whether to count only the latest version of each document or every
version, narrow the values with the search box, sort by count or name, and click
any value to jump straight into the catalog filtered to it, attachments included so
the rows match the count. It's the fastest way
to discover what labels and content types actually exist across all artifacts
before you start filtering.

## Apps

**Apps** in the rail opens `/apps`, a card grid of every APP artifact (latest
version per slug). Click a card to run the app; **ⓘ info** opens its artifact
page. Above the grid, filter by name, slug, label or owner, toggle
**👤 Owned by me** and **🔖 Bookmarked**, and sort by recently updated (the
default), most views in the last 30 days, or most versions. Each card carries a
bookmark toggle, the same bookmark as on the artifact page.

## The catalog table: columns

The table itself is adjustable, and your layout is remembered per browser (in an
`arti_cols` cookie, read server-side so a reload paints your layout directly
rather than flashing the default first). Nothing is stored per account — a
different browser starts fresh.

- **Resize** — drag the divider on the right edge of any header. Double-click a
  divider to return that one column to its default width. Widths are clamped so
  a column can't be dragged to nothing.
- **Reorder** — drag a header sideways; a blue edge shows where it will land.
- **Choose columns** — **right-click any header** (or click the **⋮** at the far
  right of the header row) for a checklist of every available column. The last
  entry resets columns, order, and widths in one go.

Shown by default: **title**, **slug**, **v**, **creator**, **scope · labels**,
**type**, **created**. Available to switch on:

| Column | What it shows |
| --- | --- |
| **views** | Page views across every version of the slug (hover for the last 30 days). |
| **comments** | Comments on *that version* — comments anchor to a version, not a slug. An amber **●** marks unresolved threads. Always on when you click into a single slug (see below). |
| **description** | The artifact's description, truncated (full text on hover). |
| **content type** | The MIME type as its own column. (It rides under **type** as a subline while this column is off, so it's never shown twice.) |
| **size** | Stored byte size of the content. |
| **access** | Who can read it: `everyone`, `private` (creator-only), or the first entry of the read list with a `+n` for the rest. |
| **modified** | Last change to that version. |
| **archived** | When a version was archived — pairs with **show archived**. |
| **id** | The artifact UUID of that exact version. |

**One column is pinned by view.** Clicking a slug drills into that slug's
version history, and there **comments** is always shown, whatever your saved
layout says — the whole point of that view is comparing versions, and which
version the discussion landed on is part of that. It reads as a locked, greyed
row in the column menu while it's pinned. Your own setting is untouched: the
catalog and search results still hide the column unless you switched it on.

Sorting is unchanged: click a header to sort by it. **views** and **archived**
sort like the default columns do; the rest of the opt-in columns have no
server-side sort order behind them, so their headers are plain labels rather
than buttons.

On a phone the table is replaced by one card per artifact.

**The header stays put.** The rows scroll inside the catalog rather than
scrolling the whole page, so the header row is always on screen — as are the
search bar above it and the paging bar below it, and the horizontal scrollbar
when enough columns are switched on to need one. Paging or re-sorting rewinds
the list to the top.

## Uploading

Open **New › Upload a file** in the rail to open the **Upload artifact** modal.
(In a PACKAGE's file view, an **Upload** button sits at the top of the rail
instead. To write something rather than upload a file, pick one of the other
**New** items — see
[Creating artifacts in the browser](#creating-artifacts-in-the-browser).)

1. **Drop or choose a file.** The drop zone reads *"Drag & drop a file here / or
   click to choose — drop several to bundle them into a package."* Dropping
   several files (or a directory) bundles them into a PACKAGE. The modal shows
   the filename, size, and detected type.
2. **Title** is required. **✨ Auto-fill metadata** asks the server to suggest a
   title and other fields from the content.
3. **Slug (optional)** is the stable handle. As you type, the modal tells you
   whether it's a new slug (uploads as v1) or an existing one (uploads as the
   next version).
4. **Type** chips, with a one-line hint each. The file decides the type: a
   text file is `TEXT`, any other single file is `ATTACHMENT`, and only a zip
   offers a real choice, between `PACKAGE` and `APP` (an APP is a zip containing
   `arti-app.json`). A MAP is never uploaded; it is created by writing keys.
5. **Content type** is auto-detected (read-only).
6. **Scopes** and **Labels** are chip inputs with typeahead from existing values.

**Upload** commits it (the button reads *Uploading…* while it works); **Cancel**
closes the modal.

## Creating artifacts in the browser

Upload brings a file in from outside. **New** writes one here. Hover (or click)
**New** in the rail and pick a kind (each opens `/new/<kind>`):

- **Text (Markdown)** — a markdown editor with a formatting toolbar and a
  **Write / Split / Preview** switch. The preview is rendered by the same
  component that renders the finished artifact, so it can't disagree with what
  readers will see. What you type is stored verbatim: no editor rewrites your
  markdown on save, so a one-word change stays a one-word diff in
  [Compare versions](#versions).
  Fenced `mermaid` blocks render in the preview and finished artifact.
- **Diagram** — the drag-and-drop canvas; see [Drawing diagrams](diagrams.md).

Both create an ordinary **TEXT** artifact — they differ only in content type —
so either one gets slugs, versions, labels, scopes, access control, comments and
search from the [artifact model](../overview/concepts.md).

The page's header mirrors the viewer's, with one deliberate difference: every
field is a plain edit box rather than click-to-edit. On the viewer, editing the
title or a label saves immediately; here **nothing is written until you press
Create**, so no field pretends otherwise. **Access** opens the same editor the
viewer uses, labelled to say the access applies when the artifact is created.

### Slugs and collisions

The slug box shows what will actually be created:

- Leave the title alone and the slug is `untitled-text-<yymmdd-hhmm>` — the
  timestamp keeps an unnamed draft from colliding with the last one you
  abandoned. It's stamped when the page opens and shown to you, not applied
  silently on save.
- Start typing a title and the slug follows it, without the timestamp.
- Type a slug yourself and it wins. It's normalized (lowercased, dashed) when
  you leave the field, so you see the final value before you commit.
- Clear the slug entirely to create a slugless artifact — legal, but it can't be
  versioned.

If the slug is already taken, a dialog says so and asks for a different one,
pre-filled with a timestamped variant. Creating here never quietly adds a version
to an existing document; to do that deliberately, open that document and use
**Edit**. The server enforces this too, so it holds even if someone claims the
slug while you're typing.

## Viewing an artifact

Click a row to open the viewer. A sticky header carries the metadata and
controls; the body below renders the content.

The header shows the title (click to rename if you're the version's creator,
the document's owner, or an admin), a bookmark button with its count, a type
badge and content type, a **slug chip** (`s/<slug> · v<version>`) that links to
every version of that slug, and on the right who wrote the version, its size and
when it changed. Labels and scopes are shown as chips; the same people can add
or remove them inline. Each chip is also a link that filters the catalog.

The toolbar row below gives you:

- **Width** — `Wide` / `Medium` / `Narrow` for the rendered content column. Hidden for rendered HTML, diagrams and maps, which always use `Wide`.
- **Text size** — small / medium / large. Applies to HTML too, by zooming the page.
- **Full Page** — opens the content edge-to-edge, via a stable, slug/version-friendly `?v=full` URL. Works for any renderable artifact and for a selected file inside a PACKAGE (any directory). **APP** artifacts show **Visit app ↗** in this slot instead — the running app is already the chrome-less view.
- **Views** — how many times the document has been viewed, across every version
  of the slug (hover for the last 30 days).
- **Raw Source** — toggle between rendered and raw text.
- **Access** / **Edit Access** — a colored dot shows the access tier (public,
  domain-restricted, or restricted). Clicking opens a modal that names the
  document's **owner** and lists every principal with access and its exact
  level. For the owner and admins each row has a
  **Read** / **Read & write** control, and you can add an email, a `*@domain`,
  `*` for anyone who can sign in, a **group**, or an **SSO group** (`idp:` — the
  IdP groups your login carries, badged *SSO*). Read-only viewers see the same
  list without controls. **Read** lets someone open the version; **Read & write**
  additionally lets them publish new versions, append, and edit — a write grant
  always implies read. Access is a property of the document: changes apply
  to **every version of the slug** (archived ones included), whichever
  version you happen to be viewing. Edits are **staged**: add / remove / level
  changes stay local until you press **Confirm** (lit only when something
  actually changed) — **Cancel** or Esc throws them away. The dialog is a fixed
  size and the group typeahead is an overlay, so it never resizes or jumps as
  you add entries. The owner (or an admin) also gets **Transfer…** beside the
  owner's name: pick the new owner, and choose whether the outgoing owner keeps
  read and write access. The new owner then controls access, comments and share
  links.
- **⋯** — the rest of the actions, shown only where they apply:
  - **Share** — copy the page link, or create an external link; see
    [Sharing a document](sharing.md).
  - **Edit** — edit the source and save it as a new version; see
    [Editing in the browser](#editing-in-the-browser).
  - **Upload new version…** — see [Publishing one from the viewer](#publishing-one-from-the-viewer).
  - **Compare versions** — see [Comparing versions](#comparing-versions).
  - **Snapshot head** — on a MAP you can write to, freeze the live keys as a new version.
  - **Download** — the file (or **Download zip** for a whole PACKAGE).
  - **Copy UUID** / **Get UUID link** — see [Versions](#versions).
  - **Comments** — the owner's switch to allow or turn off comments on the document.
  - **Archive** / **Unarchive** — soft-delete, for the creator, the owner and admins.

### How each type renders

| Type | What you see |
|---|---|
| **TEXT, markdown** | Rendered prose (sanitized). Frontmatter is shown separately; code blocks are highlighted and fenced `mermaid` blocks render as diagrams. |
| **TEXT, HTML** | A **sandboxed `<iframe>`** with scripts allowed but *not* same-origin access — the page can't touch your session. |
| **TEXT, code/JSON/YAML** | Monospace, as-is. |
| **TEXT, diagram** | The rendered diagram; see [Drawing diagrams](diagrams.md). |
| **PDF / image** | Native browser viewer / inline image. |
| **Video / audio** | An inline player. |
| **PACKAGE** | Pick a file from the rail's tree; it renders in the main area with a path strip on top. |
| **ATTACHMENT** | Inline when the browser can show it (PDF, image, video, audio); otherwise a download card. |
| **MAP** | A table of the live keys and values. Long values are clamped to three lines; click one to see its full JSON. |
| **APP** | A live app — use **Visit app ↗** to open it. See the [app developer recipe](../recipes/app-developer.md). |

## Versions

Re-uploading under the same slug creates a new version; the viewer always opens
the latest.

### Publishing one from the viewer

Open a document you can write to and **drop a file anywhere on the page** — the
overlay says which slug it will land on — or pick **Upload new version…** from
the ⋯ menu. Both open the upload modal in version mode:

- The slug is locked to the document you are on. Switch to **New document** in
  the modal to upload it as its own artifact instead.
- Title, labels and scopes arrive **inherited** from the slug's latest version
  and stay editable. Leaving them alone keeps whatever the document has now,
  even if someone edited it while your modal was open.
- The version published is **latest + 1**, not the version you happen to be
  viewing. Dropping onto v3 of a slug that is at v7 publishes v8.
- If the file changes what the document is — a zip on a text document, a
  markdown file on an HTML one — the modal names the change and makes you
  acknowledge it before the button works. Only PACKAGE → APP goes through
  without one: it adds a launcher and takes nothing away.
- If someone publishes while your modal is open, the upload is refused, the
  modal re-reads the slug, re-aims at the new latest and asks you to confirm
  again — nothing lands on top of a version you never saw.

The drop works on the page chrome around the content. An HTML document or an APP
renders in a sandboxed frame, and drag events inside a frame never reach the
page, so on those the ⋯ menu item is the reliable way in.

A binary can be a versioned document too: publish it under a slug and it gets
the same version lineage as anything else. Files posted by another app without a
slug (e.g. chat attachments) stay slugless and creator-only. The slug chip (`s/<slug> · v<version>`) links to a catalog view
filtered to that slug, sorted newest-first, so you can open any prior version.
The ⋯ menu's **Copy UUID** and **Get UUID link** (`/a/<uuid>`) instead point at one
specific version forever.

Bookmarks belong to the slug, not one version, so they carry over to new
versions. Set one in the viewer or with the bookmark icon at the start of a
catalog row, and find them again under **Filters › 🔖 Bookmarked**. Everyone
sees how many people bookmarked a document; only you see whether you did.

When a URL pins an older version than the slug's latest, a thin amber strip at
the top of the page says so and links to the latest — in the normal viewer, in
full-page (`?v=full`), and inside a running APP at `/app/<slug>/<version>`. It's
dismissible with the `×`. Embedded apps don't get it: the embedding surface pins
its version deliberately and owns its own chrome.

### Editing in the browser

On a slugged TEXT document you can write to, **⋯ › Edit** replaces the body with
the stored source. Markdown gets the same toolbar and **Write / Split / Preview**
switch as [New › Text](#creating-artifacts-in-the-browser); JSON, YAML, code and
plain text get a plain text box; a diagram opens its canvas. Saving publishes the
edit as the next version of the slug — the version you were viewing is never
changed — and keeps the document's labels, scopes and access.

### Comparing versions

**⋯ › Compare versions** (slugged TEXT and MAP documents) replaces the body with
two version pickers over a side-by-side line diff, with the changed words
highlighted inside each changed line. It only reads; nothing is written.

## Full-page view

The **Full Page** button (and a direct `?v=full` on the URL) renders the content
edge-to-edge with no chrome. APP artifacts don't have it: **Visit app ↗** takes
its place and opens the running app at `/app/<slug>/<version>`. The link is consistent across artifact types: it's
the artifact's normal-view URL plus `?v=full` (add `&file=<path>` to deep-link a
specific file inside a PACKAGE). Omit the version to always open the latest.

- **HTML** fills the viewport in a sandboxed iframe. Its `target="_blank"` and
  `window.open` links open on a normal click — the entry document is served under
  a popups-enabled full-page policy. It still runs in a unique origin with **no
  same-origin access**, so uploaded HTML can never touch your session.
- **A file inside a PACKAGE** renders from its own per-file URL (so a package's
  HTML entry resolves to itself, not the zip), the same as a single-file artifact.
- **Markdown** and **plain text/code** render full-width with the same styling as
  the in-viewer view.
- **Images and PDFs** render inline (image / native PDF frame).

A small **✕** in the top-left corner returns to the normal view. Beside it, a
dot shows the access tier and opens the same access dialog as the viewer, and
the version number (named documents only) opens the slug's version list.

## Comments

On rendered TEXT (markdown/code) and on HTML pages, you can comment directly on
the content:

- **Select text** in the prose to start a comment anchored to that span.
- On HTML pages you can also **drop a pin** at a point in the document.
- Comment cards float beside the content with **edit**, **delete**, and **link**
  (copy a deep link) actions. Highlights are yellow when active, dimmed when
  resolved.

The document's owner (or an admin) can turn comments off for the whole document
from the **⋯** menu; the menu row shows the current state to everyone.

Comments live alongside the artifact, not inside it — see
[Comments](../architecture/comments.md) for how anchoring and resolution work.
Inside a PACKAGE, HTML files get the in-page overlay, but other files (markdown,
for example) get no comments, since all files share one artifact id. Non-text
content gets no comments either.

## Settings

**Settings** in the left rail opens a small account and admin area. Its sub-nav
has two sections.

**General** — every signed-in user:

- **API Keys** — generate, list, and revoke your own self-serve API keys for
  programmatic access. A key has **Read + Upload** access as you: it can read
  what you can read, create documents and publish new versions, but not edit
  metadata, archive, or change access. A key is shown once, in the dialog that
  generates it. A yellow **!** on the rail's Settings entry warns when one of
  your keys is within 7 days of expiring. Holders of `MANAGE_API_KEYS` also get
  an **All keys** tab beside **My keys**, with search, owner and status filters. See
  [Using the API](api.md#api-keys-self-serve) for the how-to.
- **User Groups** — create and manage the named member sets used in access rules
  (everyone can manage their own; role-bearing groups need `MANAGE_USER_GROUPS`).
- **Notifications** — your own settings for the Slack messages arti sends you.
- **Appearance** — **System**, **Light** or **Dark**. System follows your OS.
  It applies to this browser only; HTML pages, apps and PDFs keep the styling
  their author gave them.
- **Archived** — soft-archived artifacts. You can unarchive your own; admins can
  unarchive or permanently delete anyone's.
- **Help & Docs** — these docs.

**Admin** — each entry appears only to holders of its permission, and the
heading only when at least one does:

- **Users** (`MANAGE_ROLES`) — everyone arti knows about, with filters by text,
  role, group and status, sortable columns and paging. From a row you can edit
  the user's groups and **Deactivate** them, which refuses every sign-in,
  session, API key and token for that email until they are reactivated; nothing
  is deleted. Click an email to audit the user: their effective permissions and
  every credential they hold (API keys, upload tokens, app connections, external
  share links), each of which you can revoke. **+ Add user** records a principal
  arti cannot derive from a sign-in, such as a service account.
- **Roles and Permissions** (`MANAGE_ROLES`) — assign roles to users and groups.
- **Blocked Documents** (`MANAGE_ARTIFACTS`) — the block list. A block takes a
  document away from everyone, admins included, and refuses writes to its slug,
  without changing the document; lifting the block restores it as it was.
  Patterns match a slug, or the id of a slugless document, with `*` as a
  wildcard.
- **App Connectors** (`MANAGE_CONNECTORS`) — the MCP servers an APP may call
  through arti.

## See also

- [Concepts](../overview/concepts.md) — slugs, versions, scopes, labels, types.
- [Command line](command-line.md) — the same tasks from a shell.
- [Using the API](api.md) — programmatic access and API keys.
- [Quickstart](../overview/quickstart.md) — upload your first artifact.
