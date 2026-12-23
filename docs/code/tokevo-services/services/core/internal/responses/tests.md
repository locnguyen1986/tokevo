# tokevo-services/services/core/internal/responses: tests

## goldenshape_test.go

Golden wire shapes for the C3a parity surfaces

These pin the BYTES, per dialect, in both directions:

1. WITH a settlement, `usage.cost` is present, is a JSON number, and carries the exact digits of the customer charge (AT-30).
2. WITHOUT one, the response is byte-identical to what it was before this PR. That second half is what makes an additive change to a frozen contract (AGENTS.md R11) safe: a retrieval endpoint, a fallback envelope or a `message_start` frame emits no new members at all.

The `usage` object's PRE-EXISTING members are asserted by name in every case, so a future refactor that renames or drops one fails here rather than in a customer's parser.

The three statuses, on one dialect, since the members are shared
