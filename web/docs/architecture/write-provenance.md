---
title: Write provenance
order: 8
summary: Every version can record what produced it — harness, agent, session, turn — declared by the writer in the X-Arti-Write-Origin header or a write_origin body field, stored as JSONB on the row, filterable by harness / session / agent. Declared and unverified by design, so it is never an input to an access decision.
---

# Write provenance

arti already records two things about every write, and both are derived by the
server from a verified token:

| Field | Question it answers |
|---|---|
| `creator` | **Who** did this write authenticate as? |
| `written_via` | **Which credential** carried it — `apikey:<id>`, `device:<family>`, `session`, … |

Neither answers the question people actually ask when a document turns out to
be wrong: **which run wrote it?** An agent fleet shares one service identity
and one API key across thousands of sessions, so `creator` and `written_via`
are constant across all of them and the trail stops at the credential.

`write_origin` (migration 0048) is the third field, and unlike the other two
it is **declared by the writer**:

| Field | Question it answers |
|---|---|
| `write_origin` | **What produced it** — harness, agent, session, turn, run, trigger, client |

## Declared, not observed

The server cannot verify that a session id names a real session, or that a
caller claiming `harness=sandbox` is sandbox. That constraint shapes everything
else:

- **It never affects access.** No authorization path reads `write_origin`.
  Authorization uses `creator` and the verified claims, which arti derives
  itself. Adding a check on a declared field would let a caller grant itself
  something by typing it.
- **It is displayed as a claim**, the way a `User-Agent` is a claim. An
  absent origin means *unknown* — a person in a browser, a pre-0048 row, or a
  client that declares nothing — never "a human did this".
- **It never fails a write.** Oversized, malformed or junk-laden declarations
  are trimmed to what is usable and flagged `truncated: true`. A document is
  worth more than its annotation.

Untrustworthy is not useless: the honest reading of a filter result is "rows
that *claim* this origin", which is exactly what a debugging trail needs, and
a caller that lies about its own provenance is already authenticated as
someone arti can name.

## The shape

```json
{
  "harness": "sandbox",
  "env": "dev",
  "agent": "coder",
  "session": "55efa0b5-99e6-4d96-8fec-2bafde81b338",
  "turn": "7",
  "run": "weekly-review",
  "trigger": "slack",
  "client": "arti-cli/1.4.2",
  "truncated": false
}
```

`harness`, `env` (`prod`, `staging`, or `dev`), `agent`, `session`, `turn`, `run`, `trigger`, and `client` are the closed schema. Unknown keys, including `extra` and `url`, are dropped and marked `truncated`.

Every value is a string, including `turn`: harnesses number turns differently
(integers, `3.1`, opaque ids) and provenance is read, not summed. A JSON
number is accepted and stored as its string form.

**Caps** (`internal/writeorigin`): 256 bytes per value, 2 KiB for the whole header. Over a cap the record is trimmed
and `truncated` is set by the server — a caller cannot set that field, so it
always means "arti did not keep everything you sent".

## Declaring it

Two transports, one merged result.

**1. The `X-Arti-Write-Origin` header** — comma-separated `key=value` pairs,
values percent-encoded when they contain `,`, `=` or non-ASCII. Encode spaces
as `%20`; a literal `+` remains a plus sign:

```http
POST /api/artifacts
X-Arti-Write-Origin: harness=sandbox, agent=coder, session=55efa0b5-…, turn=7
```

One header covers every write surface, because it rides the transport rather
than each payload schema: REST, MCP (which is a single `POST /mcp`), and the
CLI, which is a REST client. `writeorigin.Middleware` parses it once per
request, on writes only.

**2. A `write_origin` object** in the create/append body, or in `add_artifact`
/ `append_artifact` tool arguments:

```json
{ "named_slug": "weekly-report", "title": "…", "content_type": "text/markdown",
  "content": "…",
  "write_origin": { "harness": "claude-code", "session": "abc", "turn": 11 } }
```

**Precedence is per key, header wins.** The harness tool layer stamps the header; a model-written body cannot override it. Body keys fill gaps in the header.

### From the CLI

`arti` reads the declaration from the environment, so a harness that shells
out exports it once:

```bash
export ARTI_ORIGIN_HARNESS=sandbox
export ARTI_ORIGIN_AGENT=coder
export ARTI_ORIGIN_SESSION="$SESSION_ID"
arti add report.md --slug weekly-report        # stamped
```

`ARTI_ORIGIN_ENV`, `ARTI_ORIGIN_CLIENT`, `ARTI_ORIGIN_TURN`, `ARTI_ORIGIN_RUN` and `ARTI_ORIGIN_TRIGGER` work the same
way, and `ARTI_WRITE_ORIGIN` takes the raw header form for the same closed schema. `client=arti-cli/<version>` is sent by default; `ARTI_ORIGIN_CLIENT` may override it.

## Reading it back

`write_origin` is on the artifact DTO (omitted when nothing was declared), so
every REST, MCP and CLI read that returns metadata carries it.

The read-only `session_url` is derived from server configuration, never accepted from callers:

```yaml
write_origin:
  session_url_templates:
    sandbox: "https://sessions.example.com/{session}"
    sandbox/prod: "https://sessions.example.com/production/{session}"
```

The harness/env match takes precedence over harness alone. Templates must contain
`{session}`; the session is URL-path-escaped. No matching template means no URL.
The mapping is empty by default. Only HTTP(S) URLs are returned.

Three keys are indexed and filterable — the three questions worth asking
across the whole catalog:

```
GET /api/artifacts?session=55efa0b5-…      # everything that run wrote
GET /api/artifacts?harness=claude-*        # glob, like the other filters
GET /api/artifacts?agent=coder
GET /api/artifacts/search?q=session:55efa0b5-… incident
```

`harness:`, `session:` and `agent:` also work as search-box tokens alongside
`label:`, `creator:`, `scope:`, `type:` and `via:`, and as arguments to the
`list_artifacts` MCP tool. The rest of the record is payload: read it off the
document, do not expect to query it.

## Storage

One nullable `JSONB` column on `artifacts`, written per version (an append
stamps the run that appended, not the run that created v1), with three partial
expression indexes on `harness`, `session` and `agent`.

JSONB rather than columns because the useful keys differ per harness and will
keep changing, and because provenance is read per-document far more often than
it is aggregated. NULL rather than `{}` when nothing is declared, so "declared
nothing" and "written before this shipped" stay one state instead of two that
look different and mean the same.

## Deliberately not done

- **No verification, and no plan for it.** A signed declaration would need a
  per-session key arti issues, which is a much larger mechanism than the
  problem justifies. The honest framing — a claim, never authorization — is
  cheaper and does not degrade.
- **Comments and map entries are not stamped** (a map *version* is; individual
  entries are not). Same mechanism extends there when someone needs it.
- **No UI chip yet.** The viewer shows `written_via`; showing the declared
  origin next to it is the obvious follow-up.
