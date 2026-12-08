-- walking-payment-path migration 01: create_merchants (promoted from docs/features/walking-payment-path/migrations/01_create_merchants.up.sql).
-- Rows are NOT inserted here: pre-provisioned merchants come from the seed fixture (feature ADR-0010).

-- +goose Up
CREATE TABLE IF NOT EXISTS merchants (
    id         uuid        NOT NULL,
    name       text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT merchants_pkey PRIMARY KEY (id),
    CONSTRAINT merchants_name_check CHECK (btrim(name) <> '')
);

-- +goose Down
DROP TABLE IF EXISTS merchants;
