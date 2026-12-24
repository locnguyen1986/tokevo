# qa/fixtures

## customer-ux-users.sql

- `SET lock_timeout = '5s';`: Disposable local identities only. No membership, RBAC or financial writes. Run exclusively through seed-customer-ux.ps1, which checks the Compose project.
