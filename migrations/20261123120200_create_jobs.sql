-- walking-payment-path migration 03: create_jobs (promoted from docs/features/walking-payment-path/migrations/03_create_jobs.up.sql).
-- A charge request is a job of kind 'charge' (feature ADR-0003). One per kind and
-- payment is a constraint. Claimed by short polling with FOR UPDATE SKIP LOCKED (ADR-0004).

-- +goose Up
CREATE TABLE IF NOT EXISTS jobs (
    id              uuid        NOT NULL,
    kind            text        NOT NULL,
    payment_id      uuid        NOT NULL,
    status          text        NOT NULL,
    attempts        integer     NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT jobs_pkey PRIMARY KEY (id),
    CONSTRAINT jobs_payment_id_fkey FOREIGN KEY (payment_id) REFERENCES payments (id),
    -- ADR-0003 "UNIQUE (kind, payment_id)"; payment_id leads so the same index also
    -- serves the FK. Uniqueness is identical in either column order.
    CONSTRAINT jobs_payment_id_kind_key UNIQUE (payment_id, kind),
    -- Step 7 adds 'status_check'.
    CONSTRAINT jobs_kind_check CHECK (kind IN ('charge')),
    -- pending = due or waiting for a retry; delivered / skipped (AC-18) / refused are closed.
    CONSTRAINT jobs_status_check CHECK (
        status IN ('pending', 'delivered', 'skipped', 'refused')
    ),
    CONSTRAINT jobs_attempts_check CHECK (attempts >= 0)
);

-- The worker's claim: due pending jobs of a kind, oldest due first (ADR-0004).
CREATE INDEX IF NOT EXISTS jobs_due_idx
    ON jobs (kind, next_attempt_at)
    WHERE status = 'pending';

-- +goose Down
DROP INDEX IF EXISTS jobs_due_idx;
DROP TABLE IF EXISTS jobs;
