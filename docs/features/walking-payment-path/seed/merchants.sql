-- walking-payment-path — STAGED seed fixture (NOT a migration; feature ADR-0010).
-- Proposed home at implement time: internal/seed/merchants.sql, embedded by
-- internal/seed (seed.FS) and applied by the compose `seed` job and internal/testutil.
-- Synthetic merchants only; ids are fixed UUIDv7 constants the tests reference.

INSERT INTO merchants (id, name) VALUES
    ('01900000-0000-7000-8000-00000000000a', 'Test Merchant A'),
    ('01900000-0000-7000-8000-00000000000b', 'Test Merchant B')
ON CONFLICT (id) DO NOTHING;
