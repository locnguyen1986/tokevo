package billing

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type StatusPolicy struct {
	ActivationTTL time.Duration
	LeaseTTL      time.Duration

	PeerClockSkew    time.Duration
	PeerLeaseCeiling time.Duration

	PeerDeliveryAllowance time.Duration
}

const (
	DefaultActivationTTL = 90 * time.Second
	DefaultLeaseTTL      = 30 * time.Second

	DefaultPeerClockSkew         = time.Minute
	DefaultPeerLeaseCeiling      = 30 * time.Second
	DefaultPeerDeliveryAllowance = 5 * time.Second
)

func DefaultStatusPolicy() StatusPolicy {
	return StatusPolicy{
		ActivationTTL:         DefaultActivationTTL,
		LeaseTTL:              DefaultLeaseTTL,
		PeerClockSkew:         DefaultPeerClockSkew,
		PeerLeaseCeiling:      DefaultPeerLeaseCeiling,
		PeerDeliveryAllowance: DefaultPeerDeliveryAllowance,
	}
}

func (p StatusPolicy) Validate() error {
	if p.ActivationTTL <= 0 {
		return errors.New(
			"billing activation TTL must be positive: core refuses an activation entry with no " +
				"usable valid_until, and an entry that arrives expired is not a cache entry (r4-1)")
	}
	if p.LeaseTTL <= 0 {
		return errors.New(
			"billing status-lease TTL must be positive: a lease with no lifetime admits nothing, " +
				"and issuing one would refuse every free request rather than say so at boot (AZ-33)")
	}
	if p.PeerClockSkew <= 0 || p.PeerLeaseCeiling <= 0 {
		return errors.New(
			"the consumer's clock-skew allowance and lease ceiling must both be positive: they are " +
				"what the activation and lease TTLs are checked against, and a zero bound checks " +
				"nothing at all")
	}
	if p.PeerDeliveryAllowance < 0 {
		return errors.New(
			"the peer delivery allowance must not be negative: it is how much of an entry's life " +
				"is assumed already spent by the time the consumer evaluates it, and a negative " +
				"one would credit the entry with time it never had")
	}
	if p.LeaseTTL > p.ActivationTTL {
		return fmt.Errorf(
			"billing status-lease TTL (%s) exceeds the activation TTL (%s); AZ-35 forbids a lease "+
				"that outlives the activation entry it was issued alongside, because a lease still "+
				"valid after the entry has expired is the stale-SHADOW window two-phase activation "+
				"closes", p.LeaseTTL, p.ActivationTTL)
	}
	if p.ActivationTTL <= p.PeerClockSkew ||
		p.ActivationTTL-p.PeerClockSkew <= p.PeerDeliveryAllowance {
		return fmt.Errorf(
			"billing activation TTL (%s) does not exceed the consumer's clock-skew allowance (%s) "+
				"plus the delivery allowance (%s); core refuses an entry whose valid_until is "+
				"already inside that window by the time it evaluates it, so EVERY status read this "+
				"service serves would be refused on arrival and both the paid and the free path "+
				"would 503", p.ActivationTTL, p.PeerClockSkew, p.PeerDeliveryAllowance)
	}
	if p.LeaseTTL > p.PeerLeaseCeiling {
		return fmt.Errorf(
			"billing status-lease TTL (%s) exceeds the consumer's AZ-35 ceiling (%s); core refuses "+
				"a longer lease, so no free-model request would ever be admitted",
			p.LeaseTTL, p.PeerLeaseCeiling)
	}
	if gap := p.ActivationTTL - p.PeerClockSkew; p.LeaseTTL < gap {
		return fmt.Errorf(
			"billing status-lease TTL (%s) is shorter than the consumer's cache-refresh interval "+
				"(%s = activation TTL %s − clock skew %s); core serves the lease out of the same "+
				"cache entry, so free-model requests would be refused 503 for %s of every refresh "+
				"cycle with a healthy billing service",
			p.LeaseTTL, gap, p.ActivationTTL, p.PeerClockSkew, gap-p.LeaseTTL)
	}
	return nil
}

type SubjectStatusSnapshot struct {
	Wallet       Wallet
	SubjectState SubjectState
}

type ActivationAnswer struct {
	Mode       ActivationState
	Epoch      int64
	ValidUntil time.Time
}

type SubjectStatusAnswer struct {
	BillingSubjectID string
	Activation       ActivationAnswer

	Lease         *billingcontract.StatusLease
	LeaseIssuedAt time.Time
	LeaseNotAfter time.Time
	LeaseDeclined string

	LedgerBalance   money.Amount
	Available       money.Amount
	Reserved        money.Amount
	OutstandingDebt money.Amount
}

