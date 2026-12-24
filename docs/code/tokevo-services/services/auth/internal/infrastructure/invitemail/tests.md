# tokevo-services/services/auth/internal/infrastructure/invitemail: tests

## account_test.go

### `TestAccountMailSendsBothPartsForEveryFlow`

- `wantAll []string`: substrings that must appear in both parts

### `TestAccountMailEscapesHostileName`

TestAccountMailEscapesHostileName is the security regression test: a display name is caller-supplied (whatever a user typed as their own name), and must never be able to inject markup into the HTML part.

## smtp_test.go

### `localSMTPSink`

localSMTPSink starts a minimal, single-message SMTP fixture on 127.0.0.1 and returns the configured Sender plus a channel receiving each raw message its DATA command carries. Shared by every test in this package that needs to inspect what actually gets sent over the wire.

### `mailParts`

mailParts is the two decoded bodies of a multipart/alternative message this package sent, plus its headers.

### `TestInvitationSMTPEscapesHostileOrganizationName`

TestInvitationSMTPEscapesHostileOrganizationName is the actual regression test for the thing that matters: a prior version of this package only ever sent plain text, so an organization name could contain anything without consequence. The HTML part must html-escape it instead of rendering it as markup.
