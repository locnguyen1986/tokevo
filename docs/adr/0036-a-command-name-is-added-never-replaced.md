# ADR-0036 — A command name is added, never replaced

> **Status:** IMPLEMENTED
> **Date:** 2026-12-28
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0012](0012-one-command-setup.md)

## Context

Companies want their people to type their own name: `acme launch claude` in place of `tokevo launch claude`. Documentation, scripts, agents and the updater all use `tokevo`, and the name of the program already chooses its environment (`tokevo-dev`, `tokevo-stag`).

## Decision

1. The program stays installed as `tokevo`. A name of your own is a second way to start the same program: a link next to it on macOS and Linux, a small script on Windows. It changes no setting, sign-in or environment.
2. One command makes it, `tokevo alias <name>`, and the installers call that command.
3. A deployment has one name. A platform administrator with `admin.settings.manage` sets it on the setup page, or the operator sets `TOKEVO_CORE_CLI_COMMAND`. `/v1/auth-config` publishes it, and the setup page puts it in the command people paste.
4. A name has 2 to 24 letters, digits or dashes. Names of shell words, common tools and coding agents are refused. On the computer itself, a name that already runs another program is refused too.
5. A server never adds a name to a computer by itself. A person runs the install command or `tokevo alias`.

## Consequences

- An update, a removal and every document keep working with any name.
- Pages that do not show an install command keep saying `tokevo`, because that name is always there.
- Changing the name later does not remove the old one from computers that have it.

## Alternatives considered

- **Rename the program.** Rejected: updates, scripts and support would need to know each company's name.
- **A shell alias.** Rejected: it works in one shell only, and not in scripts.
- **Add the name at sign-in.** Rejected: a server would choose what a command on someone's computer is called.
