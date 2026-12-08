-- walking-payment-path migration 02: create_payments (promoted from docs/features/walking-payment-path/migrations/02_create_payments.up.sql).
-- CHECKs mirror internal/payment validation (SAD §8 Validation, ADR-0009); the
-- "first final wins" transition rule is the repository's conditional UPDATE (ADR-0005),
-- not a constraint.

-- +goose Up
CREATE TABLE IF NOT EXISTS payments (
    id                 uuid        NOT NULL,
    merchant_id        uuid        NOT NULL,
    amount             bigint      NOT NULL,
    currency           text        NOT NULL,
    order_id           text        NOT NULL,
    status             text        NOT NULL,
    provider_reference text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT payments_pkey PRIMARY KEY (id),
    CONSTRAINT payments_merchant_id_fkey FOREIGN KEY (merchant_id) REFERENCES merchants (id),
    -- AC-02: whole minor units, 1 … 99 999 999 999.
    CONSTRAINT payments_amount_check CHECK (amount BETWEEN 1 AND 99999999999),
    -- AC-03: exactly UAH, USD or EUR, upper case.
    CONSTRAINT payments_currency_check CHECK (currency IN ('UAH', 'USD', 'EUR')),
    -- AC-04: 1 … 64 code points (char_length = utf8.RuneCountInString), not only whitespace.
    CONSTRAINT payments_order_id_check CHECK (
        char_length(order_id) BETWEEN 1 AND 64
        AND order_id ~ '[^[:space:]]'
    ),
    -- The five payment statuses (spec §2, CONTEXT.md); only step 7 produces 'unknown'.
    CONSTRAINT payments_status_check CHECK (
        status IN ('processing', 'succeeded', 'declined', 'failed', 'unknown')
    ),
    -- Set once by the "set if empty" update (AC-10, AC-14); never an empty string.
    CONSTRAINT payments_provider_reference_check CHECK (
        provider_reference IS NULL OR provider_reference <> ''
    )
);

-- FK index on payments.merchant_id (see data-model.md §Indexes).
CREATE INDEX IF NOT EXISTS payments_merchant_id_idx ON payments (merchant_id);

-- +goose Down
DROP INDEX IF EXISTS payments_merchant_id_idx;
DROP TABLE IF EXISTS payments;
