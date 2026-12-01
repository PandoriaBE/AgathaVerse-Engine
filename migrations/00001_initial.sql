-- +goose Up
CREATE TABLE users (
 id UUID PRIMARY KEY,
 display_name VARCHAR(100) NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE anime_watch_history (
 id UUID PRIMARY KEY,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 anime_id VARCHAR(10) NOT NULL CHECK (anime_id ~ '^[1-9][0-9]{0,9}$'),
 episode INTEGER NOT NULL CHECK (episode BETWEEN 1 AND 100000),
 position_seconds INTEGER NOT NULL CHECK (position_seconds >= 0),
 duration_seconds INTEGER NOT NULL CHECK (duration_seconds BETWEEN 1 AND 86400 AND position_seconds <= duration_seconds),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 UNIQUE(user_id, anime_id)
);
CREATE INDEX history_user_recent ON anime_watch_history(user_id, updated_at DESC, id DESC);
CREATE TABLE anime_watch_progress (
 id UUID PRIMARY KEY,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 anime_id VARCHAR(10) NOT NULL,
 episode INTEGER NOT NULL CHECK (episode BETWEEN 1 AND 100000),
 position_seconds INTEGER NOT NULL CHECK (position_seconds >= 0),
 duration_seconds INTEGER NOT NULL CHECK (duration_seconds BETWEEN 1 AND 86400 AND position_seconds <= duration_seconds),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 UNIQUE(user_id,anime_id,episode)
);
CREATE TABLE anime_bookmarks (
 id UUID PRIMARY KEY,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 anime_id VARCHAR(10) NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 UNIQUE(user_id,anime_id)
);
CREATE TABLE anime_provider_mappings (
 id UUID PRIMARY KEY,
 anime_id VARCHAR(10) NOT NULL,
 provider VARCHAR(50) NOT NULL,
 provider_anime_id VARCHAR(200) NOT NULL,
 verified_by UUID REFERENCES users(id),
 verified_at TIMESTAMPTZ NOT NULL,
 UNIQUE(anime_id,provider),
 UNIQUE(provider,provider_anime_id)
);
CREATE TABLE download_jobs (
 id UUID PRIMARY KEY,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 anime_id VARCHAR(10) NOT NULL,
 episode INTEGER NOT NULL CHECK (episode > 0),
 status VARCHAR(20) NOT NULL CHECK (status IN ('queued','running','completed','failed','cancelled')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX download_user_recent ON download_jobs(user_id,created_at DESC);
-- +goose Down
DROP TABLE download_jobs;
DROP TABLE anime_provider_mappings;
DROP TABLE anime_bookmarks;
DROP TABLE anime_watch_progress;
DROP TABLE anime_watch_history;
DROP TABLE users;
