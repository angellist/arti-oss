---
title: As an API consumer
order: 2
summary: Integrate arti's REST API from a service or script — auth, the create/fetch/list/search endpoints, pagination, filtering, content types, and error handling, with real curl.
---

# As an API consumer

You're writing a service or script that talks to arti over HTTP — to publish
generated documents, mirror a catalog, or pull artifacts into another system.
This page is the task-oriented tour; the [REST API reference](../reference/rest-api.md)
is the exhaustive surface.

Base URL in production: `https://arti.example.com`. Every example
below is relative to it.

## Authenticate

Every `/api/*` route requires a bearer token (`Authorization: Bearer <token>`).
How you get one depends on what you are — the [Using the API](../guides/api.md) guide
compares all the options; the common ones:

- **A service or script you own** — mint a self-serve
  [API key](../guides/api.md#api-keys-self-serve) (`arti_upload_…`). Long-lived, tied
  to your email, and `upload`-scoped (create, append, read only). The least ceremony
  for a standing uploader.
- **A headless agent / sandbox** where a human should vouch — use the
  [device flow](agent.md) to get an `ARTI_TOKEN`, also `upload`-scoped.
- **A service with a full session token** — a normal user/service JWT (from the
  CLI login or the SSO gateway) carries full access subject to the artifact's
  access rules.

The access rules are the same regardless of token: you see an artifact if its
`allowed_access` patterns match your email (`*` = everyone authenticated; an
empty list = creator-only). Admins with `MANAGE_ARTIFACTS` bypass read filtering.

## Create an artifact

`POST /api/artifacts`. JSON for text or small payloads; multipart for binary.
The artifact types you create here are `TEXT`, `PACKAGE`, `APP`, `ATTACHMENT`
(`internal/store/pgstore/store.go`); a fifth, `MAP`, is a key/value store created
through its own [MAP routes](../reference/rest-api.md#map-routes-under-apiartifactsby-slugslugmap).
Global upload cap: 200 MiB. Reusing a
`named_slug` publishes the next version — but only if you can *read* the existing slug;
otherwise it's a `404`, so you can't fork or probe someone else's slug.

### TEXT (JSON)

```sh
curl -sX POST https://arti.example.com/api/artifacts \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{
    "artifact_type": "TEXT",
    "named_slug": "weekly-report",
    "title": "Weekly Report 2026-06-19",
    "content_type": "text/markdown",
    "content": "# Summary\n\n…",
    "labels": ["report", "weekly"],
    "allowed_access": ["*@example.com"]
  }'
```

Key body fields (`internal/artifacts/dto.go`, `CreateRequest`):

| Field | Notes |
|---|---|
| `artifact_type` | `TEXT` (default), `PACKAGE`, `APP`, `ATTACHMENT`. |
| `named_slug` | Optional. Omit → a UUID-only artifact. Reusing a slug creates the next version. |
| `title` | Required. |
| `content_type` | Required. TEXT must be `text/*`, `application/json`, `application/yaml`, `application/javascript`, `application/x-ndjson`, or a `+json` type. |
| `content` | Raw UTF-8 text. |
| `content_base64` | Binary alternative to `content`. |
| `labels` | String array; trimmed + deduped. |
| `scopes` | Arbitrary grouping strings (e.g. `a:bt-auto-route`). |
| `allowed_access` | Email-glob patterns. Absent → inherit prior version, else `["*"]`. Empty `[]` → creator-only. |
| `allowed_write` | Who may write (new version, append, edit). Absent → write follows read; `[]` → creator-only writes. |
| `entry_point` | PACKAGE/APP entry file override. |
| `ensure_new` | With `named_slug`: `409` if the slug already exists (don't accidentally version someone else's doc). |
| `expected_latest_version` | With `named_slug`: publish only if the slug is still at this version (`409 stale-base-version` otherwise). |
| `allow_type_change` | Permit a version that changes `artifact_type` or the base of `content_type` (`409 type-change` without it). |

Success is `201` with the artifact metadata (`ArtifactInfo`, below), including a
canonical `url`.

### Binary (multipart)

Send raw bytes — no base64. Form fields: `file` (the bytes), `title`,
`content_type`, optional `artifact_type`, `named_slug`, `description`, and
repeatable `labels`.

```sh
curl -sX POST https://arti.example.com/api/artifacts \
  -H "Authorization: Bearer $TOKEN" \
  -F 'file=@diagram.pdf' \
  -F 'title=Architecture diagram' \
  -F 'content_type=application/pdf' \
  -F 'artifact_type=ATTACHMENT' \
  -F 'labels=design'
```

### HTML / JavaScript (gzip past the WAF)

Cloudflare's WAF inspects request bodies and false-matches its `<script>` rule on
inline HTML/JS, so a plain HTML upload can `403` before it reaches arti. Gzip the
body and send `Content-Encoding: gzip` — the server decompresses transparently,
and the compressed bytes carry no markup for the WAF to match. Do this for **any**
HTML/JS upload, even a single file (the `arti` CLI and web upload do it
automatically for textual content; PACKAGE/APP zips need nothing):

```sh
jq -n --arg c "$(base64 < report.html)" \
  '{artifact_type:"TEXT",content_type:"text/html",named_slug:"q3-report",title:"Q3 Report",content_base64:$c}' \
  | gzip | curl -sX POST https://arti.example.com/api/artifacts \
      -H "Authorization: Bearer $TOKEN" \
      -H 'Content-Type: application/json' -H 'Content-Encoding: gzip' \
      --data-binary @-
```

The `413` size cap applies to the decompressed size.

### PACKAGE / APP

A `PACKAGE` is a zip; an `APP` is a zip that also contains `arti-app.json`
(see [As an arti APP developer](app-developer.md)). Send the zip bytes via
`content_base64`, or upload the directory with the CLI (`arti add ./dir`), which
zips deterministically for you.

## Append to a running log

`POST /api/artifacts/by-slug/{slug}/append` adds content as a new version
without you fetching-then-reposting. It's the right primitive for an append-only
log an agent writes to repeatedly.

```sh
curl -sX POST https://arti.example.com/api/artifacts/by-slug/run-log/append \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{
    "content": "2026-06-19T10:00Z step 3 ok",
    "separator": "\n",
    "idempotency_key": "step-3-2026-06-19",
    "title": "Run log",
    "content_type": "text/markdown"
  }'
```

- **Idempotency.** The server caches the first success per `(idempotency_key,
  creator)` for 24h and replays it on retry, returning header
  `X-Arti-Idempotent-Replay: true`. Use a stable hash of the logical event so a
  crash-retry doesn't double-append.
- **Auto-create.** If the slug doesn't exist, the first append creates v1 —
  `title` and `content_type` are required in that path, optional thereafter.
- **Separator.** Inserted between old and new body; default `"\n\n"`, pass `""`
  for none.
- Fields not supplied (`scopes`, `labels`, `allowed_access`) inherit from the
  prior version.

## Fetch

| Goal | Request |
|---|---|
| Metadata by UUID | `GET /api/artifacts/{id}/meta` |
| Content by UUID | `GET /api/artifacts/{id}` |
| Metadata by slug (latest) | `GET /api/artifacts/by-slug/{slug}` |
| Content by slug | `GET /api/artifacts/by-slug/{slug}/raw` |
| A specific version | append `?version=N` to either by-slug route |
| All versions of a slug | `GET /api/artifacts/by-slug/{slug}/versions` |
| Files in a PACKAGE/APP | `GET /api/artifacts/{id}/files` |
| One file from a PACKAGE/APP | `GET /api/artifacts/{id}/files/{path}` |

Metadata responses are `ArtifactInfo`:

```json
{
  "artifact_id": "550e8400-e29b-41d4-a716-446655440000",
  "artifact_type": "TEXT",
  "named_slug": "weekly-report",
  "version": 3,
  "title": "Weekly Report 2026-06-19",
  "description": null,
  "content_type": "text/markdown",
  "size_bytes": 4096,
  "sha256": "…",
  "creator": "alice@example.com",
  "scopes": [],
  "labels": ["report", "weekly"],
  "allowed_access": ["*@example.com"],
  "metadata": {},
  "created_at": "2026-06-19T10:30:00Z",
  "modified_at": "2026-06-19T10:30:00Z",
  "deleted_at": null,
  "url": "https://arti.example.com/s/weekly-report/3"
}
```

A by-slug fetch returns the latest version *the caller can read* — newer
restricted versions stay hidden.

## List, search, filter

`GET /api/artifacts` lists the catalog; `GET /api/artifacts/search?q=…` adds
substring matching on title/description. Both share the same filter and
pagination params and return `ListResponse` (`{ "artifacts": [...], "total": N }`).

List and search rows carry two extra fields that single-artifact fetches don't:
`comment_count` (live comments on that *version* — comments anchor to
`artifact_id`) and `open_thread_count` (how many of its threads are unresolved).
They are computed for the whole page in one query. Both are omitted, rather than
zero, if that count could not be produced — so treat "absent" as unknown and `0`
as genuinely no comments.

### Pagination

| Param | Default | Notes |
|---|---|---|
| `limit` | 50 | Page size. A value over 500 is clamped to 500. |
| `offset` | 0 | Skip N rows. |
| `order_by` | — | `title`, `type`, `slug`, `version`, `creator`, `scope`, `created`, `archived`, `views`. |
| `order_dir` | — | `asc` / `desc`. |

`total` is the unpaginated count, so you can page with
`offset += limit` until `offset >= total`.

### Filtering

| Param | Effect |
|---|---|
| `type` | `TEXT`, `PACKAGE`, `APP`, `ATTACHMENT`, `MAP`, or a pseudo-type — `MARKDOWN`, `HTML`, `DIAGRAM`, `JSON`, `PDF`, `IMAGE` — that matches a content-type family. |
| `creator` | The version's creator email. Exact, or a `*` glob (`alice*`). |
| `owner` | The document's owner email. Exact, or a `*` glob. |
| `access` | Rows where this email is the creator or is listed literally in `allowed_access` or `allowed_write`. Case-insensitive, no glob. |
| `scope` | Exact scope match, or a `*` glob. |
| `via` | The credential that wrote it, e.g. `apikey:<id>`, or `apikey:*` for any API key. |
| `slug` | Exact slug (drills into one slug, shows its versions). |
| `label` | Repeatable; multiple labels are ANDed. |
| `all_versions=true` | Show every version, not just the latest per slug. |
| `archived` | `only`, `include`, or unset (hide archived). |

`creator` is per version, so `access` in the default latest-per-slug view misses a
document where the email created only an older version and is on neither ACL list —
pair it with `all_versions=true` when you need every version considered.

```sh
# every report-labeled markdown doc by one author, newest first, page 1
curl -s -H "Authorization: Bearer $TOKEN" \
  'https://arti.example.com/api/artifacts?type=MARKDOWN&label=report&creator=alice@example.com&order_by=created&order_dir=desc&limit=25'
```

`search` additionally parses `field:value` tokens in `q` — `slug:`, `creator:`,
`owner:`, `access:`, `scope:`, `type:`, `label:`, `content_type:`, `via:`, and
`bookmarked:me`.
`creator:`, `scope:`, `type:`, `label:`, and `content_type:` can be negated with a
leading `-`. Bare words are title/description substring search:

```sh
curl -s -H "Authorization: Bearer $TOKEN" \
  --data-urlencode 'q=label:eval -type:ATTACHMENT nightly' \
  -G 'https://arti.example.com/api/artifacts/search'
```

For building faceted UIs, `GET /api/artifacts/aggregates` returns top-30
histograms of scopes, scope types, labels, and content types (cached 60s per caller).
`GET /api/artifacts/aggregates/browse?facet=label` returns every value of one facet
with its count, paged — see the [REST reference](../reference/rest-api.md#get-apiartifacts-and-apiartifactssearch).

## Error handling

Non-2xx responses are JSON: `{ "detail": "...", "code": "..." }`. Switch on the
HTTP status; `code` is a stable machine string for the common cases.

| Status | `code` | When |
|---|---|---|
| `400` | `bad-request` | Bad JSON, wrong content-type for the type, missing `title`, invalid UUID. |
| `403` | `forbidden` | Not allowed to archive or edit (creator, owner, or admin only), or an upload-scoped token hitting a denied route. |
| `404` | `not-found` | Missing, or you lack read access (access denial is masked as 404, not 403). |
| `409` | `slug-exists` / `stale-base-version` / `type-change` / `conflict` | `ensure_new` and slug taken; the slug moved past `expected_latest_version`; the version would change the document's type; or a concurrent append lost the race. |
| `410` | `idempotency-stale` | A cached idempotent reply points at a now-inaccessible artifact. |
| `413` | `too-large` | Body over the 200 MiB limit. |
| `500` | `internal` | Server-side fault. |

Treat `409 conflict` on append as retryable; `404` on a fetch means "gone or not
yours" — don't retry.

## Related

- [REST API reference](../reference/rest-api.md) — every endpoint, param, and field.
- [As an agent (headless)](agent.md) — getting an upload token without a browser.
- [Concepts](../overview/concepts.md) — slugs, versions, scopes, labels.
- [Data model](../architecture/data-model.md) — how artifacts are stored.
