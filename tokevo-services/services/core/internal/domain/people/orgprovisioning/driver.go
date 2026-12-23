package orgprovisioning

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog"

	"tokevo/contract/billingcontract"
)

type Intent struct {
	Memberships      []OnboardingMembership
	ID               string
	OwnerUserID      uint
	State            billingcontract.ProvisioningState
	Reason           billingcontract.ProvisioningFailureReason
	OrganizationID   uint
	BillingSubjectID string
	DeadlineAt       time.Time
	StateVersion     int64
}

type OnboardingMembership struct {
	ID         uint
	Role       string
	IsPersonal bool
}

type TransitionRequest struct {
	State            billingcontract.ProvisioningState
	Reason           billingcontract.ProvisioningFailureReason
	ExpectedVersion  int64
	OrganizationID   uint
	BillingSubjectID string
}

var (
	ErrIntentNotFound         = errors.New("orgprovisioning: intent not found")
	ErrProvisionerUnavailable = errors.New("orgprovisioning: organization provisioner is not wired")

	ErrOrgIncomplete = errors.New("orgprovisioning: personal org exists but its sync work is incomplete")

	ErrOrgReadFailed          = errors.New("orgprovisioning: could not read core's org row")
	ErrVersionConflict        = errors.New("orgprovisioning: intent was modified concurrently")
	ErrTransitionNotPermitted = errors.New("orgprovisioning: auth refused the transition")
	ErrSubjectDivergence      = errors.New("orgprovisioning: auth reports a different org or billing subject for this intent")
)

type IntentClient interface {
	EnsureIntentForUser(ctx context.Context, userID uint) (Intent, error)
	List(ctx context.Context, state billingcontract.ProvisioningState, limit int) ([]Intent, error)
	Transition(ctx context.Context, id string, req TransitionRequest) (Intent, error)
}

type OrgView struct {
	ID               uint
	BillingSubjectID string
	Archived         bool
}

type OrgProvisioner interface {
	EnsurePersonalOrg(ctx context.Context, intentID string, ownerUserID uint, knownOrgID uint) (OrgView, error)
	OrgByID(ctx context.Context, orgID uint) (view OrgView, found bool, err error)
}

type SyncProbe interface {
	SyncStateFor(ctx context.Context, orgID uint) (pending bool, rejected bool, err error)
}

type SubjectProjection interface {
	Admissible(ctx context.Context, billingSubjectID string) (bool, error)
}

type Stats struct {
	Examined       int
	OrgsCreated    int
	Advanced       int
	Failed         int
	Blocked        int
	Conflicts      int
	Skipped        int
	PermanentDrops int
}

type Driver struct {
	client    IntentClient
	orgs      OrgProvisioner
	sync      SyncProbe
	subjects  SubjectProjection
	batchSize int
	log       zerolog.Logger
	now       func() time.Time
}

func NewDriver(
	client IntentClient,
	orgs OrgProvisioner,
	syncProbe SyncProbe,
	subjects SubjectProjection,
	batchSize int,
	log zerolog.Logger,
) *Driver {
	if batchSize <= 0 {
		batchSize = 25
	}
	return &Driver{
		client:    client,
		orgs:      orgs,
		sync:      syncProbe,
		subjects:  subjects,
		batchSize: batchSize,
		log:       log,
		now:       func() time.Time { return time.Now().UTC() },
	}
}

func (d *Driver) SetClock(now func() time.Time) {
	if d != nil && now != nil {
		d.now = now
	}
}

func (d *Driver) Configured() bool {
	return d != nil && d.client != nil && d.orgs != nil
}

func (d *Driver) RunOnce(ctx context.Context) (Stats, error) {
	stats := Stats{}
	if !d.Configured() {
		return stats, nil
	}
	for _, step := range []struct {
		state  billingcontract.ProvisioningState
		handle func(context.Context, Intent, *Stats) error
	}{
		{billingcontract.ProvisioningRequested, d.handleRequested},
		{billingcontract.ProvisioningCore, d.handleProvisionedCore},
		{billingcontract.ProvisioningBoth, d.handleProvisionedBoth},
	} {
		intents, err := d.client.List(ctx, step.state, d.batchSize)
		if err != nil {
			return stats, fmt.Errorf("orgprovisioning: list %s: %w", step.state, err)
		}
		for _, intent := range intents {
			stats.Examined++
			if err := d.step(ctx, intent, step.handle, &stats); err != nil {
				return stats, err
			}
		}
	}
	return stats, nil
}

