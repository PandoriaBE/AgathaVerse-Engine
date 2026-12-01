-- +goose Up
CREATE TABLE IF NOT EXISTS tbl_user (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username VARCHAR(30) NOT NULL UNIQUE,
    email VARCHAR(255) NOT NULL UNIQUE,
    password VARCHAR(255) NOT NULL,
    language VARCHAR(10) NOT NULL DEFAULT 'id',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_tbl_user_username ON tbl_user(LOWER(username));
CREATE INDEX IF NOT EXISTS idx_tbl_user_email ON tbl_user(LOWER(email));

-- +goose Down
DROP TABLE IF EXISTS tbl_user;
