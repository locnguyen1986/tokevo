package billing

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingoutbox"
)

type SubjectSnapshotSource interface {
	Snapshot(ctx context.Context, billingSubjectID string) (SubjectSnapshot, error)
}

type ModeCeiling string

const (
	CeilingDisabled ModeCeiling = "DISABLED"

	CeilingShadow ModeCeiling = "SHADOW"

	CeilingAuthority ModeCeiling = "AUTHORITY"
)

func (m ModeCeiling) Valid() bool {
	switch m {
	case CeilingDisabled, CeilingShadow, CeilingAuthority:
		return true
	default:
		return false
	}
}

func (m ModeCeiling) apply(reported billingattempt.Mode) billingattempt.Mode {
	switch m {
	case CeilingDisabled:
		return billingattempt.ModeDisabled
	case CeilingShadow:
		switch reported {
		case billingattempt.ModeDisabled:
			return billingattempt.ModeDisabled
		case billingattempt.ModePausedClosed:
			return billingattempt.ModePausedClosed
		default:
			return billingattempt.ModeShadow
		}
	default:
		return reported
	}
}

type CachedActivationSource struct {
	src     SubjectSnapshotSource
	ceiling ModeCeiling
	clock   func() time.Time
	log     zerolog.Logger

	skew time.Duration

	mu           sync.RWMutex
	entries      map[string]cachedActivation
	epochs       map[string]int64
	freezeEpochs map[string]int64

	verifies uint64
	hits     uint64
}

type cachedActivation struct {
	act   billingadmission.Activation
	lease billingadmission.StatusLease
}

var (
	_ billingadmission.ActivationSource    = (*CachedActivationSource)(nil)
	_ billingadmission.SubjectStatusSource = (*CachedActivationSource)(nil)
	_ billingoutbox.DeliveryGate           = (*CachedActivationSource)(nil)
)

func (s *CachedActivationSource) DeliveryEnabled() bool {
	return s != nil && s.ceiling != CeilingDisabled
}

func NewCachedActivationSource(
	src SubjectSnapshotSource,
	ceiling ModeCeiling,
	skew time.Duration,
	log zerolog.Logger,
) (*CachedActivationSource, error) {
	if !ceiling.Valid() {
		return nil, fmt.Errorf("billing: unknown activation ceiling %q; valid values are %s, %s, %s",
			ceiling, CeilingDisabled, CeilingShadow, CeilingAuthority)
	}
	if ceiling != CeilingDisabled && src == nil {
		return nil, fmt.Errorf(
			"billing: activation ceiling %s needs a reachable billing peer "+
				"(TOKEVO_BILLING_URL and TOKEVO_BILLING_SERVICE_TOKEN)", ceiling)
	}
	if skew < 0 {
		skew = -skew
	}
	return &CachedActivationSource{
		src:          src,
		ceiling:      ceiling,
		clock:        time.Now,
		skew:         skew,
		log:          log.With().Str("component", "billing-activation-cache").Logger(),
		entries:      map[string]cachedActivation{},
		epochs:       map[string]int64{},
		freezeEpochs: map[string]int64{},
	}, nil
}

func (s *CachedActivationSource) Ceiling() ModeCeiling {
	if s == nil {
		return CeilingDisabled
	}
	return s.ceiling
}

func (s *CachedActivationSource) Mode() billingattempt.Mode {
	if s == nil {
		return billingattempt.ModeDisabled
	}
	switch s.ceiling {
	case CeilingDisabled:
		return billingattempt.ModeDisabled
	case CeilingShadow:
		return billingattempt.ModeShadow
	default:
		return billingattempt.ModeEnforced
	}
}

func (s *CachedActivationSource) Resolve(ctx context.Context, billingSubjectID string) (billingadmission.Activation, error) {
	if billingSubjectID == "" {
		return billingadmission.Activation{}, fmt.Errorf(
			"billing: cannot resolve activation for an empty billing subject")
	}
	if s.ceiling == CeilingDisabled {
		now := s.clock()
		return billingadmission.Activation{
			Mode:       billingattempt.ModeDisabled,
			Epoch:      0,
			ValidUntil: now.Add(time.Minute),
		}, nil
	}
	entry, err := s.entryFor(ctx, billingSubjectID)
	if err != nil {
		return billingadmission.Activation{}, err
	}
	return entry.act, nil
}

