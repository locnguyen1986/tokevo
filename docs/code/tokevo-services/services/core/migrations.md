# tokevo-services/services/core/migrations

## 000001_baseline.down.sql

000001_baseline down: remove every object the baseline created.

The schema itself and schema_migrations are left in place: golang-migrate still has to record the new version in that table after this runs, and the schema may hold objects the application owns. Nothing here uses CASCADE beyond the dependent objects of the dropped tables themselves.

## 000001_baseline.up.sql

000001_baseline: the one-time squash of the former 000001..000158 chain.

A fresh install applies this file and nothing else. The resulting schema is functionally identical to what the 158 historical migrations produced, and it was generated and verified that way: a normalised schema-only pg_dump of a database built from this file is byte-identical to one built from the old chain, as are every pg_get_functiondef and the seeded row counts.

What it deliberately does NOT carry over:

- CREATE EXTENSION vector. pgvector was installed by 000001 for the removed pm_knowledge_\* / pm_memory_\* embedding columns; no remaining column, function or index uses it, so a plain Postgres image is enough.
- The seven archived_000083_\* / archived_000085_\* tables (conversation, document and response snapshots left by the removed chat surface). Nothing reads or writes them.
- The conditional runtime-role GRANT loops that 000095, 000096, 000108, 000109, 000143, 000145, 000146 and 000150 each ran for their own tables ("copy the explicit token_usage writers onto the new table"). They are no-ops on a fresh schema, where no role holds an explicit token_usage grant yet. A deployment that splits the migration role from the runtime role grants the runtime role its table privileges itself; a future migration that adds tables to such a deployment must carry that loop.
- Statically named monthly token_usage partitions. They are created below for the current and the next UTC month, exactly as 000071 did, so the online sweep (ensure_usage_partition) has a partition to extend from.

Roles and ownership: nothing here names a role. The usage-maintenance boundary is still installed by an operator through install_usage_maintenance_boundary(owner, runtime), as before.

Everything runs in the single transaction golang-migrate wraps a file in, so there is no CONCURRENTLY anywhere.

- `DO $$`: Keep the separate billing activation check intact on PostgreSQL servers that grant SET on this parameter. A host that refuses the attribute can start core with billing disabled, while the billing boundary check continues to fail closed.

Privileges the historical chain removed from PUBLIC

token_usage monthly partitions: the current and the next UTC month

token_usage CHECK constraints added NOT VALID after the partitions exist, so every partition inherits them NOT VALID too (existing rows are not scanned)

Seed data a fresh install needs