func (d *Driver) step(ctx context.Context, intent Intent, handle func(context.Context, Intent, *Stats) error, stats *Stats) error {
	if !intent.DeadlineAt.IsZero() && d.now().After(intent.DeadlineAt) {
		d.log.Warn().
			Str("intent_id", intent.ID).
			Str("state", string(intent.State)).
			Time("deadline_at", intent.DeadlineAt).
			Msg("provisioning intent past its deadline; closing as FAILED(timeout)")
		return d.transition(ctx, intent, TransitionRequest{
			State:           billingcontract.ProvisioningFailed,
			Reason:          billingcontract.ReasonTimeout,
			ExpectedVersion: intent.StateVersion,
		}, stats)
	}
	return handle(ctx, intent, stats)
}

func (d *Driver) handleRequested(ctx context.Context, intent Intent, stats *Stats) error {
	view, created, err := d.ensureOrg(ctx, intent)
	switch {
	case errors.Is(err, ErrOrgReadFailed):
		stats.Skipped++
		d.log.Warn().Err(err).Str("intent_id", intent.ID).
			Msg("could not read core's org row; holding the intent at REQUESTED for the next cycle")
		return nil
	case errors.Is(err, ErrOrgIncomplete):
		stats.Skipped++
		d.log.Warn().Err(err).Str("intent_id", intent.ID).
			Msg("personal org exists but its sync work is incomplete; holding the intent at REQUESTED for the next cycle")
		return nil
	case err != nil:
		d.log.Error().Err(err).Str("intent_id", intent.ID).
			Msg("core org insert failed for provisioning intent")
		return d.transition(ctx, intent, TransitionRequest{
			State:           billingcontract.ProvisioningFailed,
			Reason:          billingcontract.ReasonCoreInsert,
			ExpectedVersion: intent.StateVersion,
		}, stats)
	}
	if created {
		stats.OrgsCreated++
	}
	return d.transition(ctx, intent, TransitionRequest{
		State:            billingcontract.ProvisioningCore,
		ExpectedVersion:  intent.StateVersion,
		OrganizationID:   view.ID,
		BillingSubjectID: view.BillingSubjectID,
	}, stats)
}

func (d *Driver) ensureOrg(ctx context.Context, intent Intent) (OrgView, bool, error) {
	current, err := d.client.EnsureIntentForUser(ctx, intent.OwnerUserID)
	if err != nil {
		return OrgView{}, false, fmt.Errorf("%w: eligibility read: %w", ErrOrgReadFailed, err)
	}
	if current.ID != intent.ID {
		return OrgView{}, false, ErrVersionConflict
	}
	if intent.OrganizationID != 0 {
		if _, found, err := d.orgs.OrgByID(ctx, intent.OrganizationID); err != nil {
			return OrgView{}, false, fmt.Errorf("%w: intent %s, organization %d: %w",
				ErrOrgReadFailed, intent.ID, intent.OrganizationID, err)
		} else if !found {
			return OrgView{}, false, fmt.Errorf("intent %s names organization %d, which core does not have",
				intent.ID, intent.OrganizationID)
		}
	}
	view, err := d.orgs.EnsurePersonalOrg(ctx, intent.ID, intent.OwnerUserID, intent.OrganizationID)
	if err != nil {
		return OrgView{}, false, err
	}
	return view, intent.OrganizationID == 0, nil
}

