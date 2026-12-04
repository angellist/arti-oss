-- 0047_api_keys_never_expire.sql
-- A NULL expires_at is a key that never expires. Only an admin can mint one.

-- +goose Up
ALTER TABLE api_keys ALTER COLUMN expires_at DROP NOT NULL;

-- +goose Down
UPDATE api_keys SET expires_at = now() WHERE expires_at IS NULL;
ALTER TABLE api_keys ALTER COLUMN expires_at SET NOT NULL;
