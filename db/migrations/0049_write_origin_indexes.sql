-- "Everything this harness wrote", "everything that session wrote",
-- "everything that agent wrote": the three origin questions worth an index.
-- Partial on write_origin IS NOT NULL, so rows that declared nothing stay out.
-- +goose NO TRANSACTION

-- +goose Up
-- An interrupted concurrent build leaves an invalid index behind; drop it so a
-- retry rebuilds instead of failing on the existing name.
DROP INDEX CONCURRENTLY IF EXISTS ix_artifacts_origin_harness;
CREATE INDEX CONCURRENTLY ix_artifacts_origin_harness ON artifacts ((write_origin ->> 'harness'))
    WHERE write_origin IS NOT NULL AND deleted_at IS NULL;
DROP INDEX CONCURRENTLY IF EXISTS ix_artifacts_origin_session;
CREATE INDEX CONCURRENTLY ix_artifacts_origin_session ON artifacts ((write_origin ->> 'session'))
    WHERE write_origin IS NOT NULL AND deleted_at IS NULL;
DROP INDEX CONCURRENTLY IF EXISTS ix_artifacts_origin_agent;
CREATE INDEX CONCURRENTLY ix_artifacts_origin_agent ON artifacts ((write_origin ->> 'agent'))
    WHERE write_origin IS NOT NULL AND deleted_at IS NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS ix_artifacts_origin_agent;
DROP INDEX CONCURRENTLY IF EXISTS ix_artifacts_origin_session;
DROP INDEX CONCURRENTLY IF EXISTS ix_artifacts_origin_harness;
