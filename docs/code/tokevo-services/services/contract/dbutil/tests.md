# tokevo-services/services/contract/dbutil: tests

## dsn_test.go

WithSearchPath's contract has exactly two outcomes — a DSN carrying the requested search_path, or an error — and the assertion this file makes most often is the one the earlier implementation failed: the answer is NEVER the input unchanged.

### `TestWithSearchPathURLForm`

- `name: "sslmode and other query params keep their position",`: ORDER AND ENCODING PRESERVED. url.Values.Encode() would sort these alphabetically and re-escape every value; the rewrite touches only the `options` segment, so an unrelated parameter comes back byte-identical and in its original position.
- `name:   "an option value carrying an escaped space stays one token",`: An escaped space inside an option value is one token to the backend's own splitter, so it must be one token here too. Splitting on plain whitespace would re-emit `my\ app` as two broken options.
- `name: "the scheme is matched case-insensitively",`: url.URL.String() normalizes the scheme to lower case, which is semantically identical for libpq and pgx alike.

### `TestWithSearchPathKeywordForm`

TestWithSearchPathKeywordForm is the whole reason the signature changed. Every DSN here was returned UNTOUCHED by the previous implementation — reported as a success, and bound to nothing.

- `name: "a quoted value with a space and an escaped quote is preserved verbatim",`: The password's quoting, its embedded space and its escaped quote are re-emitted from the SOURCE text rather than re-serialized, so a caller's own quoting choice is never second-guessed.
- `name: "with a duplicate options keyword the last one is the one merged",`: libpq takes the LAST options keyword, so that is the one merged into. Rewriting the earlier (already dead) one would change which value wins.

### `TestWithSearchPathRefuses`

TestWithSearchPathRefuses pins the refusals. Each of these used to be a SUCCESS returning the DSN unchanged, which is the shape that put unqualified DDL into `public` while the boot log said nothing.

### `TestWithSearchPathNeverLeaksTheDSN`

TestWithSearchPathNeverLeaksTheDSN: the error text is read by whatever logs a boot failure, and a DSN is a credential.

### `TestLongestAllowedSchemaIsAccepted`

TestMixedCaseSchemaIsQuoted is the reason the option double-quotes the identifier at all.

PgIdentRE admits uppercase and the migration runners create the schema quoted (case-preserving), so an unquoted `search_path=Billing_X` is down-folded by the backend to `billing_x` — a schema that exists, is fully migrated, and is invisible to every unqualified query in the process. TestLongestAllowedSchemaIsAccepted is the boundary the refusal above pins from the other side: 63 bytes is the longest identifier PostgreSQL keeps intact, so it must be allowed rather than rejected off-by-one.

### `TestMalformedURLDSNDoesNotDiscloseCredentials`

TestMalformedURLDSNDoesNotDiscloseCredentials pins the sanitized error: Go's \*url.Error embeds the whole input URL — password included — in its Error() string, and a DSN is a credential. The parse failure may travel; the DSN may not.
