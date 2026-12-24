# tokevo-services/services/auth/internal/infrastructure/invitemail

## account.go

The account emails of the email-and-password sign-in. Each implements part of application.AccountMailer.

Links carry their signed token in the URL FRAGMENT, not the query string. Browsers never send a fragment to a server, so the token stays out of access logs, proxies and Referer headers; the page reads it client-side and POSTs it to the auth service.

### `Sender.SendEmailVerification`

SendEmailVerification sends the "confirm your email" link.

### `Sender.SendPasswordReset`

SendPasswordReset sends the reset link.

### `Sender.SendAccountExists`

SendAccountExists answers a sign-up for an address that already has an account, so the sign-up form itself never has to reveal that.

### `Sender.SendLoginCode`

SendLoginCode sends a one-time sign-in code and link. Both stop working after one use or 10 minutes, and asking again replaces them.

### `displayName`

displayName renders the empty name html/template produces for "Hello," (no trailing name) the same way greeting() does for the plain-text body.

## smtp.go

Package invitemail delivers this service's email through a configured SMTP server: organization invitations, and the account emails of the email-and-password sign-in (confirmation, password reset). It owns transport and message formatting; invitation and account lifecycle remain in application.

### `Sender.sendMultipart`

sendMultipart builds one multipart/alternative message (plain text first, per RFC 2046's least-to-most-preferred ordering, then HTML) and delivers it. Shared by every email this service sends.

### `Sender.deliver`

deliver sends one prepared RFC 5322 message to recipient over the configured SMTP server. It is shared by every email this service sends.

- `_ = client.Quit()`: DATA acknowledgement confirms acceptance by the configured mail server; quitting the connection cannot undo it and must not trigger another send.

## templates.go

### `buttonFields`

The HTML half of every account/invitation email. html/template escapes every non-template.HTML value by context, so a hostile organization name, email address or display name cannot inject markup: only the fixed markup written in these template strings is ever treated as trusted.

Table layout and inline styles only: most mail clients strip \<style> blocks and ignore @font-face, so this must render correctly without either. No remote images — a logo would be blocked by default in most inboxes and would leak open-tracking information we do not want anyway.

### `renderHTML`

renderHTML executes the named body template with data, then wraps the result in the shared shell. The body's own output is produced by html/template from the same escaping rules, so passing it to the shell as template.HTML does not reopen any injection: it was never attacker data to begin with, only its already-escaped rendering.
