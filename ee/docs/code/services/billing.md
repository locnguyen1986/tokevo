# ee/services/billing

## Makefile

- `test-db:`: The DB-backed suite: the migration up/down/up drill, the ADR-0003 worked examples, the authorization protocol against real rows, and the concurrency property test. Every one of them SKIPS without the DSN, so `make test` above needs no infrastructure — but none of them is optional before a money change ships, because the invariants they check are re-derived from rows and cannot be asserted in-process.

  ```text
  make test-db TOKEVO_BILLING_TEST_DB_DSN=postgres://...
  ```
