# ADR-0010 — One access store, with a wall between platform and organizations

> **Status:** IMPLEMENTED
> **Date:** 2026-12-23 (recorded from the code and documentation; the decision is older)
> **Supersedes / Superseded by:** —
> **Related:** [RBAC](../../tokevo-services/docs/architecture/rbac.md) · [Ownership of access data](../../tokevo-services/docs/architecture/auth-single-source-of-truth.md)

## Context

When several services decide access, they disagree. When operators can read every tenant by default, one stolen operator account exposes everyone.

## Decision

Auth is the only store and engine for roles. Other services use the gateway token's claims or a snapshot read from auth. Scopes are `platform`, `org` and `team`. Roles are fixed: owner, admin, member, and `billing_admin` for organizations. Checks name a permission, never a role. A platform role never satisfies an organization check. An operator who must act inside an organization uses impersonation, which is off by default and audited.

## Invariants

1. No service except auth MUST store role assignments.
2. The wall MUST NOT have a setting that turns it off.
3. Every scope MUST keep an owner; a change that would remove the last one returns `409 owner_floor`.
4. A gated route MUST name its permission in both core and the gateway's route table.
5. Interface checks MUST NOT be the only check.

## Consequences

- Customers can trust that operators do not see their data by default.
- Support work needs an explicit, recorded step.
- Custom roles are refused (`role_model_frozen`).

## Alternatives considered

- **Custom roles per organization.** Rejected: every check and both apps rely on a known set of roles. `billing_admin` covers delegated billing.
- **Superusers who pass every check.** Rejected: it defeats isolation.
