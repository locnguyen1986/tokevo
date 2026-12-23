# tokevo-admin/src/components/admin/billing: tests

## shared.test.ts

### `billing formatters`

- `expect(reconcileCandidateFor({ deposit_kind: "checkout", checkout_session_id: "cs_1", payment_intent_id: "p...`: A Stripe checkout deposit records both ids and stays session-anchored.
- `expect(reconcileCandidateFor({ deposit_kind: "checkout", payment_intent_id: "int_1" }))`: An Airwallex checkout deposit has no session: the intent is the anchor.
- `expect(reconcileCandidateFor({ deposit_kind: "saved_card", payment_intent_id: "pi_2" }))`: A saved-card charge is intent-anchored.
- `expect(reconcileCandidateFor({ deposit_kind: "checkout" })).toEqual({ kind: "session", id: "" });`: Nothing recorded yet: the kind AND the provider choose the field the operator fills in — a parked Airwallex checkout has no session to name.
