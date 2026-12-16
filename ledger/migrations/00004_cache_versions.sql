-- +goose Up
ALTER TABLE users
    ADD COLUMN report_version BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN budget_version BIGINT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE users DROP COLUMN report_version, DROP COLUMN budget_version;
