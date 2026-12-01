-- +goose Up
ALTER TABLE tbl_user ADD COLUMN IF NOT EXISTS tokens_valid_after TIMESTAMPTZ;

-- Add missing sorting index for user bookmarks and expiry indexes for auth token cleanup.
CREATE INDEX IF NOT EXISTS idx_bookmarks_user_recent ON anime_bookmarks(user_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_revoked_tokens_expires ON revoked_tokens(expires_at);
CREATE INDEX IF NOT EXISTS idx_password_reset_expires ON password_reset_tokens(expires_at);

-- Drop redundant indexes that duplicate UNIQUE constraints.
DROP INDEX IF EXISTS anime_streams_lookup;
DROP INDEX IF EXISTS novel_chapters_lookup;
DROP INDEX IF EXISTS idx_password_reset_token;

-- Upgrade case-insensitive username/email indexes to UNIQUE to prevent concurrent registration races.
DROP INDEX IF EXISTS idx_tbl_user_username;
DROP INDEX IF EXISTS idx_tbl_user_email;
CREATE UNIQUE INDEX IF NOT EXISTS idx_tbl_user_username_lower_unique ON tbl_user(LOWER(username));
CREATE UNIQUE INDEX IF NOT EXISTS idx_tbl_user_email_lower_unique ON tbl_user(LOWER(email));

-- +goose Down
DROP INDEX IF EXISTS idx_tbl_user_username_lower_unique;
DROP INDEX IF EXISTS idx_tbl_user_email_lower_unique;
CREATE INDEX IF NOT EXISTS idx_tbl_user_username ON tbl_user(LOWER(username));
CREATE INDEX IF NOT EXISTS idx_tbl_user_email ON tbl_user(LOWER(email));
CREATE INDEX IF NOT EXISTS anime_streams_lookup ON anime_streams(anime_id, episode);
CREATE INDEX IF NOT EXISTS novel_chapters_lookup ON novel_chapters(novel_id, language, chapter_number);
CREATE INDEX IF NOT EXISTS idx_password_reset_token ON password_reset_tokens(token);
DROP INDEX IF EXISTS idx_password_reset_expires;
DROP INDEX IF EXISTS idx_revoked_tokens_expires;
DROP INDEX IF EXISTS idx_bookmarks_user_recent;
