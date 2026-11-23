-- Pre-provisioned merchants (NOT a migration; feature ADR-0010). Applied by
-- the compose `seed` job and by internal/testutil. Synthetic merchants only;
-- ids are fixed UUIDv7 constants the tests reference. Idempotent.

INSERT INTO merchants (id, name) VALUES
    ('01900000-0000-7000-8000-00000000000a', 'Test Merchant A'),
    ('01900000-0000-7000-8000-00000000000b', 'Test Merchant B')
ON CONFLICT (id) DO NOTHING;
