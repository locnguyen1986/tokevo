# tokevo-services/services/core/internal/infra/database/repository/people/organizationrepo

## domains.go

### `organizationDomainRow`

organizationDomainRow maps organization_domains.

### `observedCheck`

observedCheck matches a row whose last_checked_at is still observed.

### `PostgresRepository.ListAutoJoinDomains`

ListAutoJoinDomains returns the organization's verified domains with auto-join on — the only domains enrollment honours.

### `PostgresRepository.SetAutoJoinDomains`

SetAutoJoinDomains makes auto-join on exactly for the listed domains among the organization's verified ones. A listed domain that is not verified for this organization is returned and nothing is changed.

### `domainLockNamespace`

domainLockNamespace is the first key of the per-organization advisory lock (pg_advisory_xact_lock(namespace, organization id)).

### `PostgresRepository.WithOrganizationDomainLock`

WithOrganizationDomainLock runs fn in a transaction holding the organization's domain lock until it commits or rolls back.

## enrollment.go

### `PostgresRepository.EnrollOrganizationMember`

- `var allowed int64`: The domain must still be verified with auto-join on. FOR SHARE holds it against a concurrent unverify, auto-join switch-off or removal until this membership commits.

### `emailDomain`

emailDomain returns the lower-cased domain of a single-'@' address, or "".

## platform_admin.go

### `PostgresRepository.ListOrganizations`

ListOrganizations returns all organizations, optionally including archived ones. Ordered with the default org first, then by name.

### `PostgresRepository.GetOrganizationByID`

GetOrganizationByID returns a single organization (including archived).

### `PostgresRepository.GetOrganizationByPublicID`

GetOrganizationByPublicID returns the organization carrying the given `org_…` public id, or nil when none does.

### `PostgresRepository.GetOrganizationBySlug`

GetOrganizationBySlug returns a single organization by its UNIQUE slug (including archived), or (nil, nil) when there is none.

Reads through the unique index rather than scanning, and deliberately does NOT filter archived rows: the personal-org handshake uses this as its idempotency lookup, and an org archived by a failed owner-grant must still be found so the retry reuses it instead of minting a second public_id.

- `err := r.conn(ctx).WithContext(ctx).Where("slug = ?", slug).First(&schema).Error`: r.conn(ctx), not r.db: this is the personal-org handshake's idempotency lookup, and it has to see the org the SAME transaction just inserted or the retry mints a second public_id.

### `PostgresRepository.CreateOrganization`

CreateOrganization inserts a new organization. The caller supplies PublicID and Slug; allowed_email_domains falls back to the column default.

### `PostgresRepository.UpdateOrganizationName`

UpdateOrganizationName renames an organization.

### `PostgresRepository.SetOrganizationOwner`

SetOrganizationOwner records the org's owner. ownerUserID must reference a live user — the FK rejects anything else, which is the point: a dangling owner would make the org look manageable when it isn't.

- `if err := r.conn(ctx).WithContext(ctx).`: r.conn(ctx), not r.db: this repository joins the AMBIENT transaction when there is one (the org lifecycle commits the owner and the billing subject's provisioning together), and r.db would open its own connection and commit outside it.

### `PostgresRepository.SetOrganizationArchived`

SetOrganizationArchived sets or clears archived_at.

### `PostgresRepository.GetUserIDByEmail`

GetUserIDByEmail resolves an active user's id by exact (case-insensitive) email.

## repository.go

### `NewPostgresRepository`

NewPostgresRepository binds the store to the TRANSACTION-AWARE handle.

A raw \*gorm.DB would not do: the lifecycle outbox row has to commit with the org write that caused it, or a crash between the two loses the fact permanently — core keeps no other journal of org changes, so billing would never learn that an org was archived and would keep admitting its requests.

Behaviour outside a transaction is unchanged: Database.GetTx returns the base handle when the context carries no transaction.

### `PostgresRepository.conn`

conn returns the ambient transaction when there is one, and the base handle otherwise.

### `PostgresRepository.MergeOrganizationFeatures`

- `if err := r.conn(ctx).WithContext(ctx).`: JSONB concat merges atomically in one statement — no read-merge-write window for concurrent partial updates to clobber each other.

### `PostgresRepository.ListOrganizationMembers`

ListOrganizationMembers returns the organization's roster restricted to LIVE users. A soft-deleted user (users.deleted_at set — the legacy-account merge does this after moving a duplicate's data) keeps no seat: nothing can act as that account any more, and a row for it renders as a nameless "User \<id>" placeholder in every directory that reads the roster. The schema prunes the rows themselves; the join keeps any that appear afterwards (a user soft-deleted while still a member) out of the read path the same way teamrepo.ListTeamMembers already does.

### `PostgresRepository.ListOrganizationsForUser`

- `if err := r.conn(ctx).WithContext(ctx).`: A membership disabled in that org is no membership for the switcher, the same rule auth applies.

### `PostgresRepository.SetMemberDisabled`

SetMemberDisabled is a conditional UPDATE: it changes the row only when it is in the other state (disabled_at IS NULL to disable, IS NOT NULL to enable), and reports whether it did. That write is the race guard — two concurrent disables serialize on the row lock the UPDATE takes, the second re-evaluates the predicate against the committed row (READ COMMITTED) and matches nothing. Under REPEATABLE READ / SERIALIZABLE the second fails with a serialization error instead, which is also a safe outcome (no duplicate fact).

### `memberMutationLockTimeout`

memberMutationLockTimeout / memberMutationStatementTimeout bound the People action's transaction: a blocked lock fails with 55P03 (lock_not_available), a slow statement with 57014, instead of holding a request open.

### `ErrMemberMutationNeedsTransaction`

ErrMemberMutationNeedsTransaction refuses LockMemberMutation outside a transaction, where its locks would be released at statement end.

### `PostgresRepository.LockMemberMutation`

LockMemberMutation is the People action's first statement set, inside the caller's transaction:

1. SET TRANSACTION ISOLATION LEVEL READ COMMITTED — after a lock wait, FOR UPDATE / FOR SHARE then return the latest committed row (the decision is made on it); fails if the transaction already ran a query;
2. SET LOCAL lock_timeout / statement_timeout;
3. organizations row FOR NO KEY UPDATE — owner_id cannot change (ownership transfer) until this commits. NOT FOR SHARE: every roster write fires trg_trust_plane_org_members_versions, which UPDATEs this same row (permission_version), so two actions holding FOR SHARE and then writing would each wait on the other's share lock (deadlock, observed in TestMemberSyncPG\*). Taking the trigger's own lock strength first makes People actions in one organization queue here, in a fixed order, before any roster row;
4. the caller's and target's organization_members rows FOR UPDATE, in user_id order in ONE statement, so two actions on overlapping rows lock them in the same order and cannot deadlock.

Every lock is held until the transaction ends.

### `PostgresRepository.UndoMemberDisable`

UndoMemberDisable re-enables a membership only while it is still disabled at exactly `at` — the instant a disable auth then refused wrote. One conditional UPDATE: a later enable (disabled_at NULL) or a newer disable (a different instant) by anyone else does not match and is left alone.

### `PostgresRepository.ListMemberTeams`

ListMemberTeams reads every team place in the org in ONE team_members ⋈ teams query. Archived teams are left out. The path is the ancestors' names root-first plus the team's own name, resolved in the same statement from teams.ancestor_ids (root-first).
