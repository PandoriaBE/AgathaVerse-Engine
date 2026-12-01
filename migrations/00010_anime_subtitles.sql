-- +goose Up
CREATE TABLE IF NOT EXISTS anime_subtitles (
    anime_id   VARCHAR(16) NOT NULL,
    episode    INTEGER     NOT NULL,
    lang       VARCHAR(8)  NOT NULL,
    source     VARCHAR(32) NOT NULL DEFAULT 'stream',
    content    TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (anime_id, episode, lang)
);

CREATE INDEX IF NOT EXISTS idx_anime_subtitles_lookup ON anime_subtitles (anime_id, episode);

-- +goose Down
DROP TABLE IF EXISTS anime_subtitles;

