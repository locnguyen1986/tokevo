SET LOCAL lock_timeout = '5s';

DELETE FROM {{SCHEMA}}.rbac_permission_catalog WHERE name = 'admin.feature_flags.manage';
