# tokevo-services/services/core/internal/handlers/billing/billingadmin

## handler.go

Package billingadmin is the admin console's door into billing's operator surface.

Billing's /internal/v1/ops/\* routes sit behind a cluster-private service token that the gateway cannot mint, so an administrator had no way to reach them from a browser. This handler is mounted under /v1/admin/billing/ops (RequireAdmin, rate limited, platform scope) and relays each call to billing with core's own ops token, adding the one thing billing cannot know: WHO the human was.

Billing audits the actor of every mutating verb as the verified service principal — a token fingerprint — and offers exactly one slot for a human name, `on_behalf_of`. This handler fills that slot from the verified admin principal on every mutating relay and refuses to let the request body set it, so the audit trail names the administrator who clicked rather than whatever a client typed. `reason` stays the operator's to write, and a mutating call without one is refused here, before it reaches billing.

Reads: query string forwarded, body ignored.

Mutations: body forwarded with on_behalf_of set from the verified admin.

### `Handler`

Handler relays admin calls to billing's operator surface.

### `maxMutationBody`

maxMutationBody bounds an operator's request body. A reason and a few fields; nothing an operator types is a megabyte.

### `shapeMutationBody`

shapeMutationBody reads, validates and stamps an operator's body. It writes the refusal itself and returns its status; 0 means the body may be relayed.

- `body := map[string]json.RawMessage{}`: Fields are kept as the BYTES the operator sent. This is a money surface: decoding into map[string]any would re-encode every number through float64 (5.00 → 5, an id above 2^53 silently rounded), and the relay can never know it altered a value. Only the two fields the relay owns are touched.
- `c.JSON(http.StatusInternalServerError, gin.H{"error": "could not identify the administrator"})`: RequireAdmin already ran, so this is a wiring fault, not an anonymous caller — but a mutating relay with no human to name must not proceed.
- `onBehalf, _ := json.Marshal(operator)`: The body's own on_behalf_of, if any, is overwritten: the audit slot names the verified administrator, never what a client typed.

### `Handler.relay`

- `verb := "operator read relayed"`: Reads are logged with the operator too: the book, a wallet, an open dispute are customer money facts, and who looked is part of the record.

### `operatorOf`

operatorOf names the verified administrator. It reads the gateway's verified principal first — the same source billingops.actorOf uses, so the two audit trails name the same actor — and falls back to core's own auth principal for a directly-authenticated caller. It never reads the request body.
