-- +goose Up
-- 1. Revoked tokens table
CREATE TABLE IF NOT EXISTS revoked_tokens (
    token_sig VARCHAR(255) PRIMARY KEY,
    user_id UUID,
    revoked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_revoked_tokens_user_id ON revoked_tokens(user_id);

-- 2. User adult confirmed timestamp
ALTER TABLE tbl_user ADD COLUMN IF NOT EXISTS adult_confirmed_at TIMESTAMPTZ;

-- 3. Adult flag in bookmarks and watch history/progress
ALTER TABLE anime_bookmarks ADD COLUMN IF NOT EXISTS is_adult BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE anime_watch_history ADD COLUMN IF NOT EXISTS is_adult BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE anime_watch_progress ADD COLUMN IF NOT EXISTS is_adult BOOLEAN NOT NULL DEFAULT false;