- `INSERT INTO {{SCHEMA}}.billing_attempt_transitions (from_state, to_state, rule) VALUES`: Allowed billing-attempt state transitions (the state machine's edge table).
- `INSERT INTO {{SCHEMA}}.team_kinds (id, key, label, description, sort_order) VALUES`: Platform team kinds (organization_id NULL).
- `INSERT INTO {{SCHEMA}}.providers (id, public_id, display_name, kind, category, active)`: tokevo-1-preview: Tokevo's own in-house model. The provider has no upstream to sync, so it is seeded inactive; the model row carries the admin-editable rate (micro-USD per 1K tokens: $0.25/1M prompt, $1.25/1M completion).

## 000002_capture_platform_backend.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration (R6).

## 000002_capture_platform_backend.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000002: which backend owns the platform capture objects (Tokevo Lite).

  Capture rows record the "platform" provider, not which backend received the object, and the platform store can be an S3 bucket (ARCHIVE_S3_\*) or, on a single-host Lite deployment, local disk (CAPTURE_LOCAL_STORAGE_PATH). This single row records which of the two the platform objects were written to: core claims it atomically at startup, before the platform store serves anything ('s3' when platform object references already exist, since the platform store was S3-only before Tokevo Lite; the configured backend on a fresh install), and refuses to start a platform store of the other kind, so a configuration change can never point existing records, sessions, exports and blocks at a store that never held them. Moving the objects is an operator step, documented in docs/reference/data-capture.md (Storage layout): stop every core instance and let it drain, keeping all of them stopped (the owner is checked when a store starts, so it does not fence a running core); make the final copy of every platform object to the new backend under the same keys; verify the copy; record the new owner with an upsert keyed by the singleton id (an upgraded database whose S3 owner was only inferred from existing platform rows has no row yet, so a plain UPDATE would change nothing), e.g.

  ```text
  INSERT INTO capture_platform_backend (id, backend) VALUES (1, 's3')
    ON CONFLICT (id) DO UPDATE SET backend = EXCLUDED.backend, recorded_at = now();
  ```

  verify it (SELECT backend FROM capture_platform_backend: one row, the new owner); change the configuration; and only then start core again.

  Locks (R6): the table is new and nothing references it; the bound only keeps a boot from waiting should anything hold a schema lock. Every statement is idempotent, so a failed boot simply reruns it.

## 000003_provider_upstream_headers.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration (R6).

## 000003_provider_upstream_headers.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000003: extra upstream request headers configured beside a credential.

  Some upstreams want more than the key on every request: Anthropic's anthropic-workspace-id, an OpenAI-Organization, a gateway's routing header. An administrator configures them on the credential's owner, and core sends them only with that owner's key (credentialsource.ApplyUpstreamHeaders):

  - providers.upstream_headers: a platform provider row's, sent with the provider's own key, never with a pooled or organization credential;
  - org_provider_credentials.upstream_headers: an organization's own key's (bring your own key), sent only with that key to its template endpoint.

  Each is a JSON object of canonical header name to value, or NULL for none. Names are validated by core (no auth, framing, hop-by-hop or X-Tokevo-\* header); values are configuration, not secrets, and are stored in plain text.

  Locks (R6): both tables are non-empty in production. ADD COLUMN with no default is a catalog-only change, and the bound keeps a boot from waiting behind a long transaction. Both statements are idempotent, so a failed boot simply reruns them.

## 000004_virtual_models.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration (R6).

## 000004_virtual_models.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000004: virtual models (ADR-0005).

  A virtual model is a platform-wide id (for example acme/high) that names an ordered chain of catalog models. A Messages request naming it is served by the first candidate that accepts it, falling back down the chain while nothing has reached the client yet. Candidates are catalog model_public_id values; fallback_on is the list of upstream statuses that abandon a candidate; max_attempts bounds the candidates one request tries.

  Locks (R6): the table is new and nothing references it; the bound only keeps a boot from waiting should anything hold a schema lock. Every statement is idempotent, so a failed boot simply reruns it.

## 000005_drop_request_archives.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration (R6).

## 000005_drop_request_archives.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000005: data capture replaced the request archives. The table goes when nothing was ever archived. Rows that exist stay as the index of the objects in the bucket; docs/reference/data-capture.md says how to remove both.

## 000011_virtual_model_judge.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration (R6). It removes the fusion models first: without a judge they would come back as fallback chains.

## 000011_virtual_model_judge.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000011: a virtual model with a judge is a fusion model (ADR-0022). Empty means a fallback chain, so every existing row keeps its meaning. A constant default does not rewrite the table.

## 000012_prompts.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration (R6).

## 000012_prompts.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000012: prompts and their versions (ADR-0023). Both tables are new, and every statement is idempotent, so a failed boot simply reruns it. The check keeps the live version among those that exist, because numbers only grow and a version is never deleted on its own.

## 000013_projects.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration (R6).

## 000013_projects.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000013: projects, their sources and the weekly email (ADR-0028). The tables are new, the added column has a constant default and does not rewrite its table, and every statement is idempotent. The primary key of the sources is the rule that a tag or key belongs to one project. An archived project gives its name free and keeps its sources.

## 000014_capture_imports.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration (R6). Imported records stay, without their mark.

## 000014_capture_imports.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000014: imports from Langfuse (ADR-0029). A constant default does not rewrite the capture tables. The new table is empty, every statement is idempotent, and the key has no column.

## 000017_langfuse_sync.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration (R6). Records stay; the key and the list of sent calls go.

## 000017_langfuse_sync.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000017: the copy to Langfuse (ADR-0039). Both tables are new. A queue row refers to its record and goes with it, so a purge and the retention also take a call off the queue.

## 000018_capture_rules.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration (R6).

## 000018_capture_rules.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000018: capture rules and the storage limit (ADR-0040). `org_langfuse_syncs.scope` takes the place of `tags`, which no release had. `idx_capture_records_storage` lets the storage be summed from the index alone.
