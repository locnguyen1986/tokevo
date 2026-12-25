# ADR-0026 — A platform administrator's invitation creates the account

> **Status:** IMPLEMENTED
> **Date:** 2026-12-25
> **Supersedes / Superseded by:** —
> **Related:** [auth.md](../../tokevo-services/docs/architecture/auth.md) · [ADR-0014](0014-billing-is-a-switch.md)

## Context

A default Tokevo Lite install signs people in with a password and has no sign-up, email or identity provider. The setup page says "Invite your people", but an invited person had no account and no way to get one: an administrator had to create each account in a terminal and hand over its password.

## Decision

On an install with local passwords, the link of an invitation that **a platform owner or administrator** sent lets the invited person choose a name and a password. Tokevo then creates the account for the invited address, signs the person in, and accepts the invitation: one form.

A platform administrator can already create a local account for any address, so the link gives nobody a new power. An organization's own administrator cannot do that, so their invitation of an unknown address answers "ask the administrator of this Tokevo".

## Invariants

1. The link MUST create an account only for the address in the invitation, and only when no account has it.
2. The person who sent the invitation MUST be a live platform owner or administrator **when the link is used**, not only when it was sent.
3. A link MUST NOT set or change the password of an account that exists.
4. A used, expired or revoked invitation MUST NOT create an account.
5. The new account MUST get no platform role beyond Member.

## Consequences

- Whoever holds the link can take the account, as with a password-reset link. Send it to the person only. It ends when it is used, revoked or expired.
- The address counts as verified because the administrator vouches for it, as with an account created in the terminal.
- Installs with Keycloak or Google sign-in do not change.

## Alternatives considered

- **Open sign-up on Lite.** Rejected: anyone who reaches the address could make an account.
- **Let every organization administrator do it.** Rejected: they could claim an internal or administrator address, and with it more than their organization.
- **A generated password in the invitation.** Rejected: it travels in chat and is rarely changed.
