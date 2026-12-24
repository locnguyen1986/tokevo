# tokevo-services/services/core/internal/domain/billing/billingoutbox: tests

## service_test.go

### `fakeRepo.UnreportedOrganizations`

UnreportedOrganizations hands out the missing ones once, as a repository whose outbox now holds their facts would.

### `fakeVersions`

fakeVersions models the real allocator: monotone per subject, independent across subjects.

### `fakeVersions.fixed`

fixed, when non-zero, overrides the counter — used to prove the service refuses a version the consumer could never accept.

### `TestEmit_StampsAMonotonePerSubjectVersion`

TestEmit_StampsAMonotonePerSubjectVersion is BS-11a and BS-16a together.

The version is asserted on BOTH the column and the payload, because the consumer reads the payload and the reconciliation query reads the column. Two copies that could disagree would be worse than one, so the service produces them from a single allocation and this test pins that they match.

- `e, err := svc.Emit(ctx, billingoutbox.OrgCreated(subjB, "Acme", "acme", time.Now(), "u1", false))`: Independent per subject. A global counter would make one org's activity advance another's version, and BS-16a would then discard the second org's next legitimate event.

### `TestEmit_RefusesVersionZero`

TestEmit_RefusesVersionZero: version 0 is the allocator's pre-first-event resting value, so an event carrying it can never satisfy BS-16a's "must exceed the recorded version" and would be silently discarded forever.

### `TestEmit_AllocationFailureEnqueuesNothing`

TestEmit_AllocationFailureEnqueuesNothing: the version comes first, so a failure there leaves no row. The reverse order would append an event with no ordering key.

### `TestEmit_RejectsABadSubject`

TestEmit_RejectsABadSubject covers BS-2 and BS-3. The numeric-id case is the one that matters: the translation from numeric org id to public_id happens in core, so core is where the mistake would be made, and BS-3 forbids the result from ever reaching a financial row.

### `TestEmit_RejectsAnUnknownKind`

TestEmit_RejectsAnUnknownKind: BS-18 forbids a financial consumer from inferring a lifecycle fact, which only holds if the producer cannot invent one.

- `Kind:             "org.upsert",`: auth's kind, meaningless to billing

### `TestEmit_RefusesACallerSuppliedVersion`

TestEmit_RefusesACallerSuppliedVersion: a caller-chosen version is not monotone, and one that collided would make two facts unorderable.

### `TestConstructors_CarryTheBS16Payloads`

TestConstructors_CarryTheBS16Payloads pins each constructor against the A0 §1.5 table. A field billing needs but core never sends is a fact it cannot act on, and the failure would appear as a subject stuck in the wrong state rather than as an error.

### `TestOrgMerged_IsScopedToTheFromSubject`

TestOrgMerged_IsScopedToTheFromSubject: BS-11a scopes the version to one subject, and the merge is what changes the FROM subject's state (to MERGED_AWAY). Emitting it against the INTO subject would advance the wrong counter and leave the tombstoned subject's history without its final event.

### `TestAllEventKinds_CoversTheBS16Table`

TestAllEventKinds_CoversTheBS16Table is the enumeration guard. A constant declared without being listed here would be invisible to the migration pin and to any exhaustiveness check built on the list.

### `TestReportMissingRecordsTheFactsBillingNeverSaw`

Organizations that existed before billing was switched on get the facts they would have had, and nothing else.
