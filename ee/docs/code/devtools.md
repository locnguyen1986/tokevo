# ee/devtools

## payment-flows.sh

- `set -uo pipefail`: The payment-flow walk: every money path this stack has, driven end to end against a LIVE local stack and ee/devtools/fakestripe.

  WHY IT EXISTS. The unit and DB-backed suites prove the money core against a real PostgreSQL and an in-process fake. They cannot prove the surfaces a customer touches: the gateway's route policy, the delegation JWT, the checkout callback's binding token, the webhook's signature verification, the balance the web app reads, and the 402 envelope. This walk does, and it found things the suites could not — see the integration PR's body.

  WHAT IT IS NOT: it is not CI. It needs a stack, a provider stand-in and a handful of seeded rows, and it is written to be read as much as run.

  SETUP (see the integration PR body for the full recipe):

  1. bring up a stack; note the gateway's host port
  2. go build -o /tmp/fakestripe ee/devtools/fakestripe && /tmp/fakestripe \ -addr 127.0.0.1:12111 \ -webhook-url http://localhost:\<gw>/v1/billing/webhooks/stripe \ -webhook-secret \<the stack's TOKEVO_BILLING_STRIPE_WEBHOOK_SECRET>
  3. point billing at it with TOKEVO_BILLING_STRIPE_BASE_URL (test band only — stripegw refuses the override on the live band)
  4. echo the billing subject id into /tmp/subj.txt and a user access token into /tmp/tok.jwt

  Every money assertion POLLS rather than sleeps: the webhook path is store-then-drain by design (B3), so a fixed sleep tests the drain interval rather than the credit.

  IT NEEDS A FRESH BILLING SCHEMA, and it checks. The flows assert ABSOLUTE figures (credit 25.00, then 40.00, then 10.00) because that is what makes "credited the principal exactly" a statement about the fee arithmetic rather than about a delta. Run it twice without resetting and the second run reports failures that are really the first run's balance — so the precondition gate below refuses to start instead of producing that confusion. Reset with:

  ```text
  psql -c 'DROP SCHEMA tokevo_billing CASCADE' && docker restart <billing>
  ```
- `ENV_FILE=${ENV_FILE:-"$(cd "$(dirname "$0")/../../tokevo-services" && pwd)/.env"}`: Every endpoint and credential comes from the environment, with the defaults compose.dev.yml publishes. The internal token has NO default: the fixed 35-character value this script once carried was removed from compose because a committed token that authenticates is a credential. Read it from the checkout's .env (where `make setup` put it) when the caller did not.
- `await_avail(){ local expr="$1" label="$2" i v`: await_avail \<predicate-python-expr on Decimal v> \<label>
- `if [ -n "$v" ] && V="$v" python3 -c "`: The figure crosses into python through the ENVIRONMENT, not the source text: a value spliced into `-c` is code, and this file is the template the next script copies. `expr` is this script's own literal.
- `raise SystemExit(0 if f==Decimal('1.38') and g==p+f else 1)" \`: 5\.5% of 25.00 = 1.375, rounded half-up at the minor unit = 1.38, and the customer pays principal+fee. The floor (0.80) does not bind at this size.
- `sleep 12`: longer than the 10s drain interval, so a second credit WOULD have landed