func ProjectSubjectStatus(subjectID string, snap SubjectStatusSnapshot, policy StatusPolicy, sampledAt time.Time) (SubjectStatusAnswer, error) {
	if err := ValidateSubjectID(subjectID); err != nil {
		return SubjectStatusAnswer{}, err
	}
	sampledAt = sampledAt.UTC()
	now := sampledAt.Truncate(time.Second)
	if snap.SubjectState == SubjectAbsent {
		return SubjectStatusAnswer{}, ErrUnavailable(
			"no lifecycle projection exists for billing subject " + subjectID +
				"; a status read must not assume ACTIVE for a subject billing has never seen")
	}
	mode := snap.Wallet.ActivationState
	if !mode.Valid() {
		return SubjectStatusAnswer{}, ErrUnavailable(
			"billing subject " + subjectID + " carries activation state " + string(mode) +
				", which this build does not know; failing closed rather than defaulting to " +
				"DISABLED, which would silently un-bill an enrolled org")
	}

	validUntil := activationValidUntil(snap.Wallet, policy, now, sampledAt)
	remaining := validUntil.Sub(now)
	if remaining <= policy.PeerClockSkew || remaining-policy.PeerClockSkew <= policy.PeerDeliveryAllowance {
		return SubjectStatusAnswer{}, ErrUnavailable(
			"billing subject " + subjectID + " cannot be issued a usable activation entry: its " +
				"expiry " + validUntil.UTC().Format(time.RFC3339) + " leaves " +
				remaining.String() + ", which does not clear the consumer's " +
				policy.PeerClockSkew.String() + " clock-skew allowance plus the " +
				policy.PeerDeliveryAllowance.String() + " this answer is assumed to spend in " +
				"flight" + scheduledCutoverDetail(snap.Wallet) +
				"; r4-1 requires a cutover's effective_at to be set beyond the maximum cache " +
				"lifetime plus that allowance, and an entry the consumer refuses on arrival is " +
				"not a cache entry")
	}

	available, err := snap.Wallet.Available()
	if err != nil {
		return SubjectStatusAnswer{}, ErrInternal("compute available", err)
	}
	reserved, err := snap.Wallet.Reserved()
	if err != nil {
		return SubjectStatusAnswer{}, ErrInternal("compute reserved", err)
	}

	out := SubjectStatusAnswer{
		BillingSubjectID: subjectID,
		Activation: ActivationAnswer{
			Mode:       mode,
			Epoch:      snap.Wallet.ActivationEpoch,
			ValidUntil: validUntil,
		},
		LedgerBalance:   snap.Wallet.LedgerBalance,
		Available:       available,
		Reserved:        reserved,
		OutstandingDebt: snap.Wallet.OutstandingDebt,
	}

	lease, issued, notAfter, ok, declined := issueStatusLease(subjectID, snap, policy, now, validUntil)
	if ok {
		out.Lease = &lease
		out.LeaseIssuedAt = issued
		out.LeaseNotAfter = notAfter
	} else if declined != "" {
		out.LeaseDeclined = declined
	}
	return out, nil
}

func scheduledCutoverDetail(w Wallet) string {
	if w.ActivationEffectiveAt == nil {
		return ""
	}
	return ", scheduled cutover at " + w.ActivationEffectiveAt.UTC().Format(time.RFC3339)
}

func activationValidUntil(w Wallet, policy StatusPolicy, anchor, sampledAt time.Time) time.Time {
	validUntil := anchor.Add(policy.ActivationTTL)
	if w.ActivationEffectiveAt == nil {
		return validUntil
	}
	effective := w.ActivationEffectiveAt.UTC()
	if !effective.After(sampledAt) {
		return validUntil
	}
	if clamped := effective.Truncate(time.Second); clamped.Before(validUntil) {
		return clamped
	}
	return validUntil
}

func issueStatusLease(
	subjectID string,
	snap SubjectStatusSnapshot,
	policy StatusPolicy,
	now time.Time,
	activationValidUntil time.Time,
) (billingcontract.StatusLease, time.Time, time.Time, bool, string) {
	if !snap.SubjectState.AdmitsFree() {
		return billingcontract.StatusLease{}, time.Time{}, time.Time{}, false, ""
	}
	if snap.Wallet.Tombstoned() {
		return billingcontract.StatusLease{}, time.Time{}, time.Time{}, false, ""
	}

	issued := now
	notAfter := issued.Add(policy.LeaseTTL)
	if notAfter.After(activationValidUntil) {
		notAfter = activationValidUntil
	}
	if !notAfter.After(issued) {
		return billingcontract.StatusLease{}, time.Time{}, time.Time{}, false, ""
	}

	lease := billingcontract.StatusLease{
		LeaseID:          leaseIDFor(subjectID, snap.Wallet, issued),
		BillingSubjectID: subjectID,
		Status:           snap.Wallet.AdmissionStatus(),
		FreezeEpoch:      snap.Wallet.FreezeEpoch,
		IssuedAtUnix:     issued.Unix(),
		NotAfterUnix:     notAfter.Unix(),
	}
	bound := int64(policy.PeerLeaseCeiling / time.Second)
	if problem, ok := lease.ValidateLeaseBound(bound, bound); !ok {
		return billingcontract.StatusLease{}, time.Time{}, time.Time{}, false, problem
	}
	return lease, issued, notAfter, true, ""
}

func leaseIDFor(subjectID string, w Wallet, issued time.Time) string {
	h := sha256.New()
	for _, part := range []string{
		subjectID,
		strconv.FormatInt(w.Version, 10),
		strconv.FormatInt(w.FreezeEpoch, 10),
		strconv.FormatInt(w.ActivationEpoch, 10),
		strconv.FormatInt(issued.Unix(), 10),
	} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return "lease_" + hex.EncodeToString(h.Sum(nil)[:16])
}

func (s ActivationState) Valid() bool {
	for _, known := range AllActivationStates() {
		if s == known {
			return true
		}
	}
	return false
}
