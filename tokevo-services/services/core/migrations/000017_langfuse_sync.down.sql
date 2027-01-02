SET LOCAL lock_timeout = '5s';

DROP TABLE IF EXISTS {{SCHEMA}}.langfuse_sync_records;
DROP TABLE IF EXISTS {{SCHEMA}}.org_langfuse_syncs;
