# tokevo-services/services/contract/agentattr

## agentattr.go

Package agentattr is the shared vocabulary for API-key AGENT CLASSIFICATION: the manual label a key owner gives a credential to say which tool is expected to call through it (Claude Code, Codex, OpenCode, or a custom name such as "Support assistant").

It is a product label, not a detected client. Assigning an agent grants no permission, creates no runtime agent, and never changes the payer, key class, team binding, forwarded request body, routing, pricing or settlement. Auth is the only writer (it owns api_keys); the gateway mints the values into the delegation JWT; core persists them on the usage fact at request time so historical attribution stays exactly what was observed.

Two identities matter here and they are deliberately distinct:

- the DISPLAY label ("Support assistant"), trimmed and whitespace-folded but otherwise kept as the owner typed it;
- the GROUPING identity (Identity), an opaque, stable, SQL-safe key that analytics groups and filters on. Built-in types group on the type name; a custom name groups on a hash of its normalised form, so "Support Assistant" and "support  assistant" are one agent while a custom agent named "Codex" stays distinct from the built-in codex type.

### `Type`

Type is a bounded agent type identifier. The catalog is a product choice.

### `MaxLabelRunes`

MaxLabelRunes bounds a custom label. Long enough for "Support assistant (EU escalations)", short enough to read in a table cell.

### `Unassigned`

Unassigned is the analytics filter/breakdown key for usage recorded with no agent assignment, matching the "none" vocabulary the other dimensions use.

### `customIdentityHexLen`

customIdentityHexLen is how many hex characters of the label digest form a custom identity. 64 bits is far more than the cardinality of agent names in one organization can collide on, and it keeps the key short in URLs.

### `ErrInvalidType`

ErrInvalidType is returned for an agent type outside the catalog.

### `ErrLabelRequired`

ErrLabelRequired is returned when a custom agent has no name.

### `ErrLabelNotAllowed`

ErrLabelNotAllowed is returned when a built-in type carries a label.

### `ErrLabelInvalid`

ErrLabelInvalid is returned when a label is too long or carries control characters.

### `BuiltinTypes`

BuiltinTypes lists the non-custom catalog entries in display order.

### `ParseType`

ParseType accepts the wire vocabulary (case-insensitive, trimmed). An empty value is "unassigned" and is reported as ok with an empty Type, so callers can distinguish "omitted" from "wrong".

### `DisplayName`

DisplayName is the catalog's human label for a built-in type, or the custom label itself.

### `NormalizeLabel`

NormalizeLabel folds a custom label for STORAGE and DISPLAY: surrounding whitespace is trimmed, internal whitespace runs collapse to one space, and the result must be 1..MaxLabelRunes printable runes. Casing is preserved so the owner sees the name they typed. Control characters are refused rather than stripped so a pasted secret or prompt fragment cannot pass as a name.

### `Normalize`

Normalize validates an (agent_type, agent_label) pair as a WRITE and returns the canonical type, the display label and the grouping identity. An empty type is the unassigned state and returns three empty strings.

### `Identity`

Identity is the stable grouping key for a classification. Built-in types are their own identity. A custom label is folded with Unicode NFKC and lower-cased before hashing, so visually equivalent spellings group together, and the digest keeps the key opaque and SQL-safe (hex only).

The identity is intentionally NOT organization-qualified: every analytics query is already confined to an organization, and a portable value lets a URL filter survive an organization switch as "no rows" rather than as a different agent.

### `ValidIdentity`

ValidIdentity reports whether a wire value is a well-formed identity (a built-in type name or a custom digest). Used at every read boundary before a value is bound into a query.

### `TypeOfIdentity`

TypeOfIdentity recovers the type from an identity; "" when malformed.
