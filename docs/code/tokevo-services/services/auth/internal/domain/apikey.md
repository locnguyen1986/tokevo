# tokevo-services/services/auth/internal/domain/apikey

## allowed_ips.go

The addresses a key may be used from ([ADR-0024](../../../../../../adr/0024-api-keys-limited-by-address.md)).

### `NormalizeAllowedIPs`

Clears host bits, so `10.1.2.3/8` is stored as the range it means, and writes a one-address range as the address. An IPv4 address in IPv6 form becomes IPv4, because that is how callers are compared.

### `parseAllowedIP`

- `prefix.Bits() == 0`: a range of every address looks like a limit and is none.

### `CheckAllowedIP`

An entry that cannot be read matches nobody, so a damaged list refuses instead of opening the key.

### `WithCallerIP`

The address travels in the context because every path that accepts a key ends in `Store.ValidateAPIKey`, and most of them have no request at hand.

## issuance.go

### `IssuanceLimits`

IssuanceLimits are applied under the owner lock, across every auth replica. They are creation policy, never extra inference capacity.

## key.go

### `Kind`

Kind is the key CLASS: what the credential is allowed to invoke. It mirrors the api_keys.kind column added by the schema, whose CHECK constraint pins the same closed set.

- KindInference is the historical (and default) class: the LLM dialects — /v1/chat/completions, /v1/messages, /v1/responses, byte-for-byte passthrough and /v1/images/\*.
- KindManagement is control-plane only. The gateway refuses a management key on any route policy that declares an inference key class, so a leaked automation key cannot spend credits.

### `StatusActive`

Key lifecycle states reported by Status. "revoked" and "expired" are terminal; "disabled" is reversible (see Kind/DisabledAt).

### `DisabledReasonOrgMembershipDisabled`

Disable reasons written by the membership sync. Re-enabling a membership turns back on only keys carrying DisabledReasonOrgMembershipDisabled; nothing re-enables DisabledReasonOrgMembershipRemoved.

### `Key.DisabledByOrganization`

DisabledByOrganization reports whether an organization, not the key's owner, turned the key off. The owner cannot re-enable such a key.

### `ErrDisabledByOrganization`

ErrDisabledByOrganization: the owner tried to re-enable a key an organization disabled with their membership.

### `ErrInvalidKind`

ErrInvalidKind rejects a caller-supplied class outside the closed set the CHECK constraint enforces, rather than letting Postgres surface a constraint violation as a 500.

### `ErrRevoked`

ErrRevoked is returned when an operation requires a live key but the key is revoked. Revocation is terminal: a revoked key can never be re-enabled, only deleted.

### `ErrConflict`

ErrConflict is returned when a conditional write found no row but a re-read shows the key live, owned and not revoked — i.e. a concurrent modification the caller can simply retry. It exists so the service never has to claim a terminal state it has not observed.

### `ErrAgentRevisionStale`

ErrAgentRevisionStale is returned when an agent-classification edit names an expected_revision that is no longer current: another client changed the assignment first. The caller re-reads and decides again.

### `ErrAgentNotApplicable`

ErrAgentNotApplicable refuses an agent assignment on a management-class key: it can never call inference, so the label would describe traffic that cannot exist and would show up in Agents as a permanently empty group.

### `ErrOrganizationRequired`

ErrOrganizationRequired is returned when a mint cannot resolve exactly one target org for the binding (contract PB-1/PB-4): the caller belongs to several orgs, has no active one, and named none. Guessing would pick a payer on the caller's behalf.

### `ErrNotOrgMember`

ErrNotOrgMember is returned when the caller named an org they do not actively belong to. Reported rather than silently falling back, because the fallback would be "bind to some other org I do control", which is not what was asked for.

### `ErrBindingImmutable`

ErrBindingImmutable is returned when a write would move an already-bound key to a different org (PB-2). Moving a key between orgs is not an operation — it is "revoke, then create a new key in the target org".

### `ErrBindingRequired`

ErrBindingRequired is returned when a mutation other than binding, revocation or deletion is attempted on an UNBOUND (grandfathered) key. See RequireBoundForMutation for why this is a refusal and not a warning.

### `ErrOrgProvisioningPending`

ErrOrgProvisioningPending is returned when the key's personal org is still being provisioned (contract PP-2). Maps to 503 + Retry-After: this is a platform-side delay that will probably resolve, not a credential problem and not a credit problem.

### `ErrOrgProvisioningFailed`

ErrOrgProvisioningFailed is returned when provisioning reached a state it cannot leave (BLOCKED / FAILED / ABANDONED). Maps to 403: retrying will not help.

### `ErrInvalidRequest`

ErrInvalidRequest wraps plain field-validation failures (missing user, missing name) so the HTTP layer can map them to 400 by sentinel rather than by string matching. The create handler shares one error mapper with every other key endpoint, so without a sentinel they would read as 500s.

### `Key.ReplaceKeyID`

- `ReplaceKeyID   string`: Creation-only compare-and-replace, never persisted.

### `Key.IssuanceLimits`

- `IssuanceLimits IssuanceLimits`: Creation-only server policy.

### `Key.DefaultTeamID`

- `DefaultTeamID  int64`: Immutable personal attribution; never the service-account container.

### `Key.AttributedTeamID`

AttributedTeamID is read-side only: the team requests through this key attribute to right now — DefaultTeamID when set, else the team derived from the owner's live membership for a key that predates the team question, else 0. Never persisted and ignored on create.

### `Key.ServiceAccountID`

