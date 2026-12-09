-- +goose Up
CREATE TABLE users (
    id BIGSERIAL PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL
);
-- Existing rows have no known owner and stay private until assigned explicitly.
ALTER TABLE expenses ADD COLUMN user_id BIGINT REFERENCES users(id);
ALTER TABLE budgets ADD COLUMN user_id BIGINT REFERENCES users(id);
ALTER TABLE budgets DROP CONSTRAINT budgets_category_key;
ALTER TABLE budgets ADD UNIQUE (user_id, category);

-- +goose Down
-- The old schema cannot represent the same category for two different users.
ALTER TABLE budgets ADD UNIQUE (category);
ALTER TABLE budgets DROP COLUMN user_id;
ALTER TABLE expenses DROP COLUMN user_id;
DROP TABLE users;
