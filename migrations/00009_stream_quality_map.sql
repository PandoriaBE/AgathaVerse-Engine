-- +goose Up
ALTER TABLE anime_streams
  ADD COLUMN IF NOT EXISTS quality_streams JSONB;

-- +goose Down
ALTER TABLE anime_streams
  DROP COLUMN IF EXISTS quality_streams;
