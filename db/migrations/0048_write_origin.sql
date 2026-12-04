-- 0048_write_origin.sql
-- Records WHAT DROVE each write: the harness, the agent, the session, the
-- turn. `creator` answers WHO the write authenticated as and `written_via`
-- (0026) answers WHICH credential carried it, but neither can answer "which
-- run of which agent produced this document" — one agent identity, one API
-- key, and thousands of sessions all collapse onto the same two values. When
-- a document turns out to be wrong, the question is always which run wrote
-- it, and today that trail ends at the credential.
--
-- The column is CLIENT-DECLARED and unverified by construction: the server
-- cannot check that a caller's session id is real. It is a debugging and
-- audit-trail aid, never an input to an access decision. Anything that must
-- be trustworthy belongs in `creator` / `written_via`, which the server
-- derives from the verified token.
--
-- JSONB rather than columns: the useful keys differ per harness and will keep
-- changing, and provenance is read per-document far more often than it is
-- aggregated. The three keys worth querying across the whole catalog
-- (harness, session, agent) get expression indexes in 0049; everything else is
-- payload. See internal/writeorigin for the canonical key set and the caps
-- that keep a caller from parking arbitrary data here.

-- +goose Up
ALTER TABLE artifacts ADD COLUMN write_origin JSONB;

-- +goose Down
ALTER TABLE artifacts DROP COLUMN IF EXISTS write_origin;
