-- Version allocation includes archived rows, so it cannot use the live-only
-- unique index on (named_slug, version).
-- +goose NO TRANSACTION

-- +goose Up
-- An interrupted concurrent build leaves an invalid index behind; drop it so a
-- retry rebuilds instead of failing on the existing name. Safe because migrate
-- runs one migrator at a time.
DROP INDEX CONCURRENTLY IF EXISTS ix_artifacts_slug_ver_all;
CREATE INDEX CONCURRENTLY ix_artifacts_slug_ver_all
    ON artifacts (named_slug, version);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS ix_artifacts_slug_ver_all;
