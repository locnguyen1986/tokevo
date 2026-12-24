# tokevo-services/services/core/internal/domain/people/orgdomain

## normalize.go

### `publicProviders`

publicProviders are consumer mailbox domains. Nobody can prove control of them, and claiming one would sweep strangers into an organization, so they are refused before any DNS check.

### `IsPublicProvider`

IsPublicProvider reports whether domain is a consumer mailbox provider.

### `Normalize`

Normalize lower-cases and validates a domain the way it is stored: no scheme, no '@', no trailing dot, at least two labels, LDH labels of at most 63 characters, at most 253 in total, and not an IP address. An address such as "ops@acme.com" is accepted and reduced to its domain, because that is what people paste.

## orgdomain.go

Package orgdomain owns an organization's verified email domains: the proof that an organization controls a domain before anything trusts that domain on its behalf. Email-domain auto-join reads only verified rows with auto_join set (organizationrepo.ListOrganizationsByEmailDomain), so an organization can no longer enroll the users of a domain it merely typed in.

Proof is a DNS TXT record: `_tokevo-verification.<domain>` (or the domain apex) carrying `tokevo-domain-verification=<token>`. A verified domain belongs to one organization at a time (a partial unique index), and is re-checked periodically; a record that stays missing past the grace period returns the domain to pending and stops auto-join. Members already enrolled are kept either way: removing or losing a domain never removes anyone.

### `MethodLegacy`

MethodLegacy marks a domain carried over from the earlier-schema allow-list. It was never proven; it is trusted because a platform operator or the org had set it before verification existed. Proving it by DNS turns it into dns_txt.

### `RecordLabel`

RecordLabel is the label the TXT record lives under.

### `RecordPrefix`

RecordPrefix prefixes the token inside the TXT value.

### `Domain`

Domain is one organization's claim on one email domain.

### `Domain.Verified`

Verified reports whether the claim is proven (or carried over).

### `Domain.RecordName`

RecordName is the DNS name the org publishes the TXT record under.

### `Domain.RecordValue`

RecordValue is the TXT value that proves the claim.

### `Store`

Store persists domain claims. Implementations must map a violation of the one-verified-owner index to ErrClaimed and of (organization, domain) uniqueness to ErrExists.

### `Store.RecordDomainCheck`

RecordDomainCheck and UnverifyDomain write only while the row's last_checked_at still equals observed (the value the lookup started from) and report whether they did, so a stale result is discarded.

### `Store.WithOrganizationDomainLock`

WithOrganizationDomainLock runs fn in a transaction holding an exclusive per-organization lock. Removal, revocation and SSO saves take it, so none of them acts on a verified-domain set another is changing.

### `OrganizationReader`

OrganizationReader answers the eligibility questions about the owning org.

### `OrganizationReader.DomainClaimEligible`

DomainClaimEligible reports whether the organization exists, is not archived and is not a personal account.

### `DomainReleaser`

DomainReleaser drops a domain from everything else that trusts it for the organization (its SSO connection) before the domain stops being verified.

### `Resolver`

Resolver is the slice of net.Resolver verification needs.

### `NewResolver`

NewResolver returns the system resolver, or one that sends every query to server (host:port) when it is set — for split-horizon deployments and local stacks that serve test zones.

## service.go

### `DefaultFailureGrace`

DefaultFailureGrace is how long a verified domain's record may stay missing before the domain returns to pending. DNS edits and provider outages are routine; three days covers a weekend.

### `Service`

Service manages an organization's domain claims.

### `Service.SetDomainReleaser`

SetDomainReleaser wires the SSO side; nil leaves domains unshared.

### `NewService`

NewService builds the service. failureGrace \<= 0 uses DefaultFailureGrace.

### `Service.List`

List returns the organization's claims, verified first.

### `Service.Add`

Add records a pending claim and its verification token. It refuses public mailbox providers, personal or archived organizations, and domains another organization has already verified.

### `Service.Verify`

Verify looks the TXT record up now. A found record verifies the claim (ErrClaimed if another organization won the race). A missing one is recorded on the row and returned as ErrDNSMismatch or ErrDNSUnavailable with the row, so the caller can show what was checked. On a DNS-verified claim a failed check counts toward the grace period exactly like a scheduled one, so checking by hand can never postpone the loss of verification.

### `Service.SetAutoJoin`

SetAutoJoin switches email-domain auto-join for a verified claim.

### `Service.Remove`

Remove deletes the claim, after releasing it from the organization's SSO connection. Members it enrolled keep their membership. It holds the organization's domain lock, so an SSO save cannot re-attach the domain between the release and the delete.

### `Service.WithDomainLock`

WithDomainLock runs fn holding the organization's domain lock — the lock Remove and un-verification take — so a caller that reads the verified domains and acts on them (an SSO save) sees no domain disappear meanwhile.

### `RecheckStats`

RecheckStats summarizes one re-verification pass.

### `Service.RecheckDue`

RecheckDue re-verifies up to limit DNS-proven domains not checked since interval ago. A failure starts (or continues) the grace clock; one that outlasts the grace returns the domain to pending and turns auto-join off.

- `}`: values not listed above need no handling here

### `Service.applyFailure`

applyFailure records a failed lookup on a claim. A pending or legacy claim only stores the error. A DNS-verified claim starts or continues its grace clock and, once the clock passes the grace, returns to pending. Every write is conditional on the row still having the last_checked_at this lookup started from, so a lookup that finishes after a newer check — a successful re-verification in particular — changes nothing (failureStale).

### `Service.revoke`

revoke returns a DNS-verified claim to pending under the organization's domain lock. SSO stops trusting the domain first; if that cannot be done now, the claim stays verified with the failure recorded and is retried.

- `return nil`: removed, already pending, or checked again since

### `Service.lookup`

lookup checks the dedicated label first, then the apex. A definitive "no such record" on both is ErrDNSMismatch; anything else is ErrDNSUnavailable.

- `records, err := s.resolver.LookupTXT(lctx, name+".")`: Fully qualified: a relative name would also be tried under the resolver's search domains, and a server refusing those turns a plain "no such record" into a lookup failure.
