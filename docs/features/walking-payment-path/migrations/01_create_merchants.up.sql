-- walking-payment-path — STAGED migration 01 (up). Promoted by `implement` into
-- migrations/<goose timestamp>_create_merchants.sql together with 01_create_merchants.down.sql.
-- Rows are NOT inserted here: pre-provisioned merchants come from the seed fixture (feature ADR-0010).

-- +goose Up
CREATE TABLE IF NOT EXISTS merchants (
    id         uuid        NOT NULL,
    name       text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT merchants_pkey PRIMARY KEY (id),
    CONSTRAINT merchants_name_check CHECK (btrim(name) <> '')
);
