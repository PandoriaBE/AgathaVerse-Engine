-- +goose Up
CREATE TABLE IF NOT EXISTS moviegat_series_streams (
    series_id       VARCHAR(16) NOT NULL,
    season          INTEGER     NOT NULL DEFAULT 1,
    episode         INTEGER     NOT NULL DEFAULT 1,
    stream_url      TEXT        NOT NULL,
    quality         VARCHAR(16) NOT NULL DEFAULT '1080p',
    quality_streams JSONB       NOT NULL DEFAULT '{}'::jsonb,
    subtitles       JSONB       NOT NULL DEFAULT '[]'::jsonb,
    referer         TEXT        NOT NULL DEFAULT '',
    expires_at      TIMESTAMPTZ NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (series_id, season, episode)
);

CREATE INDEX IF NOT EXISTS idx_moviegat_series_streams_lookup ON moviegat_series_streams (series_id, season, episode);

-- +goose Down
DROP TABLE IF EXISTS moviegat_series_streams;
