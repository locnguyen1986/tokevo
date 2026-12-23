# tokevo-services/services/contract/dbutil

## dsn.go

Package dbutil provides shared helpers for wiring Postgres connections across the Tokevo service binaries (core, auth, billing).

The single mechanism every service uses to scope SQL to a configured schema is to inject a `search_path` runtime option into the DSN before opening the connection. Once the connection is bound to the target schema, unqualified table references resolve correctly without per-query schema interpolation. Migration files use the {{SCHEMA}} placeholder for explicit schema references (CREATE SCHEMA, DROP SCHEMA, SET search_path) and are otherwise schema-agnostic.

\# Why this file refuses rather than degrades

The first version of [WithSearchPath] returned the DSN UNCHANGED whenever it could not do its job — an empty schema, a DSN it could not parse, a keyword-form connection string. Every caller then opened a connection that looked configured and was not: unqualified DDL landed in `public`, unqualified reads found the wrong rows or none, and the service reported itself healthy throughout. For a service whose schema holds customer money that is the worst available failure mode, because the symptom appears in the data rather than at the boundary.

So the contract is now: either the returned DSN carries the requested `search_path`, or there is an error. There is no third answer, and in particular there is no answer that is byte-identical to the input.

the options string itself

### `PgIdentRE`

PgIdentRE matches an unquoted Postgres identifier (letter/underscore then letters/digits/underscores). [WithSearchPath] validates the schema against it and refuses anything else, so no caller has to remember to.

### `urlSchemes`

urlSchemes are the two DSN schemes libpq (and therefore pgx and lib/pq) accept in URL form. Anything else with a scheme is a different protocol and is refused rather than guessed at.

### `MaxIdentifierBytes`

MaxIdentifierBytes is PostgreSQL's NAMEDATALEN-1: the longest identifier the server stores without truncating it.

### `WithSearchPath`

WithSearchPath returns dsn with a Postgres `search_path` runtime option set to `"<schema>",public`, or an error.

Both DSN forms are understood, because both are in use across the fleet and the earlier URL-only implementation silently passed keyword-form DSNs through untouched:

- URL form: `postgres://user:pass@host:5432/db?sslmode=disable`. The `options` query parameter is added, or merged into if it already exists; every other parameter keeps its position and its original encoding, so a percent-encoded password or an exotic parameter value survives verbatim.
- keyword form: `host=db user=u password='p a\'ss' dbname=d`, parsed with libpq's own grammar (single-quoted values, backslash escapes, optional whitespace around `=`). Untouched pairs are re-emitted as their EXACT source text rather than re-serialized, so no quoting decision of the caller's is second-guessed.

A pre-existing `search_path` is REPLACED rather than appended to: the caller controls the resolved schema authoritatively, and two `-c search_path=` options would leave the answer to whichever the backend applied last.

The schema is validated against [PgIdentRE] and then DOUBLE-QUOTED in the option. The quoting is not decoration: `PgIdentRE` admits uppercase, the migration runners create the schema quoted (and therefore case-preserving), and an unquoted `search_path=Billing_X` is down-folded by the backend to `billing_x` — a schema that exists, is migrated, and is invisible to every unqualified query.

- `return "", fmt.Errorf(`: Named rather than sanitized. A schema that is not an identifier is a configuration error, and quietly repairing it would bind the connection to a schema nobody configured.
- `return "", fmt.Errorf(`: PostgreSQL TRUNCATES an identifier at NAMEDATALEN-1 rather than refusing it, which is the worst of the three possible behaviours here: `CREATE SCHEMA` would silently make a 63-byte schema, this option would silently bind to it, and any check comparing the CONFIGURED name against `pg_namespace.nspname` would disagree forever — billing's readiness probe does exactly that, so the service would migrate successfully and never report ready. Two configured schemas sharing a 63-byte prefix would also collapse onto one. The regex is ASCII-only, so bytes and characters coincide.

### `urlWithOptions`

urlWithOptions rewrites ONLY the `options` query parameter.

It works on the raw query string rather than through url.Values, and that is deliberate: url.Values.Encode() sorts the parameters and re-escapes every value, so a DSN carrying a parameter this package knows nothing about would come back reordered and re-encoded. Here every segment the function does not own is copied through byte-for-byte.

- `var uerr *url.Error`: The error names the parse failure but NEVER wraps it: a DSN is a credential, and Go's \*url.Error embeds the whole input URL — password included — in its Error() string, so %w here would hand the secret to every boot log that prints the failure. Only the inner cause travels, and only after the URL wrapper is stripped.

### `escapeOption`

escapeOption percent-encodes an options value with spaces as %20. libpq, and pgx since v5.13, read '+' in a URI query literally, so url.QueryEscape's '+' for a space would arrive as part of the option name ("+search_path").

### `keywordPair`

keywordPair is one `keyword = value` of a libpq connection string, with the EXACT source text it came from.

`raw` is what gets re-emitted for every pair this package does not own. Losing it — by re-serializing from the decoded value — would rewrite the caller's quoting, and a password like `p a'ss` would come back quoted differently than it went in. Equivalent is not the same as unchanged, and a connection string is not the place to find out which one libpq agrees with.

### `keywordWithOptions`

keywordWithOptions adds or merges the `options` keyword of a libpq connection string.

A DUPLICATE `options` keyword is not an error: libpq takes the last one, so this merges into the last one and leaves the earlier — already dead — pairs alone. Rewriting them would change which value wins.

### `parseKeywordDSN`

parseKeywordDSN parses a libpq keyword/value connection string.

The grammar is libpq's `conninfo_parse`: whitespace-separated `keyword = value` pairs, optional whitespace around `=`, values either bare (terminated by whitespace) or single-quoted, and a backslash inside a value escaping the next character in both forms. Anything that does not fit is an ERROR — this function is the reason a malformed DSN is reported at the boundary instead of becoming a connection bound to `public`.

### `parseKeywordValue`

parseKeywordValue reads one value and returns it decoded plus the offset just past it.

### `quoteKeywordValue`

quoteKeywordValue renders a value so libpq reads back exactly what was passed.

The `options` value always contains a space (`-c search_path=…`), so it is always quoted in practice; the general form is here because a value that contained a quote or a backslash and was emitted bare would truncate the DSN at that byte rather than fail.

### `mergeOptions`

mergeOptions drops any pre-existing `search_path` option and appends ours.

### `stripSearchPathOption`

stripSearchPathOption removes any `-c search_path=…` token from a PostgreSQL `options` connection-parameter string while preserving every other `-c key=value` it carries.

The tokenizer is BACKSLASH-AWARE because the backend's own splitter is: inside `options`, `\ ` is a literal space, so `-c statement_timeout=5000` and `-c application_name=my\ app` are one token each and two respectively. Splitting on plain whitespace would tear the second one in half and re-emit it as two broken options.

### `optionTokens`

optionTokens splits an `options` value on UNESCAPED whitespace, keeping each token's escapes intact so it can be re-emitted verbatim.

### `hasAnyScheme`

hasAnyScheme reports whether the DSN opens with `<scheme>://`, which is how a mysql:// or a redis:// DSN gets a named refusal instead of being fed to the keyword parser and reported as malformed.

## text.go

### `EscapeLike`

EscapeLike escapes LIKE metacharacters so s matches literally under PostgreSQL's default backslash escape.

### `TruncateText`

TruncateText returns s as text PostgreSQL accepts, in at most maxBytes bytes: invalid UTF-8 and NUL bytes are removed and a character is never split.
