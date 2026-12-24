# tokevo-services/services/core/internal/handlers/billing/billingops

## breakers.go

### `PricingBreakers`

PricingBreakers is the part of the overage breaker an operator uses.

### `BreakerHandler`

BreakerHandler lists the pricing versions that stopped admitting requests after a charge exceeded its hold, and clears one after a person reviewed it.

### `NewBreakerHandler`

NewBreakerHandler builds the handler.

### `BreakerHandler.List`

List returns the tripped breakers, newest first.

### `clearBreakerRequest`

clearBreakerRequest has no actor field: the actor is the verified principal.

### `BreakerHandler.Clear`

Clear lets one tripped pricing version admit requests again.

## handler.go

Package billingops is the operator surface for a settlement whose resolution could not be delivered.

It exists because the dead-letter queue is otherwise a one-way door. The dispatcher parks an envelope after its retry schedule runs out or after billing refuses it permanently, and every parked row is a customer's hold still standing on the billing side — money owed, with no mechanism to send it. A DLQ with no redrive is not a queue, it is a hole with an alert on it.

THREE THINGS SHAPE THE SURFACE:

1. IT IS AUDITED, IN THE SAME TRANSACTION as the change (billingsettle.Ops). AT-36 audits the discretionary release "precisely because it is a discretionary loss", and a redrive re-sends a money message while a forced park stops one being sent. A log line written afterwards is not a record: a crash between the change and the log leaves a repaired row with no repairer, which is indistinguishable from a machine having done it.
2. THE ACTOR COMES FROM THE VERIFIED PRINCIPAL, never from the body. An operator-supplied "actor" field is an audit trail that says whatever the caller typed, and the whole point of the row is that somebody owns the money movement.
3. IT READS BEFORE IT WRITES. The GET is not decoration: an alert names an execution id, and an operator deciding whether to redrive needs to see why it was parked and how many times it failed. Acting without that is how a malformed envelope gets redriven twelve more times.

### `Handler`

Handler serves the settlement-repair surface.

### `NewHandler`

NewHandler wires the operator surface. Both dependencies are nil-tolerant: a deployment with billing switched off still mounts the routes, and they answer 503 rather than panicking — a route that only exists once billing is on is a route nobody has called.

### `envelopeDTO`

envelopeDTO is what an operator sees before deciding.

IT CARRIES NO MONEY FIGURES AND NO ENVELOPE PAYLOAD. The decision this surface supports is "should this be sent again", which turns on the dispatch state and the reason it stopped — and the payload is immutable, so showing it would invite somebody to ask for it to be edited. The amounts live in `billing_settlement_resolutions` where the audit trail is.

### `Handler.Get`

Get answers with one envelope's dispatch state.

- `c.JSON(http.StatusNotFound, gin.H{`: An attempt with no envelope is a SETTLEMENT problem rather than a delivery one, and the reconciler reports it as AT-I11. Saying so is more useful than a bare 404: the operator's next step is different.

### `repairRequest`

repairRequest is the operator's decision.

THERE IS NO `actor` FIELD, deliberately: it is taken from the verified principal. An audit row that records what the caller typed records nothing.

### `Handler.Repair`

Repair applies one audited operator action.

- `c.JSON(http.StatusUnauthorized, gin.H{`: No verified principal means no owner for the money movement. It is a 401 rather than a fallback to "unknown": an unattributed repair is the thing the audit row exists to prevent.

### `Handler.answerRepairFailure`

answerRepairFailure maps a repair failure onto the status that tells the operator what to do next.

COLLAPSING THESE INTO ONE STATUS IS AN OPERATIONAL COST, not an aesthetic one. An earlier version answered every failure 409 with the raw error text, which meant a database outage looked like a terminal operator mistake — telling them to stop trying while a money message stayed parked — and it put internal error text in front of a caller. The three classes are the ones billingsettle.Ops distinguishes:

```text
ErrRepairInvalid   400  the COMMAND is wrong; retrying it unchanged is pointless
ErrRepairNotFound  404  there is nothing to repair, and the reconciler owns why
ErrRepairConflict  409  the STATE does not permit it; look again rather than retry
anything else      503  something underneath failed; RETRY, and page
```

The 503's body is deliberately OPAQUE. An unexpected repository error can carry a query, a constraint name or a hostname, and the operator's next action is the same either way — retry — so the detail goes to the log where it is useful.

- `h.log.Error().Err(err).Str("execution_id", id.String()).Str("actor", actor).`: A storage or transaction failure. It is a 503 because the operator SHOULD retry, and it is logged at error level because a money message is still parked and nobody has been able to move it.

### `executionID`

executionID parses and validates the path parameter, answering the client on failure.

### `actorOf`

actorOf names the operator from the VERIFIED principal.

It prefers the email because that is what an audit reader recognises, and falls back to the principal's own identifier. It never reads a header or a body field: those are caller-supplied, and an audit trail of caller-supplied names is an audit trail of nothing.
