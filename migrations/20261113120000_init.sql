-- Baseline migration: proves the goose pipeline (apply + revert) before any
-- feature adds schema. Feature migrations follow with later timestamps.

-- +goose Up
SELECT 'payflow baseline';

-- +goose Down
SELECT 'payflow baseline';
