---
title: Configuration
order: 5
summary: Every environment variable arti-server and the web frontend read — with defaults and meaning, grouped by area.
---

# Configuration

`arti-server` is configured through environment variables (it's k8s-friendly),
loaded by the typed `internal/config` package. The Next.js frontend reads a few
of its own. This page lists every variable and its default.

Structured, non-secret settings can also come from an optional YAML file named
by `ARTI_CONFIG_FILE`. Precedence is: built-in defaults → YAML file →
environment variables. The YAML keys are the `yaml:` tags in `internal/config/config.go`;
`config.example.yaml` in the repo root is a starting point. Secret-bearing settings (credentials, keys, tokens —
including `ARTI_DATABASE_URL`) are environment-only; putting one in the YAML
file fails startup as an unknown key, as does any typo'd key.

`ARTI_DATABASE_URL` and `S3_BUCKET` are **required** (the server refuses to start without
them). Everything else has a default. For a runnable starting point see `.env.example` in
the repo root.

After any configuration change, run **`arti-server doctor`**: it validates the
configuration and probes each dependency (database + migration status, object-store
bucket with a write/read/delete probe object, issuer discovery), failing with the exact
variable name and fix. `--config-only` skips network checks;
`--print-effective-config` prints the resolved configuration with secret fields omitted.

## Server & addressing

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_CONFIG_FILE` | `""` | Path to the optional YAML configuration file (see above). Empty → environment and defaults only. |
| `ARTI_ADDR` | `:8090` | TCP address the Go binary listens on. |
| `ARTI_BASE_URL` | `http://localhost:8090` | Canonical hostname stamped into every emitted artifact URL and used to build OAuth/metadata absolute URLs. |
| `ARTI_WEB_URL` | `""` | Upstream Next.js URL to reverse-proxy all non-API routes to. Empty → no FE proxy (the binary serves API/MCP only). |
| `ARTI_COOKIE_SECURE` | `false` | Set the `Secure` flag on `arti_session`. Must be `true` behind HTTPS, `false` for localhost. |

## Auth {#auth}

Interactive login is selected by `ARTI_AUTH_MODE`: `oidc` (arti runs the
authorization-code flow itself against any compliant issuer — PKCE + nonce,
callback at `/auth/callback`), `proxy` (a trusted reverse proxy injects
identity headers; the legacy default when unset), or `disabled` (local dev).
The HS256 signing key powers sessions, the CLI pair flow, and test-mode
tokens. See the [auth architecture](../architecture/auth.md).

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_AUTH_MODE` | `""` | `oidc` \| `proxy` \| `disabled`. Empty behaves like `proxy`. `oidc` requires the issuer URL and client ID and fails startup without them. |
| `AUTH_OIDC_CLIENT_ID` | `""` | OAuth client ID arti is registered as at the issuer (`oidc` mode). |
| `AUTH_OIDC_CLIENT_SECRET` | `""` | That client's secret. Environment-only. |
| `AUTH_OIDC_SCOPES` | `openid,email,profile` | Scopes requested during built-in login. |
| `AUTH_OIDC_GROUPS_CLAIM` | `groups` | ID-token claim carrying group membership (providers disagree on the name). |
| `AUTH_DEX_ISSUER_URL` | `""` | Dex OIDC issuer. Empty → OIDC auth disabled (the verifier is nil). |
| `AUTH_JWT_AUDIENCE` | mode-dependent | Expected `aud` claim on **raw ID-token bearer auth** (interactive login verifies against the client ID and ignores this). Unset it resolves to `AUTH_OIDC_CLIENT_ID` in `oidc` mode — what Google, Okta, Entra, Auth0 and every other standard issuer put in `aud` — and to `auth` otherwise, the Dex-behind-oauth2-proxy audience. Set it only to override. |
| `AUTH_REQUIRED_GROUPS` | `""` | Comma-separated groups a user must belong to. Empty → no group requirement. |
| `ARTI_IDP_GROUPS_MAX_AGE` | `336h` | How long a login-captured IdP group snapshot stays valid for `idp:<name>` access grants. Each interactive login (oidc or proxy) refreshes the snapshot; grants stop resolving once it ages past this bound (fail closed), so **`idp:` grants require an interactive login at least this often**. `0` disables `idp:` resolution entirely. |
| `AUTH_ALLOWED_EMAILS` | `""` | Comma-separated email allowlist; applied on every auth path (OIDC, proxy, test-mode, device, OBO re-check). Each entry is either a **bare domain** (`example.com`, admitting everyone there) or a **full address** (`you@gmail.com`, admitting exactly that person) — mix freely. **Empty admits nobody** (fail closed; the server still starts, but no interactive login can succeed — `doctor` says so). Against a consumer IdP, always list addresses: a bare `gmail.com` admits every Google account on the internet. **Renamed from `AUTH_ALLOWED_DOMAINS`** when the list stopped being domain-only; the old name is refused at startup with a pointer to this one, rather than being ignored into an empty (admit-nobody) allowlist. |
| `AUTH_ACCEPTED_DOMAINS` | `""` | Comma-separated domains whose people may **request** an account at login instead of being refused (proxy auth mode only). A request posts to `ACCESS_REQUEST_SLACK_CHANNEL` and waits on Settings → Users, where an admin approves or declines it. Approving adds the person to Users; from then on that row admits them like an allowlist entry and they skip `AUTH_REQUIRED_GROUPS`. Any admin-added Users row works the same way. A login-recorded row also admits its holder but keeps the group gate; backfilled rows, and rows only a deactivation created, admit nobody. |
| `AUTH_CLOSED_DOMAINS` | `""` | Comma-separated allowlisted domains that take no new accounts. Each entry is `domain` or `domain=replacement`. At an interactive login, an email at a closed domain is admitted only if a Users row of any kind already exists for it; anyone else gets a page telling them to log in with their `replacement` email. Existing accounts are unaffected. |
| `ARTI_ADMIN_EMAILS` | `""` | Comma-separated; the lockout-proof `ADMIN` floor (re-asserted on boot). Gates hard-delete and cross-creator archive. Empty → no administrators until configured. |
| `ARTI_SERVICE_SECRET` | `""` | Optional service-to-service shared secret (sent as `X-Arti-Service-Secret`). Empty → s2s auth off. |
| `ARTI_SERVICE_EMAIL` | `service@arti.invalid` | The identity attributed to callers that authenticate with `ARTI_SERVICE_SECRET`. |
| `ARTI_LOGOUT_URL` | `""` | Where `/auth/logout` redirects after it clears the session, for example an SSO proxy's sign-out endpoint. Empty → `ARTI_BASE_URL`. |
| `JWT_SIGNING_KEY` | `dev-key-not-for-prod` | HS256 key for CLI-pair, test-mode, device, and MCP-OAuth tokens. **The server refuses to boot** (unless `ARTI_AUTH_DISABLED=true`) if this is empty, the in-repo dev default, or shorter than 32 bytes — provision a strong secret in prod. |
| `ARTI_TEST_MODE` | `false` | Enable `POST /auth/test` to mint HS256 tokens without Dex. **Dev only.** |
| `ARTI_AUTH_DISABLED` | `false` | Skip auth entirely; every request is attributed to `ARTI_LOCAL_EMAIL`. **Never enable in prod.** |
| `ARTI_LOCAL_EMAIL` | `local@example.com` | Identity used when auth is disabled. In this mode a request may override it with the `X-Arti-Local-Email` header. |

### Device authorization grant (RFC 8628)

Headless agents obtain a human-approved, upload-scoped token. See the
[device-flow endpoints](rest-api.md#device).

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_DEVICE_TOKEN_TTL` | `24h` | Access-token lifetime for device tokens. |
| `ARTI_DEVICE_TOKEN_MAX_TTL` | `720h` | Ceiling on how long a refreshable token family stays valid (30 days). |
| `ARTI_DEVICE_MAX_UPLOAD_BYTES` | `209715200` | Per-request POST body cap for upload-scoped tokens (200 MiB, matching the global limit). Also applies to [API-key](#api-keys) uploads. Lower it to hold a deployment's upload credentials below that. |
| `ARTI_DEVICE_CODE_RPM` | `10` | Per-IP rate limit (requests/min) on the public `POST /auth/device/code`. `0` disables. |
| `ARTI_OAUTH_REGISTER_RPM` | `10` | Per-IP rate limit (requests/min) on the public `POST /oauth/register` (MCP dynamic client registration). `0` disables. |

### API keys {#api-keys}

Self-serve, upload-scoped bearer keys minted at `POST /api/keys`. See the
[API-key endpoints](rest-api.md#api-keys) and the [Using the API](../guides/api.md#api-keys-self-serve)
guide. Upload enforcement (allowlist + body cap) is shared with the device flow
above.

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_API_KEY_MAX_TTL` | `8760h` | Ceiling on a minted key's lifetime (365 days). The request's `ttl_days` is clamped to `[1 day, this]`; default 90 days. |
| `ARTI_API_KEY_RPM` | `10` | Per-IP rate limit (requests/min) on the mint route `POST /api/keys`. `0` disables. |

## Storage (S3 / RustFS)

Real S3 in prod, RustFS in dev. An empty `S3_ENDPOINT` targets AWS.

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_DATABASE_URL` | *(required)* | Postgres connection string. |
| `ARTI_DATABASE_MAX_CONNS` | `20` | Server connection-pool size. A write holds its connection across the slug critical section, so this also bounds concurrent writers to one slug. `0` hands sizing back to pgx, which uses `max(4, NumCPU)` unless the DSN carries `pool_max_conns` — that ties the pool to the pod's CPU allocation. |
| `S3_BUCKET` | *(required)* | Blob bucket name. |
| `S3_ENDPOINT` | `""` | S3-compatible endpoint (scheme is stripped). Empty → AWS. |
| `S3_REGION` | `us-east-1` | |
| `S3_USE_SSL` | `true` | Use TLS to reach the endpoint. Set `false` only for a local plaintext store such as dev RustFS. |
| `AWS_ACCESS_KEY_ID` | `""` | Access key (RustFS: `admin` in dev). Empty → the AWS SDK's ambient credential chain (instance or pod role, shared credentials file). |
| `AWS_SECRET_ACCESS_KEY` | `""` | Secret key. |

## Access audit {#audit}

Every request except the `/healthz` probe writes one `audit` log line: the caller, credential, surface (web, API key, CLI, MCP, app, embed, share link), the documents it addressed or was checked against with an allowed/denied decision per document, any MCP tool calls, and the HTTP outcome. Share and file tokens are redacted from the path. With a bucket set, the same events are also written to S3 as gzipped JSON lines under `events/dt=YYYY-MM-DD/hour=HH/`.

| Variable | Default | Purpose |
|---|---|---|
| `ARTI_AUDIT_BUCKET` | — | S3 bucket for the audit archive. Unset → events go to the log only. |
| `ARTI_AUDIT_REGION` | `S3_REGION` | Region of the audit bucket. |
| `ARTI_AUDIT_ENDPOINT` | `S3_ENDPOINT` | S3 endpoint for the audit bucket. Always uses TLS and the AWS credential chain (environment, shared credentials file, then the pod role). |
| `ARTI_AUDIT_FLUSH_INTERVAL` | `1m` | How often buffered events are uploaded. A batch also uploads at 5,000 events, and pending events flush on shutdown. |

## Search (OpenSearch)

Optional. With `OPENSEARCH_ENDPOINT` empty, search uses the Postgres fallback.
See [OpenSearch](../operations/opensearch.md).

| Variable | Default | Meaning |
|---|---|---|
| `OPENSEARCH_ENDPOINT` | `""` | Full URL of the OpenSearch endpoint. Empty → OpenSearch off. |
| `OPENSEARCH_USERNAME` | `""` | Basic-auth username. |
| `OPENSEARCH_PASSWORD` | `""` | Basic-auth password. Environment-only. |
| `REINDEX_BATCH_SIZE` | `100` | Page size of `arti-server reindex`. |
| `OPENSEARCH_REGION` | `""` | AWS region. When it is set and `OPENSEARCH_USERNAME` is empty, requests are signed with AWS SigV4 from the ambient credential chain. |

## Apps & MCP

The governed proxy for APP artifacts and the upstream MCP servers they may reach. See the
[APP SDK](app-sdk.md#built-in-servers) for the app-side call, and
[Connect your own MCP servers](../guides/self-hosting.md#mcp-servers) for wiring a server
of your own.

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_APP_MCP_SERVERS` | `""` | JSON map `name → { resource_url, auth, scope }` of upstream MCP servers. Seeds the connector table (Settings → App Connectors) on the first start that finds it empty, and is ignored after that. Entries named like a built-in (`arti-self`, `llm`) are skipped. A bad value fails startup. |
| `ARTI_APP_MCP_ALLOWED_HOSTS` | hosts in `ARTI_APP_MCP_SERVERS` | Comma-separated hosts an admin may register a connector on. An entry is an exact hostname, or `.example.com` for any subdomain. With neither variable set, every connector write is refused. |
| `ARTI_APP_FRAME_ANCESTORS` | `'self'` | CSP `frame-ancestors` source list for served APP HTML **and for served artifact HTML bodies** — which origins may iframe an arti app, or the full-page viewer's nested content frame (`X-Frame-Options` is dropped for those responses so this list is authoritative; it is checked against every ancestor, so the inner frame needs it whenever the viewer itself is embedded). Non-HTML bodies keep `X-Frame-Options: SAMEORIGIN`. Kept in sync with `ARTI_CATALOG_FRAME_ANCESTORS` (the build-time catalog-viewer default). |
| `ARTI_APP_CALL_TIMEOUT_MAX` | `90s` | Cap on the per-call `timeout_ms` an APP may pass to `window.arti.callTool` (default when unset: 60s). Keep it under the edge's read timeout — arti's public ingress reads for 95s and Cloudflare for 100s — so a slow upstream yields arti's structured 503 `upstream_timeout`, not an edge error page. |
| `ARTI_APP_CALL_MAX_INFLIGHT` | `16` | Upstream tool calls one arti-server process relays at once; each may buffer up to 16 MiB twice while parsed. Beyond it the proxy answers 503 `proxy_busy` with `Retry-After: 1`. `0` removes the bound. |

## OBO broker

arti as an OAuth client for the user→arti→upstream on-behalf-of leg.

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_OBO_CALLBACK_BASE` | `""` | Externally-reachable base URL for `…/oauth/obo/callback`. Empty → falls back to `ARTI_BASE_URL` (correct in every deployed env + dev). |
| `ARTI_OBO_ENC_KEY` | `""` | Master key for the OBO broker's envelope encryption (state token + at-rest token/secret columns). Empty → derived from `JWT_SIGNING_KEY`. Provision a dedicated high-entropy value in prod. |

## LLM (built-in completion) {#llm-built-in-completion}

The in-process `llm.complete` tool and the upload modal's metadata auto-fill. Empty
`ANTHROPIC_API_KEY` → the `llm` server returns `501`. Budget caps of `0` mean no cap; the
budget gate fails **closed** if the ledger is unreadable. See
[llm.complete](app-sdk.md#llmcomplete).

| Variable | Default | Meaning |
|---|---|---|
| `ANTHROPIC_API_KEY` | `""` | Service key for the Anthropic Messages API. Empty → completion disabled. |
| `ARTI_LLM_DEFAULT_MODEL` | `claude-sonnet-4-6` | Default model (aliases `opus`/`sonnet`/`haiku` accepted). |
| `ARTI_LLM_ALLOWED_MODELS` | `claude-opus-4-8,claude-sonnet-4-6,claude-haiku-4-5` | Comma-separated allowlist of callable models. |
| `ARTI_LLM_RPM_PER_VIEWER` | `30` | Requests-per-minute cap per viewer. |
| `ARTI_LLM_TPH_PER_VIEWER` | `300000` | Tokens-per-hour cap per viewer. |
| `ARTI_LLM_TPH_PER_APP` | `1000000` | Tokens-per-hour cap per app. |
| `ARTI_LLM_TPD_PER_ORG` | `0` | Tokens-per-day cap per org (0 = no cap). |
| `ARTI_LLM_USD_PER_VIEWER_DAY` | `0` | Spend cap per viewer over a rolling 24h, in whole US dollars, priced from the ledger's `cost_micros` (0 = no cap). |

## Dictation (comment voice input) {#dictation}

The mic in the comment box posts each clip to `POST /api/dictate`, which forwards it to
OpenAI's transcription API. Empty `OPENAI_API_KEY` → the endpoint returns `501` and no mic
renders. A recording stops itself at 5 minutes (`MAX_SECONDS` in `web/lib/dictation.ts`).

| Variable | Default | Meaning |
|---|---|---|
| `OPENAI_API_KEY` | `""` | Service key for OpenAI transcription. Empty → dictation disabled. |
| `ARTI_DICTATION_LANGUAGE` | `""` | ISO-639-1 code sent with every clip (e.g. `en`). Empty → the model detects the language per clip. |
| `ARTI_DICTATION_RPM_PER_VIEWER` | `20` | Clips per minute per viewer (0 = no cap). |

## Embed surfaces

Serving arti artifacts into external cross-site iframes, authenticated by per-surface
shared secrets. Empty disables the `/embed/*` routes. See
[front embed](../architecture/front-embed.md).

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_EMBED_SURFACES` | `""` | JSON map `name → surface` (`{ secret, origin, identity, email, slug_allow, shell, shell_slug, host_key }`). `origin` is a string or a list of ancestor origins. `identity` is `"service"` (default; `email` required), `"user"` (tool calls run as the real viewer via a consent handshake; `email` must be omitted) or `"viewer"` (the document render itself is gated on the real viewer's ACL; `email` must be omitted, `shell` is rejected, and `secret` is optional because the URL is not a credential). `host_key` (user mode only, ≥32 bytes, never client-visible) lets the embedding host's server mint a viewer's app token with `POST /embed/{surface}/host-token` and no consent click; the host vouches for the email. A malformed surface fails startup. See [Embed surfaces](../architecture/front-embed.md). |

## Share links, MAP artifacts, and comments

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_SHARE_ENABLED` | `false` | Turn on external timed share links (`/share/…`), which let a person with no arti account read one document. Off → the routes are not mounted. |
| `ARTI_SHARE_MAX_TTL` | `720h` | Longest lifetime a share link may be minted with (30 days). |
| `ARTI_SHARE_OPEN_RPM` | `120` | Per-IP rate limit (requests/min) on opening share links. `0` disables. |
| `ARTI_SHARE_MINT_RPM` | `30` | Per-IP rate limit (requests/min) on the share-link mint routes. `0` disables. |
| `ARTI_MAP_ARTIFACTS` | `false` | Turn on the MAP artifact type (a keyed key/value store per slug). Off → the map routes refuse; stored entries are kept. |
| `ARTI_HTML_EDIT_ENABLED` | `false` | Turn on in-place text editing of HTML artifacts in the viewer (`?edit=1` and `POST /api/artifacts/{id}/html-text-edits`). Off → the edit route 404s and `?edit=1` serves the normal page. |
| `ARTI_COMMENTS_GLOBAL_RPM` | `30` | Comment writes per minute for one caller, across all artifacts. Keyed by principal, not IP. `0` disables. |
| `ARTI_COMMENTS_ARTIFACT_RPM` | `10` | Comment writes per minute for one caller on one artifact. `0` disables. |

## Notifications

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_SLACK_BOT_TOKEN` | `""` | Bot user OAuth token (`xoxb-…`) for the "Arti" Slack app; empty → no DMs at all. Requires bot scopes `users:read.email`, `chat:write`, `im:write`. The token makes notifications **possible**; each person then chooses what they receive in Settings → Notifications (comment mentions default on, credential notifications default off), under one admin switch that can stop everything. |
| `ACCESS_REQUEST_SLACK_CHANNEL` | `""` | Channel ID that new access requests post to; empty → requests are recorded but not announced. The bot needs `chat:write` and must be in the channel (or hold `chat:write.public`). |
| `ACCESS_REQUEST_SLACK_MENTION` | `""` | Slack user ID tagged in each access-request post. |

## Web frontend (Next.js)

Read by the Next.js app, not `arti-server`.

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_API_URL` | `http://localhost:8095` | Server-only base URL the FE proxies/SSR-fetches to (the Go binary). **Runtime**, not build-time: `web/middleware.ts` resolves it per request via `web/lib/proxy-target.ts`. It used to be a `next.config.ts` rewrite, which froze it at `next build` and pinned every image to the local-dev default — see [#222](https://github.com/angellist/arti-oss/pull/225). Also read by `web/lib/arti.ts` for SSR fetches. In-cluster the value is the **bare Service name** (`http://arti-server`), which resolves through the pod's own DNS search path and so always means "the arti-server in my namespace" — a fully-qualified `.arti.svc.cluster.local` would point a preview or rig namespace at the shared deployment. |
| `ARTI_CATALOG_FRAME_ANCESTORS` | `'self'` | CSP `frame-ancestors` for catalog/viewer pages — which origins may iframe the viewer (e.g. an internal tool's side panel embedding `/s/<slug>?v=full`). **Build-time only**: Next bakes `headers()` into the build, so this is read at `next build`, not on the running pod — set it as a build arg to override; the baked fallback lives in `web/tenant-defaults.ts`. Kept in sync with `ARTI_APP_FRAME_ANCESTORS` (the runtime arti-server knob). `web/next.config.ts`. |
| `NEXT_PUBLIC_ARTI_AUTH_DISABLED` | unset | When `true`, the FE skips the login redirect (pairs with `ARTI_AUTH_DISABLED` for local UI testing). `web/middleware.ts`. |

## Migration tool

`arti-server migrate` reads only:

| Variable | Default | Meaning |
|---|---|---|
| `ARTI_DATABASE_URL` | *(required)* | Postgres connection string. |

`arti-server reindex` needs `ARTI_DATABASE_URL`, `S3_BUCKET`, and
`OPENSEARCH_ENDPOINT`, and refuses to start if any is missing.

## See also

- [REST API](rest-api.md) and [MCP tools](mcp-tools.md) — what these settings gate.
- [Deploying](../operations/deploying.md) and [Connections](../operations/connections.md).
