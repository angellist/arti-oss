---
title: Using the API
order: 3
summary: Call arti's HTTP API from a service, script, or agent — the credential menu (session, CLI login, device flow, API key, service key, service secret), how to mint a self-serve upload API key, and a first request.
---

# Using the API

Everything arti does is an HTTP call. The web UI, the CLI, and the MCP server all
sit on top of the same REST surface at `https://arti.example.com`, and
you can drive it directly from any language that can make an HTTPS request.

This guide is about **getting access** — which credential to use and how to get
one. For the endpoint patterns (create, append, fetch, list, errors) see
[As an API consumer](../recipes/api-consumer.md); for the exhaustive route list
see the [REST API reference](../reference/rest-api.md).

Base URL in production: `https://arti.example.com`. Every `/api/*`
route is authenticated — you send `Authorization: Bearer <token>` (or, in a
browser, the `arti_session` cookie).

## Getting a token — the credential menu

There are six ways to authenticate, in two families. **Full-access** credentials
act as you across the whole API (subject to each artifact's read rules).
**Upload-scoped** credentials are deliberately weak: create, append, and read
artifacts, nothing else.

| Credential | For | How you get it | Lifetime | Scope |
|---|---|---|---|---|
| `arti_session` cookie | Humans in the web app | Automatic after SSO login | 7 days | Full |
| CLI login | A person at a terminal | `arti login` (browser PKCE) | 7-day access, 90-day refresh | Full |
| **API key** | A service/script you own | Self-serve, **in the web app only** — [Settings → API Keys](#api-keys-self-serve) | Up to 365 days (default 90); no auto-refresh. Admins with `MANAGE_API_KEYS` can also pick **Never** | **Upload only** |
| **Device flow** | A headless agent needing a human to vouch | [RFC 8628 device flow](../recipes/agent.md) — human approves once | 24-hour access (+30-day refresh for a standing agent) | **Upload only** |
| **Service key** | A service principal (a non-person identity an admin added) | An admin with `MANAGE_API_KEYS` mints it from a browser session with [`POST /api/admin/service-keys`](../reference/rest-api.md#post-apiadminservice-keys); no Settings page covers it | Up to 365 days (default 90), or never with `never_expires` | Full, as that principal — including `/mcp` |
| Service secret | Service-to-service backends | Operator sets `ARTI_SERVICE_SECRET`; send `X-Arti-Service-Secret` | Static | Service principal |

Both upload-scoped credentials run through the **same** default-deny guard
(`EnforceUploadScope`): they may only `GET /api/me`, read artifacts
(`GET /api/artifacts…`), create (`POST /api/artifacts`), and append
(`POST /api/artifacts/by-slug/{slug}/append`) — everything else is `403`, even for
an admin. Both are also capped at **200 MiB per request** body
(`ARTI_DEVICE_MAX_UPLOAD_BYTES`), the same ceiling every other write door has. See [Auth architecture](../architecture/auth.md).

### Which one when

- **You're a person at a terminal** → `arti login` (the [CLI](command-line.md)), or
  just use the [web UI](web-ui.md).
- **You run and own a long-lived service or script that uploads** (a nightly job,
  a dashboard publisher) → mint an **API key**. It's the least ceremony: no
  browser, no refresh dance, tied to you, revocable.
- **You're a headless agent in a platform you don't fully control** (Runlayer,
  Devin, a CI sandbox) → the **device flow** leases a temporary token after a
  human approves once; or drop your own **API key** into `ARTI_TOKEN`. Either way
  you upload large payloads over plain HTTP, which keeps the bytes **out of the
  model's context window** (unlike the MCP `add_artifact` tool, which routes
  content through the model) — cheaper and more reliable for anything big.
- **You're an internal backend calling arti machine-to-machine** → a service key
  for a service principal an admin set up for it, or the service secret. A service
  principal holding `ASSERT_ACTOR` can also write on a person's behalf with
  [`X-Arti-Acting-For`](../reference/rest-api.md#writing-on-a-persons-behalf-x-arti-acting-for).

## API keys (self-serve) {#api-keys-self-serve}

An API key is a long-lived, personal, **upload-only** bearer — the low-ceremony
way to let a service you own publish to arti. Every key is **tied to you**: all
uploads are attributed to your email, exactly as if you'd run them yourself. A
self-serve key always carries the `upload` scope, so it can create, append, and read —
never delete, edit metadata, manage access, or reach admin/MCP. (Full-access
`service` keys exist only for service principals, and only an admin mints them.)

Keys look like `arti_upload_XXXXX…` and are shown **once**, at creation — arti
stores only a SHA-256 hash, so it can never show you the secret again. Lost it?
Revoke and mint a new one.

### Create one in the UI

Go to **Settings → API Keys** (`/settings/keys` — the tab is available to
everyone) and click **Create key**. Give the key a **name** (e.g. `ci-upload`); the
access is fixed at **Read + Upload**. Pick an expiry (30 / 90 / 180 / 365 days;
default 90; holders of `MANAGE_API_KEYS` also see **Never**, a key valid until revoked) and click **Generate**. The full key is revealed once in the same dialog —
copy it immediately; closing the dialog asks you to confirm that you have. The list
shows each key's prefix, created/expiry dates, last-used time, and status (Active /
Expired / Revoked), with a Revoke button. Holders of `MANAGE_API_KEYS` also get an
**All keys** tab covering every owner.

A badge appears on the **Settings** entry in the side rail when any active key is
within **7 days** of expiring — keys do **not** auto-refresh, so rotate before then (mint a new key,
swap it into `ARTI_TOKEN`, revoke the old one).

### Keys are created in the web app, not over REST

`POST /api/keys` accepts only the browser session credential. A bearer token —
the arti CLI's, an MCP client's, the service secret, or another API key — gets
`403`, whatever the caller's own rights are.

The reason is what happened without the restriction: an agent holding one
person's CLI token minted a year-long key under that person's name, the key was
then stored in a shared agent platform and used by other people, and every
document it wrote read as that person's own work. A credential authenticates as
its owner, so no permission check can tell the person from the agent. Requiring
the session cookie asks for the one credential a script does not hold.

Two consequences for automation:

- Mint the key in [Settings → API Keys](#api-keys-self-serve) and put it in your
  CI secret store. Rotation is the same act; there is no API to script it.
- Both of these are **off by default** and live in Settings → Notifications, as
  your own choice: a DM when a key appears under your name, and a DM the first
  time one of your keys answers from a network it has never answered from. Only
  keys are notified about, and everything is shown in Settings either way.

The `201` response from the web app carries the plaintext key **once**, as `key`:

```json
{
  "id": "…uuid…",
  "name": "ci-upload",
  "key_prefix": "arti_upload_AbCdE",
  "owner_email": "you@example.com",
  "scopes": ["upload"],
  "created_at": "2026-07-02T…Z",
  "expires_at": "2026-09-30T…Z",
  "last_used_at": null,
  "revoked_at": null,
  "key": "arti_upload_…full-secret-shown-once…"
}
```

Listing and revoking stay open to any full-access credential: `GET /api/keys`
lists yours, `DELETE /api/keys/{id}` revokes one. Revocation is deliberately
scriptable — a kill switch should be easy to reach. Full shapes:
[REST API → API keys](../reference/rest-api.md#api-keys).

### Use it

The key is a plain bearer. Anywhere you'd use a token, use the key:

```sh
export ARTI_TOKEN=arti_upload_…
# the CLI picks up ARTI_TOKEN automatically:
arti add report.md --slug nightly-eval --title "Nightly eval $(date +%F)" --label run-record
# or raw curl:
curl -sX POST https://arti.example.com/api/artifacts \
  -H "Authorization: Bearer $ARTI_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{ "artifact_type":"TEXT","named_slug":"nightly-eval","title":"Nightly eval",
        "content_type":"text/markdown","content":"# Results\n" }'
```

**Uploading HTML or JavaScript?** Gzip the request body and send
`Content-Encoding: gzip`. Cloudflare's WAF inspects request bodies and
false-matches its `<script>` rule on inline HTML/JS, returning `403` before the
request reaches arti — a gzipped body carries no matchable markup, and the server
decompresses it transparently. Do this for **any** HTML/JS upload, even a single
file; PACKAGE/APP zips are already compressed and need nothing. The `arti` CLI and
the web upload gzip textual uploads automatically; over raw `curl`:

```sh
jq -n --arg c "$(base64 < report.html)" \
  '{artifact_type:"TEXT",content_type:"text/html",named_slug:"q3-report",title:"Q3 Report",content_base64:$c}' \
  | gzip | curl -sX POST https://arti.example.com/api/artifacts \
      -H "Authorization: Bearer $ARTI_TOKEN" \
      -H 'Content-Type: application/json' -H 'Content-Encoding: gzip' \
      --data-binary @-
```

## Device flow (headless agents)

When a human needs to vouch for a browserless agent — an agent sandbox, a hosted
task — arti implements the [RFC 8628 device authorization grant](../recipes/agent.md):
the agent prints a short code, a human approves it once through SSO, and the agent
polls for an upload-scoped `ARTI_TOKEN`. It's the right choice when the identity
should be a *specific approving human* and the access should be *temporary*. The
full walkthrough (poll loop, refresh, revocation) is in
[As an agent (headless)](../recipes/agent.md).

## A first request

With any token in `$TOKEN`, confirm who you are, then read the catalog:

```sh
# identity + effective permissions
curl -s -H "Authorization: Bearer $TOKEN" \
  https://arti.example.com/api/me

# newest 10 artifacts you can read
curl -s -H "Authorization: Bearer $TOKEN" \
  'https://arti.example.com/api/artifacts?order_by=created&order_dir=desc&limit=10'
```

From here, the [API consumer recipe](../recipes/api-consumer.md) walks through
creating, appending, fetching, listing, and error handling with real `curl`.

## Related

- [As an API consumer](../recipes/api-consumer.md) — the endpoint tour.
- [As an agent (headless)](../recipes/agent.md) — the full device-flow walkthrough.
- [REST API reference](../reference/rest-api.md) — every route, param, and field.
- [CLI](../reference/cli.md) — the `arti` client and `ARTI_TOKEN`.
- [Auth architecture](../architecture/auth.md) — how each credential is verified and scoped.
- [Configuration](../reference/configuration.md#auth) — the env vars that gate auth and limits.
