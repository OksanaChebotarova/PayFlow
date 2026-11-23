-- walking-payment-path — STAGED migration 03 (down). Reverts 03_create_jobs.up.sql.

-- +goose Down
DROP INDEX IF EXISTS jobs_due_idx;
DROP TABLE IF EXISTS jobs;
