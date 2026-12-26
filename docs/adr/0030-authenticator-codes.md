# ADR-0030 — An authenticator code confirms a password that Tokevo checks

> **Status:** IMPLEMENTED
> **Date:** 2026-12-25
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0026](0026-an-administrators-invitation-creates-the-account.md) · [auth.md](../../tokevo-services/docs/architecture/auth.md#authenticator-codes) · [customer guide](../../tokevo-docs/content/docs/getting-started/authenticator.mdx)

## Context

Tokevo Lite checks passwords itself. There is no identity provider behind it that could ask for a second factor, and its first account administers the whole deployment. With Keycloak, or with a company's own provider, that provider already asks for one.

## Decision

A person can add an authenticator app to an account whose password Tokevo checks. Sign-in then takes two steps: a correct password returns a challenge, and a code from the app completes it.

- **Standard codes.** RFC 6238 with SHA-1, 6 digits and 30 seconds, which every authenticator app supports. One step on each side is accepted, for clocks that differ.
- **Optional, and required on demand.** Everyone may turn it on. The platform setting `admin_second_factor` requires it of platform administrators. One who has none is taken to the set-up after the password, with a token that can do nothing else.
- **Ten recovery codes,** each valid once, shown once.
- **Two ways back.** A platform administrator resets the authenticator of another person in the console. The operator of the host resets anyone's with `tokevo-lite user reset-second-factor`.
- **One limit.** A wrong code counts as a wrong password: same rate limits, same count of failures, same lock.

## Invariants

1. A correct password MUST NOT return a session while the account has a confirmed authenticator, or while the setting requires one of it.
2. A challenge MUST NOT work as an access token. A set-up token MUST only enrol, and MUST NOT replace a confirmed authenticator.
3. A time step MUST be accepted at most once for each account, and a recovery code at most once.
4. The secret MUST be stored encrypted and recovery codes as keyed hashes. Neither MUST be returned after the set-up.
5. Changing or resetting the password MUST NOT remove the authenticator, and MUST end every open challenge.
6. Turning it off MUST take the password and a code, and MUST be refused while the setting requires it. A reset by someone else MUST be in the audit log with the person who did it.
7. When the authenticator or the setting cannot be read, the sign-in MUST be refused as an outage.

## Consequences

- The setting applies from the next password sign-in. Sessions that exist go on until they end or are revoked.
- Someone who knows an administrator's password can set up the authenticator first, if the administrator has none when the setting is turned on. Administrators should set one up before.
- Commands that sign in with the administrator's password stop at the code. `tokevo admin` then asks for `TOKEVO_ADMIN_TOKEN`.
- Sign-in through Google, a company's provider or Keycloak is not affected: that provider decides. Linking a Google account by password takes the code too.
- A new encryption secret makes stored authenticators unreadable, as it does stored provider keys. The command on the host still removes them.

## Alternatives considered

- **Passkeys.** Better against phishing, but they are bound to one domain name, and many installs are reached by address or by `localhost`. They can be added next to this.
- **A code by email.** Rejected: Lite sends no email by default.
- **A session that lasts only until the code is entered.** Rejected: every route would have to know that such a session is worth less.
- **Require it of everyone.** Left for later: organizations with their own provider already can.