ServiceAccountID is the owning service account for an agent key; 0 for a personal key. Such a key has UserID 0 and resolves its principal through the account's backing user. TeamID is the account's container, immutable like the owner.

### `Key.PrincipalUserID`

PrincipalUserID and ActorUserID are creation-only for an agent key: the account's backing user (issuance accounting) and the person minting it (the audit actor). Never persisted on the key row.

### `Key.DisabledAt`

DisabledAt is the reversible deactivation instant. NULL/nil means enabled. Distinct from RevokedAt, which is terminal.

### `Key.DisabledReason`

DisabledReason says why: empty for the owner's own toggle, DisabledReasonOrgMembership\* when an organization disabled or removed the owner's membership.

### `Key.BillingSubjectID`

BillingSubjectID is the canonical billing subject (core organizations.public_id, `org_…`) this key spends against — the payer. Snapshotted at mint and IMMUTABLE thereafter (contract PB-2, enforced by a trigger in the schema). Empty means unbound.

Deliberately separate from OrganizationID: that one is the numeric RBAC/analytics scope and is ambiguous between core's and auth's independently-sequenced tables (BS-3), so it must never be used as a payer identifier.

### `Key.ProvisioningIntentID`

ProvisioningIntentID references the personal-org provisioning intent this key is waiting on (contract §2). Non-empty only while the key was minted by a zero-org user; it stays set after activation as an audit link.

### `Key.ProvisioningState`

ProvisioningState is the referenced intent's state, resolved by the store when the key carries an intent. Empty when there is no intent. Not a stored column on api_keys — a copy would go stale the moment the intent advanced.

### `Key.AgentType`

Agent classification (contract/agentattr): the owner's MANUAL statement of which tool is expected to call through this key. AgentType is empty when unassigned; AgentLabel is set only for a custom type; AgentID is the stable grouping identity analytics uses. AgentRevision increments on every assignment change and is the optimistic-concurrency token the edit endpoint requires; 0 means the key has never been classified. It never changes payer, class, team or permissions.

### `Key.AgentAssigned`

AgentAssigned reports whether the key carries an agent classification.

### `Key.Unbound`

Unbound reports whether the key has no billing binding. An unbound key is free-models-only and excluded from billing enrollment (contract PB-3).

Note what this does NOT consult: OrganizationID. A key can resolve a numeric org for RBAC purposes (a "floating" key follows its owner's active org) while having no payer — and a mutable payer is exactly what PB-2 forbids. The binding is the subject, nothing else.

### `Key.BindingState`

BindingState classifies the key per contract PB-12. Returns one of billingcontract.Binding{Bound,PendingOrg,LegacyUnbound}.

The pending/legacy distinction is why this is a method and not a boolean: a pending_org key is UNUSABLE (PP-2) while a legacy unbound key is free-models-only, and conflating them either bricks new keys or grants grandfathered ones an admission they should not have.

### `Key.ProvisioningRefusal`

ProvisioningRefusal returns the refusal a credential-resolution path must answer with, or the zero value when the key's binding poses no obstacle.

Three cases, and the middle one is the one that needs stating: a key whose intent has not reached ACTIVE is refused (503 while in progress, 403 once it cannot succeed), a bound key is admitted, and a LEGACY UNBOUND key is also admitted here — its restriction is "free models only", which is an admission decision for core's billing gate (plan C1), not a credential failure. Refusing it in auth would break every grandfathered key the migration window exists to keep working.

### `RequireBoundForMutation`

RequireBoundForMutation is the SINGLE seam every mutating key operation other than bind/revoke/delete/disable must call. It returns ErrBindingRequired for an unbound key.

Why a refusal rather than a warning: the migration window (PB-1a) has to actually close, and the only lever auth has on a grandfathered key is the moment its owner comes back to change something. Blocking that edit turns every routine key management action into a binding prompt, which is what makes the unbound population shrink monotonically instead of sitting there forever.

Why revoke, delete AND disable are exempt: refusing them would trap a user with a credential they can neither use for paid inference nor get rid of. Turning a key off must never require first attaching it to a payer — and that rule covers the REVERSIBLE off switch as much as the terminal one. An earlier version applied only to revoke and delete, which left the owner of a grandfathered key unable to temporarily disable it without either binding it to a payer or destroying it. That contradicted this paragraph. See RequireBoundForEnable for the direction that is still gated, and why.

Why a pending_org key is also refused: its binding is being written by the provisioning path, and a concurrent property edit would race that write.

### `RequireBoundForEnable`

RequireBoundForEnable gates the RE-ENABLE direction of the reversible disable switch, and only that direction.

The asymmetry is the point. Turning a credential OFF reduces what it can do and must always be available (RequireBoundForMutation). Turning it back ON restores capability, which is a genuine mutation of what the key may do and therefore a legitimate place to ask for a payer first — it keeps the migration-window pressure of PB-1a without ever trapping an owner who simply wants to stop using a key.

The practical consequence is bounded and recoverable: an owner may always disable a grandfathered key, and to bring it back they bind it first, which is exactly the prompt the migration window exists to produce.

### `NormalizeKind`

NormalizeKind maps a caller-supplied kind onto the closed set. An empty value defaults to KindInference — the class every key minted before the schema has, and the only class the public API surfaces mint today unless a caller explicitly asks for a management key.

### `Status`

Status reports the key's lifecycle state. Terminal states are reported first so an operator sees the state they cannot undo: a revoked key reads "revoked" even if it was disabled first, and an expired key reads "expired". "disabled" is the reversible state.
