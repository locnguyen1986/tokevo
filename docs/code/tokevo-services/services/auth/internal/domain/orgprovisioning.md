# tokevo-services/services/auth/internal/domain/orgprovisioning

## intent.go

Package orgprovisioning is auth's half of the personal-org provisioning handshake described in ee/docs/billing-subject-contract.md §2.

Division of labour, because getting it wrong is the whole hazard the contract exists to close:

- CORE owns organization creation and mints the immutable public_id (PP-1). Auth MUST NOT create an org row and MUST NOT mint a public_id.
- AUTH owns the credential. When a zero-org user mints their first key, auth records an INTENT — a durable statement that a personal org is needed — and creates the key in a state that cannot serve inference.
- Core drives the intent forward through auth's internal transition endpoint as each fact becomes durable, and auth writes the key's binding exactly once when the intent reaches ACTIVE.

The state machine itself lives in tokevo/contract/billingcontract so core, auth and (later) billing all read the same table. This package is the auth entity plus the repository port.

### `ErrNotFound`

ErrNotFound is returned when no intent matches the id.

### `ErrVersionConflict`

ErrVersionConflict is returned when a transition's expected state_version does not match the stored one — a lost race, or a redelivered command whose effect has already been applied. The caller re-reads rather than retrying blindly.

### `ErrSubjectRequired`

ErrSubjectRequired is returned when a transition to ACTIVE arrives without both the org id and the billing subject. PP-3 gates activation on a positive read-back of both views, so a caller that cannot name the resolved subject has not performed that read-back.

### `ErrSubjectMismatch`

ErrSubjectMismatch is returned when a transition names a billing subject that disagrees with the one already recorded for the intent. This is PP-3's public_id_divergence guard on the auth side: the intent is the record of which org this key will bill, and silently accepting a second answer is how a key ends up attributed to the wrong payer.

### `ErrSubjectMalformed`

ErrSubjectMalformed is returned when a transition names a billing subject that is not of the canonical form (BS-1: `org_` + 16 lowercase hex). Auth cannot verify that a well-shaped id names a real org — core owns the value — but it can refuse a value that cannot possibly be one, which is what stops an arbitrary string becoming an immutable payer.

### `ErrDeadlineExpired`

ErrDeadlineExpired is returned when an operator retry (PP-6) would revive an intent whose deadline has already passed, which the reaper would then close again on its next sweep.

### `ErrReasonMismatch`

ErrReasonMismatch is returned when a redelivered terminal transition names a DIFFERENT failure reason than the one recorded. Two reasons are two different facts with different operator responses (retry vs page vs P1), so the second must not be silently discarded as a duplicate.

### `ErrReadBackIncomplete`

ErrReadBackIncomplete is returned when activation's PP-3 read-back finds the auth view unfinished: the organizations mirror row is absent or not admissible, the owner's membership is missing, or the org/owner RBAC assignment is missing.

RETRYABLE, and deliberately distinct from ErrSubjectMismatch. These rows are written by the same outbox event as the mirror but are separate rows, so an incomplete view is usually a few milliseconds of lag rather than corruption — whereas a public_id disagreement is a P1 that must never be retried.

### `ErrKeyBindingInconsistent`

ErrKeyBindingInconsistent is returned when, after activation's binding write, some live key of the intent does not carry exactly the activated org and subject. It means a key reached the intent's key set by a route activation cannot correct, so the activation aborts rather than blessing a wrong payer.

### `Intent`

Intent is one personal-org provisioning intent.

### `Intent.FailureReason`

FailureReason is set exactly when State is FAILED, BLOCKED or ABANDONED (enforced by a CHECK in the schema).

### `Intent.OrganizationID`

OrganizationID and BillingSubjectID are written when core reports PROVISIONED_CORE and are never rewritten (PP-6: an operator retry reuses the same org row, so a retry must not mint a second public_id).

### `Intent.Live`

Live reports whether the intent is still working towards activation. The partial unique index in the schema keys "at most one per user" on exactly this predicate (PP-4).

### `Intent.Expired`

Expired reports whether the overall provisioning deadline has passed while the intent is still live. PP-5: an expired intent becomes FAILED(timeout) and its keys are revoked — "not silently left pending".

### `Transition`

Transition describes one requested state change.

### `Transition.ExpectedVersion`

ExpectedVersion, when > 0, makes the write conditional on the intent still being at that state_version. Core sends the version it read, so a redelivered command lands as a no-op instead of re-applying an effect.

### `Transition.OrganizationID`

OrganizationID / BillingSubjectID accompany PROVISIONED_CORE (where they are first learned) and ACTIVE (where PP-3 requires them to be re-asserted from the read-back).

### `Validate`

Validate checks the transition against the contract's state machine and the data each target state requires. It is called before any write, so an illegal transition never reaches the database and never has to be distinguished from a constraint violation afterwards.

- `if req.BillingSubjectID != "" && current.BillingSubjectID != "" &&`: A subject may be introduced but never contradicted. Checking on every transition (not just ACTIVE) is deliberate: the divergence PP-3 guards against is most likely to surface at PROVISIONED_BOTH, when the auth mirror is read back, which is one hop before activation.
- `if req.BillingSubjectID != "" && !billingcontract.ValidBillingSubjectID(req.BillingSubjectID) {`: The shape is checked on every transition that carries a subject, not only at activation, because a malformed value recorded earlier becomes the value activation copies onto the key as an immutable binding.
- `orgID, subject := effective(current, req)`: PP-3 read-back, enforced per step rather than only at the end. Each state asserts the fact it is NAMED for, so a driver cannot walk an intent through empty intermediate states and then activate it with an arbitrary payer — which the previous version permitted, because with no earlier subject recorded there was nothing for the divergence check to contradict.
- `if subject == "" {`: Core has minted the org and its public_id. The SUBJECT is required here; the numeric organization_id deliberately is NOT.

  That asymmetry is forced by the core-first flow: organization_id references AUTH's mirror, and at this point the outbox may not have created that row yet, so requiring it would make the FK fail for a perfectly correct transition. The subject is plain text owned by core, so it can be recorded immediately — and it is the value that actually matters for billing (BS-1).
- `if orgID == 0 || subject == "" {`: The auth view is now confirmed, which is exactly what makes the mirror's numeric id available. Requiring it here is how "confirm the auth view" becomes a checkable claim rather than a promise.
- `}`: No per-state read-back requirement for these states.

### `effective`

effective resolves what the intent will hold after req is merged, so the per-state checks above read the same values Merge will persist.

### `Merge`

Merge applies a validated transition to the intent, returning the row to persist. Merge never clears a previously-recorded org or subject — PP-6's "reuse the same org row" is implemented here rather than trusted to every caller remembering to echo the fields back.

retryDeadline is the deadline to install when the transition REVIVES the intent (back to REQUESTED). Zero means "keep the existing one", which is only correct for a revival of an intent that has not expired.

- `if req.State == billingcontract.ProvisioningRequested && !retryDeadline.IsZero() {`: A revival must get a fresh deadline. Without this, retrying a FAILED(timeout) intent produced a live intent whose deadline was already in the past, so the very next reaper sweep closed it again — PP-6's retry was unusable for the single failure mode most likely to need it.
