# tokevo-services/services/core/internal/infra/notifymail

## smtp.go

Package notifymail sends notification email (budget alerts today) through a configured SMTP server. It owns transport only; what to send and to whom is the domain's decision. The transport rules mirror auth's invitation mailer: STARTTLS whenever the server offers it, required unless explicitly relaxed, and credentials only over TLS.

### `New`

New returns nil, nil when no host is configured: email is off and the dispatcher records deliveries as skipped.

### `Sender.Send`

- `_ = client.Quit()`: DATA acknowledgement confirms acceptance; quitting cannot undo it.
