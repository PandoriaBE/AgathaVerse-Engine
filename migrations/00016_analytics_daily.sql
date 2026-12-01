-- +goose Up
CREATE TABLE IF NOT EXISTS analytics_daily_metrics (
    day DATE NOT NULL,
    metric VARCHAR(40) NOT NULL,
    dim1 VARCHAR(120) NOT NULL DEFAULT '',
    dim2 VARCHAR(120) NOT NULL DEFAULT '',
    dim3 VARCHAR(160) NOT NULL DEFAULT '',
    count BIGINT NOT NULL DEFAULT 0,
    sum_ms BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (day, metric, dim1, dim2, dim3)
);

CREATE INDEX IF NOT EXISTS idx_analytics_daily_metric_day
    ON analytics_daily_metrics (metric, day DESC);

-- +goose Down
DROP TABLE IF EXISTS analytics_daily_metrics;
