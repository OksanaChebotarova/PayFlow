-- walking-payment-path — STAGED migration 02 (down). Reverts 02_create_payments.up.sql.

-- +goose Down
DROP INDEX IF EXISTS payments_merchant_id_idx;
DROP TABLE IF EXISTS payments;