func (d *Driver) handleProvisionedCore(ctx context.Context, intent Intent, stats *Stats) error {
	view, found, err := d.orgs.OrgByID(ctx, intent.OrganizationID)
	if err != nil {
		return fmt.Errorf("orgprovisioning: read back org %d: %w", intent.OrganizationID, err)
	}
	if !found {
		return d.notAdmissible(ctx, intent, stats, "core organization row is missing")
	}
	if view.BillingSubjectID != intent.BillingSubjectID {
		d.log.Error().
			Str("intent_id", intent.ID).
			Uint("organization_id", intent.OrganizationID).
			Str("core_billing_subject_id", view.BillingSubjectID).
			Str("intent_billing_subject_id", intent.BillingSubjectID).
			Msg("P1: public_id divergence between core and the provisioning intent; not retrying")
		return d.transition(ctx, intent, TransitionRequest{
			State:           billingcontract.ProvisioningFailed,
			Reason:          billingcontract.ReasonPublicIDDivergence,
			ExpectedVersion: intent.StateVersion,
		}, stats)
	}
	if view.Archived {
		return d.notAdmissible(ctx, intent, stats, "core organization is archived")
	}
	pending, rejected, err := d.syncState(ctx, intent.OrganizationID)
	if err != nil {
		return fmt.Errorf("orgprovisioning: probe auth sync backlog for org %d: %w", intent.OrganizationID, err)
	}
	if rejected {
		d.log.Error().
			Str("intent_id", intent.ID).
			Uint("organization_id", intent.OrganizationID).
			Msg("PAGE: auth permanently rejected this org's sync events; failing the provisioning intent")
		return d.transition(ctx, intent, TransitionRequest{
			State:           billingcontract.ProvisioningFailed,
			Reason:          billingcontract.ReasonAuthPermanent,
			ExpectedVersion: intent.StateVersion,
		}, stats)
	}
	if pending {
		stats.Skipped++
		d.log.Debug().Str("intent_id", intent.ID).Uint("organization_id", intent.OrganizationID).
			Msg("auth sync backlog still pending; leaving intent in PROVISIONED_CORE")
		return nil
	}
	return d.transition(ctx, intent, TransitionRequest{
		State:            billingcontract.ProvisioningBoth,
		ExpectedVersion:  intent.StateVersion,
		OrganizationID:   view.ID,
		BillingSubjectID: view.BillingSubjectID,
	}, stats)
}

func (d *Driver) handleProvisionedBoth(ctx context.Context, intent Intent, stats *Stats) error {
	view, found, err := d.orgs.OrgByID(ctx, intent.OrganizationID)
	if err != nil {
		return fmt.Errorf("orgprovisioning: read back org %d: %w", intent.OrganizationID, err)
	}
	if !found {
		return d.notAdmissible(ctx, intent, stats, "core organization row is missing")
	}
	if view.Archived {
		return d.notAdmissible(ctx, intent, stats, "core organization is archived")
	}
	if view.BillingSubjectID != intent.BillingSubjectID {
		d.log.Error().
			Str("intent_id", intent.ID).
			Str("core_billing_subject_id", view.BillingSubjectID).
			Str("intent_billing_subject_id", intent.BillingSubjectID).
			Msg("P1: public_id divergence at activation; not retrying")
		return d.transition(ctx, intent, TransitionRequest{
			State:           billingcontract.ProvisioningFailed,
			Reason:          billingcontract.ReasonPublicIDDivergence,
			ExpectedVersion: intent.StateVersion,
		}, stats)
	}
	admissible, known, err := d.subjectAdmissible(ctx, intent.BillingSubjectID)
	if err != nil {
		stats.Skipped++
		d.log.Warn().Err(err).Str("intent_id", intent.ID).
			Msg("billing subject projection unreadable; leaving intent in PROVISIONED_BOTH")
		return nil
	}
	if known && !admissible {
		return d.notAdmissible(ctx, intent, stats, "billing subject is not admissible")
	}
	return d.transition(ctx, intent, TransitionRequest{
		State:            billingcontract.ProvisioningActive,
		ExpectedVersion:  intent.StateVersion,
		OrganizationID:   view.ID,
		BillingSubjectID: view.BillingSubjectID,
	}, stats)
}

func (d *Driver) syncState(ctx context.Context, orgID uint) (pending bool, rejected bool, err error) {
	if d.sync == nil {
		return false, false, nil
	}
	return d.sync.SyncStateFor(ctx, orgID)
}

func (d *Driver) subjectAdmissible(ctx context.Context, subjectID string) (bool, bool, error) {
	if d.subjects == nil {
		d.log.Warn().
			Str("billing_subject_id", subjectID).
			Msg("activating without the PP-3 billing read-back: no subject projection is wired")
		return true, false, nil
	}
	admissible, err := d.subjects.Admissible(ctx, subjectID)
	if err != nil {
		return false, false, err
	}
	return admissible, true, nil
}

func (d *Driver) notAdmissible(ctx context.Context, intent Intent, stats *Stats, why string) error {
	next := billingcontract.ProvisioningBlocked
	if intent.State == billingcontract.ProvisioningCore || intent.State == billingcontract.ProvisioningRequested {
		next = billingcontract.ProvisioningFailed
	}
	d.log.Warn().
		Str("intent_id", intent.ID).
		Uint("organization_id", intent.OrganizationID).
		Str("from", string(intent.State)).
		Str("to", string(next)).
		Str("why", why).
		Bool("revokes_keys", billingcontract.ProvisioningRevokesKey(next, billingcontract.ReasonSubjectNotAdmissible)).
		Msg("provisioning intent's subject is not admissible")
	return d.transition(ctx, intent, TransitionRequest{
		State:           next,
		Reason:          billingcontract.ReasonSubjectNotAdmissible,
		ExpectedVersion: intent.StateVersion,
	}, stats)
}

