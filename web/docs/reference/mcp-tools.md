---
title: MCP tools
order: 2
summary: arti's own MCP server — the 19 tools it exposes at /mcp, their input schemas and results, and the OAuth flow MCP clients use to connect.
---

# MCP tools

arti exposes its artifact catalog as an MCP server at `POST /mcp`
(`internal/mcp/server.go`). Any MCP client — an agent runtime, Runlayer, Claude — can
list and call these tools to create, version, read, search, edit, and comment on artifacts.

This is **arti's own** MCP server. It is distinct from the [apps proxy](app-sdk.md),
which lets APP artifacts reach *other* upstream MCP servers.

## The `/mcp` endpoint

| Property | Value |
|---|---|
| Path | `POST /mcp` |
| Transport | Streamable HTTP, JSON-RPC 2.0 |
| Protocol version | `2024-11-05` |
| Server info | `{ name: "arti", version: "0.1.0" }` |
| Auth | Bearer JWT, admin-minted service API key, or `arti_session` cookie (mounted inside the authed group). Upload-scoped credentials — device-flow tokens and self-serve `arti_upload_…` keys — get `403` |

> If your organization runs an MCP gateway, prefer reaching this endpoint
> through it rather than connecting directly — see
> [Using the MCP server](../guides/mcp.md#authentication).

Supported JSON-RPC methods (`internal/mcp/server.go:76`):

| Method | Purpose |
|---|---|
| `initialize` | Handshake; returns `protocolVersion`, `capabilities`, `serverInfo` |
| `tools/list` | Enumerate the tools below |
| `tools/call` | Invoke a tool by `name` with `arguments` |
| `ping` | Liveness |

Every tool reply uses the MCP envelope: a `content` array of
`{ "type": "text", "text": "…" }`, where the text is the JSON-serialized result. Tool
errors are returned in the JSON-RPC `error` object; the HTTP status stays `200`.

Calls are attributed to the authenticated caller. List/search results are filtered to
what the caller can read (their email + group memberships); admins with
`MANAGE_ARTIFACTS` see everything. Archive and metadata edits need the version's
creator, the document's owner, or `MANAGE_ARTIFACTS`.

## Tools

19 tools (`toolSpecs`, `internal/mcp/server.go:121`). `ident` accepts a UUID **or** a named slug.
`version` is optional — for a slug it defaults to the latest version the caller can read.

### `add_artifact`

Create (or version) an artifact.

> Create (or version) an artifact. Default type=TEXT. Pass ensure_new=true with a
> named_slug to fail (409) if that slug already exists. Pass allowed_access to gate who
> can read the artifact … Empty array = creator-only. Access is per-DOCUMENT, not
> per-version … Pass scopes as an array …; the singular "scope" is deprecated.

| Param | Type | Required | Notes |
|---|---|---|---|
| `title` | string | yes | |
| `content_type` | string | yes | MIME |
| `content` | string | no | raw text body |
| `content_base64` | string | no | base64 body (binary) |
| `artifact_type` | string (`TEXT`\|`PACKAGE`\|`APP`\|`ATTACHMENT`) | no | default `TEXT` |
| `named_slug` | string | no | |
| `description` | string | no | |
| `scope` | string | no | deprecated; use `scopes` |
| `scopes` | string[] | no | e.g. `["a:bt-auto-route","u:alice"]` |
| `labels` | string[] | no | |
| `entry_point` | string | no | PACKAGE/APP launch file |
| `ensure_new` | boolean | no | 409 if the slug exists |
| `expected_latest_version` | int | no | publish only if the slug is still at this version (409 `stale-base-version`) |
| `allow_type_change` | boolean | no | permit a version that changes `artifact_type` or the base of `content_type` (409 `type-change` without it) |
| `allowed_access` | string[] | no | glob-on-email; `["*"]` any reader, `[]` creator-only |
| `allowed_write` | string[] | no | subset of readers allowed to write; omit = writers follow readers (a skill is owner-only), `[]` = creator-only writes |
| `write_origin` | object | no | what produced this write — `{harness, env, agent, session, turn, run, trigger, client}`, unknown keys are dropped and marked truncated. Declared and unverified; see [Write provenance](../architecture/write-provenance.md). The `X-Arti-Write-Origin` header does the same for a whole connection; header keys win |

**Returns:** `ArtifactInfo` (see [REST API](rest-api.md#artifactinfo)).

Access is per-DOCUMENT. Publishing onto an existing slug with a *different*
`allowed_access` or `allowed_write` rewrites them on every version of the slug, and
only the slug's owner or an admin may do that. Omit both to keep the slug's current
access.

Versioning a slug keeps the document's kind: send its current `content_type`
unless you mean to change it. Republishing an HTML document as `text/markdown`
renders the page as its own source, so that is a `409 type-change` rather than a
silent re-render.

### `append_artifact`

Append text to a slug as a new version, atomically (`body = prior || separator ||
content`). Auto-creates v1 if the slug is new (`title` + `content_type` required then).
Binary content types are rejected. `idempotency_key` makes retries safe — the server
caches the response 24h per `(key, creator)` and replays it.

| Param | Type | Required | Notes |
|---|---|---|---|
| `slug` | string | yes* | the document's named slug |
| `ident` | string | yes* | alias for `slug`, matching the other tools; an artifact id is refused. *Send one of the two. |
| `content` | string | yes | text to append |
| `separator` | string | no | default `"\n\n"` |
| `idempotency_key` | string | no | stable hash of the logical event |
| `title` | string | no | required on auto-create |
| `description` | string | no | |
| `content_type` | string | no | required on auto-create |
| `scopes` / `labels` / `allowed_access` | string[] | no | nil → inherit from prior |
| `allowed_write` | string[] | no | subset of readers allowed to write; nil → inherit / writers follow readers (a skill is owner-only), `[]` → creator-only writes |
| `write_origin` | object | no | what produced THIS append; see `add_artifact` |

**Returns:** `{ "artifact": ArtifactInfo, "idempotent_replay": boolean }`.

### `update_artifact`

Update an existing artifact's **metadata** in place — `title`, `description`, `scopes`,
`labels`, and/or `allowed_access` — **without** creating a new version. Content and
`artifact_type` are immutable: to change the body, call `add_artifact` with the same
`named_slug` to publish a new version. Only the fields you pass change; omit a field to
leave it untouched, or pass an empty array to clear it (e.g. `allowed_access: []` →
creator-only). `title`, `description`, `scopes`, and `labels` are per-version — for a
slug, the edit lands on the latest version the caller can read, and sibling versions
keep theirs. `allowed_access`, `allowed_write`, and `comments_enabled` are per-DOCUMENT:
an owner's or admin's edit applies to every version of the slug, archived ones
included. The version's creator, the document's owner, or `MANAGE_ARTIFACTS` only.
Removing the `skill` label from a skill also needs write access to it.

| Param | Type | Required | Notes |
|---|---|---|---|
| `ident` | string | yes | UUID (that version) or slug (latest readable version) |
| `version` | integer | no | pin a slug to a specific version |
| `title` | string | no | non-empty when present |
| `description` | string | no | `""` clears it |
| `scopes` | string[] | no | replaces the set; `[]` clears |
| `labels` | string[] | no | replaces the set; `[]` clears |
| `allowed_access` | string[] | no | glob-on-email; `[]` → creator-only |
| `allowed_write` | string[] | no | subset of readers allowed to write; omit → unchanged, `[]` → creator-only writes (unioned into `allowed_access`) |
| `comments_enabled` | bool | no | per-DOCUMENT comment switch — applies to every version of the slug, and only the artifact's OWNER (first version's creator, unless transferred) or an admin may set it |

**Returns:** the refreshed `ArtifactInfo`.

### `get_artifact`

Fetch metadata for one artifact by UUID or slug.

| Param | Type | Required |
|---|---|---|
| `ident` | string | yes |
| `version` | integer | no |

**Returns:** `ArtifactInfo` (metadata only, no content) — including `size_bytes` and
`sha256`. This is the cheap way to gauge how large an artifact is *before* reading it:
for a large (blob-backed) artifact it doesn't transfer the content.

A missing or unreadable `ident` returns `{"exists": false, "ident": "<ident>"}` as a
normal result rather than an RPC error, so `get_artifact` doubles as the existence
check to run before `add_artifact`/`append_artifact`.

### `read_artifact`

Fetch the content of an artifact. Textual content_types come back as UTF-8 text; other
types are base64-encoded. Pass `max_bytes` to read only the first N bytes of a large
artifact instead of pulling it whole into context.

| Param | Type | Required | Notes |
|---|---|---|---|
| `ident` | string | yes | UUID or slug |
| `version` | integer | no | slug → latest readable |
| `max_bytes` | integer | no | cap the bytes returned; the reply flags `truncated` |

**Returns:** the content envelope (text, or base64 for binary —
`internal/mcp/server.go`), annotated with `size_bytes` (full artifact size), `sha256`,
`returned_bytes` (how many this reply carries), and `truncated` (true when `max_bytes`
cut it short). `size_bytes`/`sha256` describe the whole artifact, so they're accurate
even on a capped read.

A missing or unreadable `ident` returns `{"exists": false, "ident": "<ident>"}` as a
normal result rather than an RPC error — a read-before-create probe no longer shows
up as a failed tool call. (Missing and access-denied answer identically by design, so
the soft miss leaks nothing about whether the slug exists.)

### `list_artifacts`

List artifacts (filterable). All params optional.

| Param | Type | Notes |
|---|---|---|
| `type` | string | artifact type, or a pseudo-type (`MARKDOWN`, `HTML`, `DIAGRAM`, `JSON`, `PDF`, `IMAGE`) that matches a content-type family |
| `creator` | string | creator email; exact, or a `*` glob |
| `access` | string | email that is the creator or a literal entry in `allowed_access` or `allowed_write`; case-insensitive, no glob |
| `scope` | string | filter by scope |
| `labels` | string[] | filter by labels (all must match) |
| `limit` / `offset` | integer | pagination; `limit` defaults to 50, and a value over 500 is clamped to 500 |
| `order_by` | string | `created` (default) \| `title` \| `type` \| `slug` \| `version` \| `creator` \| `scope` |
| `order_dir` | string | `desc` (default) \| `asc` |
| `include_archived` | boolean | non-admins still see only their own archived |
| `harness` / `session` / `agent` | string | filter by DECLARED [write origin](../architecture/write-provenance.md); `*` globs allowed. `session` is how you get from one document to everything else that agent run wrote |

**Returns:** `{ "artifacts": ArtifactInfo[], "total": int }`. Each `ArtifactInfo`
carries `size_bytes`, so you can gauge document sizes straight from the listing.

### `search_artifacts`

Substring search over title, description, slug. `q` may be omitted when `labels` or
`scope` is given (for example, to enumerate a dataset by label); a call with none of the
three is an error.

| Param | Type | Required |
|---|---|---|
| `q` | string | no — free text plus field tokens: `label:`, `creator:`, `scope:`, `type:`, `via:`, and `harness:` / `session:` / `agent:` for the declared write origin |
| `scope` | string | no |
| `labels` | string[] | no |
| `limit` / `offset` | integer | no |
| `order_by` / `order_dir` | string | no — same values as `list_artifacts`; an explicit `order_by` replaces relevance ranking |
| `include_archived` | boolean | no |

**Returns:** same shape as `list_artifacts`.

### `list_artifact_versions`

List accessible non-deleted versions of a slug, newest first.

| Param | Type | Required |
|---|---|---|
| `slug` | string | yes |

Optional `limit` is an integer from 1 to 500 (default 50).
Optional `before_version` returns versions strictly below that integer.

**Returns:** `{ "versions": ArtifactInfo[], "next_before_version"?: integer }`.
Pass the returned cursor as `before_version` to fetch the next page. The cursor
is omitted when no more versions remain. Rows contain metadata, not content.

### `archive_artifact`

Soft-delete by UUID (one version) or slug (all versions). By UUID: the version's
creator, the document's owner, or `MANAGE_ARTIFACTS`. By slug: the document's owner,
the creator of every version, or `MANAGE_ARTIFACTS`. A non-admin archiving a skill also needs write access to it, and a version
written on your behalf by a service principal does not count as yours. Unauthorized calls error.

| Param | Type | Required |
|---|---|---|
| `ident` | string | yes |

**Returns:** `{ "archived_count": int }`.

### `list_package_files`

List entries inside a PACKAGE artifact.

| Param | Type | Required |
|---|---|---|
| `ident` | string | yes |
| `version` | integer | no |

**Returns:** `{ "entries": [{ path, size, sha256, content_type }], "entry_point"? }`.

### `read_package_file`

Read one file from inside a PACKAGE artifact. Pass `max_bytes` to read only the first N
bytes of a large file.

| Param | Type | Required | Notes |
|---|---|---|---|
| `ident` | string | yes | UUID or slug |
| `path` | string | yes | package-relative path |
| `version` | integer | no | slug → latest readable |
| `max_bytes` | integer | no | cap the bytes returned; the reply flags `truncated` |

**Returns:** the content envelope (base64 for binary, as `read_artifact`), annotated with
`size_bytes` (the file's full size), `returned_bytes`, and `truncated`.

### `list_comments`

List comment threads (with their comments) on an artifact. Read-only; only returns
comments on artifacts the caller can already read. Available only when the comments
service is configured.

| Param | Type | Required | Notes |
|---|---|---|---|
| `ident` | string | yes | UUID or slug |
| `version` | integer | no | slug → latest readable |
| `exclude_resolved` | boolean | no | omit resolved threads |

**Returns:** `{ "threads": Thread[] }` (same Thread/Comment shape as the
[comments REST API](rest-api.md#comments-authed)).

### `add_comment`

Start a comment thread on an artifact, or add to its document-level thread.

| Param | Type | Required | Notes |
|---|---|---|---|
| `ident` | string | yes | UUID or slug |
| `version` | integer | no | pin a slug version |
| `body` | string | yes | plain text comment body |
| `quote` | string | no | prose as the page renders it, not raw markdown; omit for document-level, and on a PACKAGE or APP, whose comments are document-level only |

**Returns:** `{ artifact_id, slug?, version?, thread, mentions_notified, mentions_unreachable }`.

Quote rendered prose, not raw markdown. An address written as `@user@example.com`
in the body sends that person a DM if they can read the artifact; quote prior
mentions only when you mean to re-notify them.

### `reply_to_comment`

Reply to an existing thread.

| Param | Type | Required |
|---|---|---|
| `thread_id` | string | yes |
| `body` | string | yes |

**Returns:** the created `Comment`. Mention behavior is the same as
`add_comment`.

### `resolve_comment`

Mark a thread resolved, or reopen it. Resolving the same state twice is a no-op.

| Param | Type | Required | Notes |
|---|---|---|---|
| `thread_id` | string | yes | |
| `reopen` | boolean | no | `true` reopens instead of resolving |

**Returns:** the updated `Thread`.

### `map_get`

Read from a MAP. Pass `key` for one entry, or `prefix` to list a page of entries whose
keys start with it; omit both to list from the beginning. A list page returns a
`cursor` — pass it back to continue. Also returns the map's key and byte counts against
their limits.

| Param | Type | Required | Notes |
|---|---|---|---|
| `slug` | string | yes | |
| `key` | string | no | one entry; mutually exclusive with `prefix` |
| `prefix` | string | no | list entries under this key prefix |
| `cursor` | string | no | continue a previous page |
| `limit` | int | no | page size, default 100, max 1000 |

**Returns:** one `entry`, or `{ "entries": [...], "cursor": string, "stats": {...} }`.

### `map_put`

Write entries to a MAP — one call covers a single write and a batch of up to 100.
Creates the MAP at v1 when the slug does not exist, in which case `title` is required.
At most one guard per entry: `if_absent` writes only when the key is free, and
`if_rev` writes only when the entry is still at that revision. Without a guard the
write is last-wins. A lost guard is a result, not a tool error: the reply sets
`conflict: true`, and the losing entry comes back with the incumbent that won. (The
REST route answers the same case with `409`.)

| Param | Type | Required | Notes |
|---|---|---|---|
| `slug` | string | yes | |
| `entries` | object[] | yes | `{key, value, if_absent?, if_rev?}`; ≤ 100 |
| `title` | string | no | required when this call creates the map |
| `description` / `labels` / `scopes` | | no | read only on the creating call |
| `allowed_access` / `allowed_write` | string[] | no | read only on the creating call; refused otherwise |

**Returns:** `{ "results": [...], "stats": {...}, "conflict": boolean }`.

### `map_delete`

Delete keys from a MAP, up to 100 per call. Deleting a key that is not there succeeds
with a count of zero.

| Param | Type | Required | Notes |
|---|---|---|---|
| `slug` | string | yes | |
| `keys` | string[] | yes | ≤ 100 |

**Returns:** `{ "deleted": int }`.

### `map_snapshot`

Freeze a MAP's current keys as a new immutable version, stored as NDJSON — one
`{key, value, rev, updated_at, updated_by}` object per line, in key order. This is what
makes a map citable, since `/s/<slug>` resolves to the latest snapshot rather than to
the live head. A snapshot matching the latest version is a no-op and returns it with
`unchanged: true`, so snapshotting an idle map on a schedule does not grow its version
chain.

| Param | Type | Required | Notes |
|---|---|---|---|
| `slug` | string | yes | |

**Returns:** `{ "unchanged": boolean, "version": int, "entries": int, "artifact_id": string, "size_bytes": int }`.

## OAuth for MCP clients {#oauth}

A client that can't present an `arti_session` cookie or a pre-issued JWT authenticates
through arti's OAuth endpoints — RFC 7591 dynamic client registration plus an RFC 6749
authorization-code grant with PKCE. This is how Runlayer and similar gateways connect
without pre-shared credentials.

### Discovery

On an unauthenticated `/mcp` call, arti returns `401` with a `WWW-Authenticate` header
pointing at its protected-resource metadata (absolute URL, per RFC 9728). Two
discovery documents (`internal/auth/wellknown.go`):

- `GET /.well-known/oauth-protected-resource` (also served at the RFC 9728 §3.1
  path-scoped form `/.well-known/oauth-protected-resource/mcp`, which is what the
  `401` advertises) — `resource`, `authorization_servers`,
  `bearer_methods_supported`, `resource_documentation`.
- `GET /.well-known/oauth-authorization-server` — `authorization_endpoint`,
  `token_endpoint`, `registration_endpoint`, `code_challenge_methods_supported: ["S256"]`,
  `token_endpoint_auth_methods_supported: ["none","client_secret_basic",
  "client_secret_post"]`.

### Flow

| Step | Endpoint | Notes |
|---|---|---|
| 1. Register | `POST /oauth/register` | Body `{ client_name?, redirect_uris, … }`. Redirect URIs must be `https://` or `http://localhost`. Returns `client_id` (+ `client_secret` unless auth method `none`). |
| 2. Authorize | `GET /oauth/authorize` | Requires `client_id`, `redirect_uri`, `response_type=code`, `code_challenge` (S256), `code_challenge_method=S256`, `state`. The caller's identity comes from the signed `arti_session` cookie, or from the upstream proxy headers where `ARTI_AUTH_MODE=proxy` declares a proxy overwrites them; an unidentified caller is redirected to `/auth/login` and returned here. Identity is checked against the email-domain allowlist, and against the required-groups list on the proxy path. Renders a consent page naming the client and the redirect URI; issues nothing by itself. |
| 2b. Approve | `POST /oauth/authorize/confirm` | The consent page's submit. Carries the page's signed `consent` blob and its `SameSite=Strict` identity cookie, so only the user who was shown the page can approve it. Redirects back with a single-use `code` (10-min TTL). |
| 3. Token | `POST /oauth/token` | `grant_type=authorization_code` with `code`, `redirect_uri`, `code_verifier`, client auth; or `grant_type=refresh_token`. Returns `{ access_token, refresh_token, token_type: "Bearer", expires_in, scope }`. |

Token lifetimes (`cmd/arti-server/cmd_serve.go:231`): access **7 days**, refresh
**90 days**. The client secret is stored only as a hash. Use the returned access token as
`Authorization: Bearer …` on `/mcp`.

## See also

- [REST API](rest-api.md) — the same operations over plain HTTP, plus the full route map.
- [APP SDK](app-sdk.md) — the apps proxy and the *other* MCP servers APPs can reach.
- [Configuration](configuration.md#auth) — auth, allowlist, and signing-key env vars.
