# tokevo-services/services/core/internal/infra/database/repository/people/organizationrepo: tests

## enrollment_test.go

### `enrollmentTestRepository`

- `` if err := db.Exec(`INSERT INTO users (id, issuer, subject, email) VALUES ``: organization_members.user_id is a real foreign key in the full schema.

### `claimDomain`

claimDomain inserts a domain claim for org in the given state.

### `TestDomainCandidatesRequireVerifiedAutoJoinDomain`

- `orgs := []dbschema.Organization{`: The legacy allow-list column no longer grants anything: every org below lists example.invalid there, and only the claims decide.

### `TestOrganizationDomainLockSerializes`

- `if err := repo.WithOrganizationDomainLock(ctx, 8, func(context.Context) error { return nil }); err != nil {`: Another organization is not blocked.
