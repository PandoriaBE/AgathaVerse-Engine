-- +goose Up
CREATE TABLE IF NOT EXISTS novel_read_history (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    novel_id VARCHAR(10) NOT NULL CHECK (novel_id ~ '^[1-9][0-9]{0,9}$'),
    chapter_number INTEGER NOT NULL CHECK (chapter_number BETWEEN 1 AND 100000),
    progress DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (progress >= 0 AND progress <= 1),
    is_adult BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(user_id, novel_id)
);
CREATE INDEX IF NOT EXISTS idx_novel_history_user_recent ON novel_read_history(user_id, updated_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS novel_read_progress (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    novel_id VARCHAR(10) NOT NULL CHECK (novel_id ~ '^[1-9][0-9]{0,9}$'),
    chapter_number INTEGER NOT NULL CHECK (chapter_number BETWEEN 1 AND 100000),
    progress DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (progress >= 0 AND progress <= 1),
    is_adult BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(user_id, novel_id, chapter_number)
);
CREATE INDEX IF NOT EXISTS idx_novel_progress_user_novel ON novel_read_progress(user_id, novel_id, chapter_number ASC);

CREATE TABLE IF NOT EXISTS novel_bookmarks (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    novel_id VARCHAR(10) NOT NULL CHECK (novel_id ~ '^[1-9][0-9]{0,9}$'),
    is_adult BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(user_id, novel_id)
);
CREATE INDEX IF NOT EXISTS idx_novel_bookmarks_user_recent ON novel_bookmarks(user_id, created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS moviegat_watch_history (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    movie_id VARCHAR(10) NOT NULL CHECK (movie_id ~ '^[1-9][0-9]{0,9}$'),
    media_type VARCHAR(10) NOT NULL DEFAULT 'movie' CHECK (media_type IN ('movie', 'tv')),
    season INTEGER NOT NULL DEFAULT 0 CHECK (season BETWEEN 0 AND 1000),
    episode INTEGER NOT NULL DEFAULT 0 CHECK (episode BETWEEN 0 AND 100000),
    position_seconds INTEGER NOT NULL CHECK (position_seconds >= 0),
    duration_seconds INTEGER NOT NULL CHECK (duration_seconds BETWEEN 1 AND 86400 AND position_seconds <= duration_seconds),
    is_adult BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(user_id, movie_id)
);
CREATE INDEX IF NOT EXISTS idx_moviegat_history_user_recent ON moviegat_watch_history(user_id, updated_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS moviegat_watch_progress (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    movie_id VARCHAR(10) NOT NULL CHECK (movie_id ~ '^[1-9][0-9]{0,9}$'),
    media_type VARCHAR(10) NOT NULL DEFAULT 'movie' CHECK (media_type IN ('movie', 'tv')),
    season INTEGER NOT NULL DEFAULT 0 CHECK (season BETWEEN 0 AND 1000),
    episode INTEGER NOT NULL DEFAULT 0 CHECK (episode BETWEEN 0 AND 100000),
    position_seconds INTEGER NOT NULL CHECK (position_seconds >= 0),
    duration_seconds INTEGER NOT NULL CHECK (duration_seconds BETWEEN 1 AND 86400 AND position_seconds <= duration_seconds),
    is_adult BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(user_id, movie_id, season, episode)
);
CREATE INDEX IF NOT EXISTS idx_moviegat_progress_user_movie ON moviegat_watch_progress(user_id, movie_id, season ASC, episode ASC);

CREATE TABLE IF NOT EXISTS moviegat_bookmarks (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    movie_id VARCHAR(10) NOT NULL CHECK (movie_id ~ '^[1-9][0-9]{0,9}$'),
    media_type VARCHAR(10) NOT NULL DEFAULT 'movie' CHECK (media_type IN ('movie', 'tv')),
    is_adult BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(user_id, movie_id)
);
CREATE INDEX IF NOT EXISTS idx_moviegat_bookmarks_user_recent ON moviegat_bookmarks(user_id, created_at DESC, id DESC);

-- +goose Down
DROP TABLE IF EXISTS moviegat_bookmarks;
DROP TABLE IF EXISTS moviegat_watch_progress;
DROP TABLE IF EXISTS moviegat_watch_history;
DROP TABLE IF EXISTS novel_bookmarks;
DROP TABLE IF EXISTS novel_read_progress;
DROP TABLE IF EXISTS novel_read_history;
