-- +goose Up
CREATE TABLE IF NOT EXISTS moviegat_streams (
    movie_id        VARCHAR(16) PRIMARY KEY,
    stream_url      TEXT        NOT NULL,
    quality         VARCHAR(16) NOT NULL DEFAULT '1080p',
    quality_streams JSONB       NOT NULL DEFAULT '{}'::jsonb,
    subtitles       JSONB       NOT NULL DEFAULT '[]'::jsonb,
    referer         TEXT        NOT NULL DEFAULT '',
    expires_at      TIMESTAMPTZ NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_moviegat_streams_updated_at ON moviegat_streams (updated_at DESC);

-- +goose Down
DROP TABLE IF EXISTS moviegat_streams;
