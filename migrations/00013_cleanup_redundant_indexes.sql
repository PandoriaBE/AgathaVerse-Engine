-- +goose Up
-- Drop indexes that duplicate or are strict prefixes of PRIMARY KEY constraints.
DROP INDEX IF EXISTS idx_anime_subtitles_lookup;
DROP INDEX IF EXISTS idx_moviegat_series_streams_lookup;

-- +goose Down
CREATE INDEX IF NOT EXISTS idx_anime_subtitles_lookup ON anime_subtitles (anime_id, episode);
CREATE INDEX IF NOT EXISTS idx_moviegat_series_streams_lookup ON moviegat_series_streams (series_id, season, episode);
