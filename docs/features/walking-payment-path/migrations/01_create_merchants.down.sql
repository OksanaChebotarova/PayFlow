-- walking-payment-path — STAGED migration 01 (down). Reverts 01_create_merchants.up.sql.

-- +goose Down
DROP TABLE IF EXISTS merchants;
