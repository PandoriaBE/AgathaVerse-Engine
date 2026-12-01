-- +goose Up
CREATE TABLE IF NOT EXISTS novel_chapters (
    id UUID PRIMARY KEY,
    novel_id VARCHAR(10) NOT NULL,
    chapter_number INTEGER NOT NULL CHECK (chapter_number > 0),
    language VARCHAR(10) NOT NULL DEFAULT 'id',
    title TEXT NOT NULL DEFAULT '',
    paragraphs JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(novel_id, chapter_number, language)
);
CREATE INDEX IF NOT EXISTS novel_chapters_lookup ON novel_chapters(novel_id, chapter_number, language);

-- +goose Down
DROP TABLE IF EXISTS novel_chapters;