func (s *CachedActivationSource) Status(ctx context.Context, billingSubjectID string) (billingadmission.StatusLease, error) {
	if billingSubjectID == "" {
		return billingadmission.StatusLease{}, fmt.Errorf(
			"billing: cannot read the status of an empty billing subject")
	}
	if s.ceiling == CeilingDisabled {
		return billingadmission.StatusLease{}, billingadmission.ErrNoStatusSource
	}
	entry, err := s.entryFor(ctx, billingSubjectID)
	if err != nil {
		return billingadmission.StatusLease{}, err
	}
	if entry.lease.LeaseID == "" {
		return billingadmission.StatusLease{}, billingadmission.ErrNoStatusSource
	}
	lease := entry.lease
	lease.ActivationValidUntil = entry.act.ValidUntil
	return lease, nil
}

func (s *CachedActivationSource) entryFor(ctx context.Context, subject string) (cachedActivation, error) {
	now := s.clock()

	s.mu.RLock()
	entry, ok := s.entries[subject]
	s.mu.RUnlock()
	if ok && s.usable(entry, now) {
		s.mu.Lock()
		s.hits++
		s.mu.Unlock()
		return entry, nil
	}

	snap, err := s.src.Snapshot(ctx, subject)
	if err != nil {
		return cachedActivation{}, fmt.Errorf(
			"billing: could not verify the activation state of %s past its authority-issued "+
				"valid_until: %w", subject, err)
	}

	reported := snap.Activation
	s.mu.Lock()
	defer s.mu.Unlock()
	s.verifies++

	if highest, seen := s.freezeEpochs[subject]; seen && snap.Lease.LeaseID != "" &&
		snap.Lease.FreezeEpoch < highest {
		return cachedActivation{}, fmt.Errorf(
			"%w: billing issued a status lease for %s at freeze epoch %d and this replica has "+
				"already observed %d; a lower epoch means a freeze, unfreeze or debt crossing has "+
				"invalidated it (AZ-34)",
			billingadmission.ErrBillingUnavailable, subject, snap.Lease.FreezeEpoch, highest)
	}

	if highest, seen := s.epochs[subject]; seen && reported.Epoch < highest {
		return cachedActivation{}, fmt.Errorf(
			"%w: billing reported activation epoch %d for %s and this replica has already "+
				"observed %d; a lower epoch is either a stale read or an unannounced rollback, and "+
				"an attempt admitted under it would carry that epoch forever (AT-2)",
			billingadmission.ErrBillingUnavailable, reported.Epoch, subject, highest)
	}
	capped := s.ceiling.apply(reported.Mode)
	if capped != reported.Mode {
		s.log.Debug().
			Str("billing_subject_id", subject).
			Str("reported_mode", string(reported.Mode)).
			Str("effective_mode", string(capped)).
			Str("ceiling", string(s.ceiling)).
			Msg("activation mode capped by the process-wide ceiling")
	}

	stored := cachedActivation{
		act: billingadmission.Activation{
			Mode:       capped,
			Epoch:      reported.Epoch,
			ValidUntil: reported.ValidUntil,
		},
		lease: snap.Lease,
	}
	if !s.usable(stored, now) {
		return cachedActivation{}, fmt.Errorf(
			"%w: billing issued an activation entry for %s whose valid_until (%s) is already "+
				"past, allowing %s of clock skew",
			billingadmission.ErrBillingUnavailable, subject,
			reported.ValidUntil.UTC().Format(time.RFC3339), s.skew)
	}

	s.epochs[subject] = reported.Epoch
	if stored.lease.LeaseID != "" && stored.lease.FreezeEpoch > s.freezeEpochs[subject] {
		s.freezeEpochs[subject] = stored.lease.FreezeEpoch
	}
	s.entries[subject] = stored
	return stored, nil
}

func (s *CachedActivationSource) usable(entry cachedActivation, now time.Time) bool {
	if entry.act.ValidUntil.IsZero() {
		return false
	}
	return now.Add(s.skew).Before(entry.act.ValidUntil)
}

func (s *CachedActivationSource) Stats() (hits, verifies uint64) {
	if s == nil {
		return 0, 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hits, s.verifies
}

func (s *CachedActivationSource) Invalidate() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.entries = map[string]cachedActivation{}
	s.mu.Unlock()
}