func (d *Driver) transition(ctx context.Context, intent Intent, req TransitionRequest, stats *Stats) error {
	if err := billingcontract.CheckProvisioningTransition(intent.State, req.State, req.Reason); err != nil {
		stats.PermanentDrops++
		d.log.Error().Err(err).
			Str("intent_id", intent.ID).
			Str("from", string(intent.State)).
			Str("to", string(req.State)).
			Str("reason", string(req.Reason)).
			Msg("driver built an illegal provisioning transition; not sending it")
		return nil
	}
	updated, err := d.client.Transition(ctx, intent.ID, req)
	switch {
	case err == nil:
		d.countTransition(req.State, stats)
		d.log.Info().
			Str("intent_id", intent.ID).
			Str("from", string(intent.State)).
			Str("to", string(updated.State)).
			Str("reason", string(req.Reason)).
			Int64("state_version", updated.StateVersion).
			Bool("revokes_keys", billingcontract.ProvisioningRevokesKey(req.State, req.Reason)).
			Msg("provisioning intent advanced")
		return nil
	case errors.Is(err, ErrVersionConflict):
		stats.Conflicts++
		d.log.Info().Str("intent_id", intent.ID).
			Msg("provisioning intent advanced concurrently; re-reading next cycle")
		return nil
	case errors.Is(err, ErrIntentNotFound):
		stats.PermanentDrops++
		d.log.Warn().Str("intent_id", intent.ID).
			Msg("provisioning intent no longer exists; dropping")
		return nil
	case errors.Is(err, ErrTransitionNotPermitted):
		stats.PermanentDrops++
		d.log.Error().Err(err).
			Str("intent_id", intent.ID).
			Str("from", string(intent.State)).
			Str("to", string(req.State)).
			Msg("auth refused the transition as illegal; this is a driver bug")
		return d.quarantine(ctx, intent, billingcontract.ReasonAuthPermanent, stats)
	case errors.Is(err, ErrSubjectDivergence):
		stats.PermanentDrops++
		d.log.Error().Err(err).
			Str("intent_id", intent.ID).
			Uint("organization_id", req.OrganizationID).
			Str("billing_subject_id", req.BillingSubjectID).
			Msg("P1: auth reports a different org/subject for this intent; stopping")
		return d.quarantine(ctx, intent, billingcontract.ReasonPublicIDDivergence, stats)
	default:
		return fmt.Errorf("orgprovisioning: transition %s -> %s: %w", intent.State, req.State, err)
	}
}

func (d *Driver) quarantine(ctx context.Context, intent Intent, reason billingcontract.ProvisioningFailureReason, stats *Stats) error {
	if intent.State == billingcontract.ProvisioningFailed {
		return nil
	}
	if err := billingcontract.CheckProvisioningTransition(intent.State, billingcontract.ProvisioningFailed, reason); err != nil {
		d.log.Error().Err(err).
			Str("intent_id", intent.ID).
			Str("from", string(intent.State)).
			Msg("cannot quarantine this intent; leaving it for auth's deadline reaper")
		return nil
	}
	updated, err := d.client.Transition(ctx, intent.ID, TransitionRequest{
		State:           billingcontract.ProvisioningFailed,
		Reason:          reason,
		ExpectedVersion: intent.StateVersion,
	})
	if err != nil {
		d.log.Error().Err(err).
			Str("intent_id", intent.ID).
			Str("reason", string(reason)).
			Msg("could not quarantine a permanently-refused intent; auth's deadline reaper will close it")
		return nil
	}
	d.log.Warn().
		Str("intent_id", intent.ID).
		Str("state", string(updated.State)).
		Str("reason", string(reason)).
		Bool("revokes_keys", billingcontract.ProvisioningRevokesKey(billingcontract.ProvisioningFailed, reason)).
		Msg("quarantined a permanently-refused provisioning intent")
	stats.Failed++
	return nil
}

func (d *Driver) countTransition(to billingcontract.ProvisioningState, stats *Stats) {
	switch to {
	case billingcontract.ProvisioningFailed:
		stats.Failed++
	case billingcontract.ProvisioningBlocked:
		stats.Blocked++
	default:
		stats.Advanced++
	}
}
