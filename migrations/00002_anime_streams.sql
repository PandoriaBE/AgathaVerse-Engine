-- +goose Up
CREATE TABLE anime_streams (
    id UUID PRIMARY KEY,
    anime_id VARCHAR(10) NOT NULL,
    episode INTEGER NOT NULL CHECK (episode > 0),
    stream_url TEXT NOT NULL,
    quality VARCHAR(20) NOT NULL DEFAULT 'auto',
    subtitles JSONB DEFAULT '[]'::jsonb,
    referer TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(anime_id, episode)
);
CREATE INDEX anime_streams_lookup ON anime_streams(anime_id, episode);

-- +goose Down
DROP TABLE anime_streams;
