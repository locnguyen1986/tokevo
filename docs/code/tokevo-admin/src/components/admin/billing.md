# tokevo-admin/src/components/admin/billing

## billing-deposits.tsx

Deposits that have not reached a terminal state, oldest first — the ones an operator is asked about. Three verbs: re-read the provider (reconcile), close by hand, or refund. A PARKED deposit is the machine saying it has no safe automatic action left, so it is listed here on purpose.

### `BillingDeposits`

- `const [candidateKind, setCandidateKind] = useState<"session" | "intent">("session");`: Which PROVIDER OBJECT the operator found: a hosted checkout session or a payment intent. It follows the deposit's own anchor (a checkout deposit is session-anchored, an elements or auto top-up one intent-anchored) and can be changed for a deposit that recorded neither. It is an object KIND, never a provider: billing selects the adapter from the deposit row.

## billing-fee-schedules.tsx

The fee schedules as they stand. Read-only on purpose: the table is guarded by immutability and no-overlap triggers, and a successor row is a data change finance makes, not a button. What this page gives an operator is certainty about what a purchase is being quoted right now.

## billing-gate.tsx

The deployment decides before any Billing page mounts: on a deployment without the billing service (Tokevo Lite, `billing_enabled: false`) no page here may call the billing ops relay, so each one renders only once the server has said billing exists.

### `BillingGate`

- `return (`: The deployment could not be asked whether it has billing: keep the billing page unmounted (no billing request) and offer a retry.

### `withBillingGate`

Wraps a Billing route's page in the deployment gate.

## billing-overview.tsx

The book at a glance. Totals are all-time; the daily series is bounded by the day picker. Every figure is billing's own aggregate, relayed by core.

## billing-payment-events.tsx

The provider event inbox: what a payment provider told us and whether it was applied. An event stuck here is a payment notification nobody applied, which is the signal the billing reference calls out first. Replay re-runs it.

### `STATES`

Billing's inbox states. With none chosen it lists everything not processed.

## billing-refunds.tsx

Money going back out: refund orders billing is settling, and disputes the card network opened. A dispute freezes the wallet until it is resolved; the close verb here is the manual resolution.

## billing-wallets.tsx

Every wallet on the platform, and the two operator verbs that act on one: change its activation state (the per-org SHADOW/ENFORCED ladder from the activation runbook) and override a freeze. Both go through ReasonDialog.

## shared.tsx

Shared pieces for the Billing section: money and age formatting, the "not configured" panel, a loader hook, and the reason dialog every operator action goes through.

### `reconcileCandidateFor`

reconcileCandidateFor names the provider object an operator's reconcile is anchored on. The RECORDED anchor decides: a deposit with a checkout session is session-anchored even when a payment intent id was stamped beside it (Stripe checkout records both); a deposit with only an intent is intent-anchored; a deposit with neither falls back to its kind so the dialog opens on the field the operator will have to fill in.

- `const provider = (d.provider ?? "stripe").toLowerCase();`: Nothing recorded: a "checkout" deposit is session-anchored only at a provider that has sessions. Stripe does; Airwallex (and any provider that mints no server-side session) anchors a checkout on its payment intent, so the dialog opens on the field the operator can actually fill in.

### `currencyCode`

The ISO 4217 code Intl accepts, or USD when the row carries none — Intl throws on "".

### `utcDay`

A calendar day the server cut in UTC, shown as that day wherever the operator is.

### `money`

Format a ledger decimal string ("20.000000000000") as currency.

### `CapNotice`

The list endpoints answer at most `cap` rows and say nothing about the rest, so a full page is named as such rather than read as the whole population.

### `minor`

Format minor units (cents) as currency.

### `StateBadge`

The status-style badge: colour by what the state means, not by its name.

### `NotConfigured`

Rendered when core answers 503: the relay exists but the ops token is unset.

### `useBillingResource`

Load one resource with the three outcomes this section distinguishes. The state is keyed by the request it answers, so a changed filter or a reload reads as "loading" until its own answer lands — no setState inside the effect, and a stale answer can never be shown for a newer request.

The key already encodes every dependency; `load` is a fresh closure over the same deps.

### `Gate`

Renders the three non-ready states; returns null when ready so the caller draws the data.

### `ReasonDialog`

ReasonDialog is the one door every operator action goes through. Billing records why each action was taken and core refuses a mutation without a reason, so the field is required here too; the administrator's identity is added by core and is never typed.

- `{open ? <ReasonForm {...props} /> : null}`: Mounted only while open, so every opening starts with an empty reason

  ```text
  and no stale error — without an effect to reset them.
  ```
