SET LOCAL lock_timeout = '5s';

INSERT INTO {{SCHEMA}}.rbac_permission_catalog (id, public_id, name, description, scope_kind, resource, action, created_at)
VALUES (3, 'perm_' || replace(gen_random_uuid()::text, '-', ''), 'admin.feature_flags.manage', 'Manage feature flags', 'platform', 'admin', 'flags', now())
ON CONFLICT DO NOTHING;
INSERT INTO {{SCHEMA}}.rbac_role_grants (role_id, permission_id, granted_at)
SELECT id, 3, now() FROM {{SCHEMA}}.rbac_role_definitions WHERE id IN (5, 8)
ON CONFLICT DO NOTHING;
