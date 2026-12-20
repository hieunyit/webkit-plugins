-- Test fixture only (not applied in production migrations).
-- Provides two isolated scopes for runner uniqueness and scope isolation tests.
INSERT INTO cronhub.runners (id, scope_id, name, env, last_seen_at)
VALUES
    ('11111111-1111-1111-1111-111111111101', 'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1', 'runner-alpha', 'staging', NULL),
    ('22222222-2222-2222-2222-222222222202', 'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb2', 'runner-alpha', 'staging', NULL);
