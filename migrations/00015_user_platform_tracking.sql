-- +goose Up
ALTER TABLE tbl_user ADD COLUMN IF NOT EXISTS last_platform VARCHAR(16) NOT NULL DEFAULT 'unknown';
ALTER TABLE tbl_user ADD COLUMN IF NOT EXISTS last_seen_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE tbl_user DROP COLUMN IF EXISTS last_seen_at;
ALTER TABLE tbl_user DROP COLUMN IF EXISTS last_platform;
