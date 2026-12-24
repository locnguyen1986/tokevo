package orgprovisioning

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"tokevo/contract/billingcontract"
)

func testLogger() zerolog.Logger { return zerolog.New(io.Discard) }

type fakeIntents struct {
	eligibilityErr error
	byID           map[string]*Intent
	order          []string
	applied        []TransitionRequest
	failWith       map[billingcontract.ProvisioningState]error
	listErr        error
	transitionErr  error
}

func newFakeIntents(intents ...Intent) *fakeIntents {
	f := &fakeIntents{byID: map[string]*Intent{}, failWith: map[billingcontract.ProvisioningState]error{}}
	for i := range intents {
		copied := intents[i]
		f.byID[copied.ID] = &copied
		f.order = append(f.order, copied.ID)
	}
	return f
}

func (f *fakeIntents) List(_ context.Context, state billingcontract.ProvisioningState, _ int) ([]Intent, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []Intent
	for _, id := range f.order {
		if intent := f.byID[id]; intent != nil && intent.State == state {
			out = append(out, *intent)
		}
	}
	return out, nil
}

func (f *fakeIntents) EnsureIntentForUser(_ context.Context, userID uint) (Intent, error) {
	if f.eligibilityErr != nil {
		return Intent{}, f.eligibilityErr
	}
	for _, intent := range f.byID {
		if intent.OwnerUserID == userID {
			return *intent, nil
		}
	}
	return Intent{}, ErrIntentNotFound
}

func (f *fakeIntents) Transition(_ context.Context, id string, req TransitionRequest) (Intent, error) {
	f.applied = append(f.applied, req)
	if f.transitionErr != nil {
		return Intent{}, f.transitionErr
	}
	if err, scripted := f.failWith[req.State]; scripted {
		return Intent{}, err
	}
	intent, ok := f.byID[id]
	if !ok {
		return Intent{}, ErrIntentNotFound
	}
	if req.ExpectedVersion > 0 && req.ExpectedVersion != intent.StateVersion {
		return Intent{}, ErrVersionConflict
	}
	if err := billingcontract.CheckProvisioningTransition(intent.State, req.State, req.Reason); err != nil {
		return Intent{}, fmt.Errorf("%w: %w", ErrTransitionNotPermitted, err)
	}
	intent.State = req.State
	intent.Reason = req.Reason
	intent.StateVersion++
	if req.OrganizationID != 0 {
		intent.OrganizationID = req.OrganizationID
	}
	if req.BillingSubjectID != "" {
		intent.BillingSubjectID = req.BillingSubjectID
	}
	return *intent, nil
}

func (f *fakeIntents) state(id string) billingcontract.ProvisioningState {
	if intent := f.byID[id]; intent != nil {
		return intent.State
	}
	return billingcontract.ProvisioningUnset
}

func (f *fakeIntents) reason(id string) billingcontract.ProvisioningFailureReason {
	if intent := f.byID[id]; intent != nil {
		return intent.Reason
	}
	return billingcontract.ReasonNone
}

type fakeProvisioner struct {
	byIntent   map[string]OrgView
	byID       map[uint]OrgView
	nextID     uint
	creates    int
	reconciles int
	createErr  error
	readErr    error
}

func newFakeProvisioner() *fakeProvisioner {
	return &fakeProvisioner{byIntent: map[string]OrgView{}, byID: map[uint]OrgView{}, nextID: 500}
}

func (f *fakeProvisioner) EnsurePersonalOrg(_ context.Context, intentID string, _ uint, knownOrgID uint) (OrgView, error) {
	if f.createErr != nil {
		return OrgView{}, f.createErr
	}
	if knownOrgID != 0 {
		if view, ok := f.byID[knownOrgID]; ok {
			f.reconciles++
			return view, nil
		}
	}
	if existing, ok := f.byIntent[intentID]; ok {
		f.reconciles++
		return existing, nil
	}
	f.creates++
	view := OrgView{ID: f.nextID, BillingSubjectID: fmt.Sprintf("org_%016x", f.nextID)}
	f.nextID++
	f.byIntent[intentID] = view
	f.byID[view.ID] = view
	return view, nil
}

func (f *fakeProvisioner) OrgByID(_ context.Context, orgID uint) (OrgView, bool, error) {
	if f.readErr != nil {
		return OrgView{}, false, f.readErr
	}
	view, ok := f.byID[orgID]
	return view, ok, nil
}

func (f *fakeProvisioner) archive(orgID uint) {
	view := f.byID[orgID]
	view.Archived = true
	f.byID[orgID] = view
}

type fakeSyncProbe struct {
	pending  map[uint]bool
	rejected map[uint]bool
	err      error
}

func (f *fakeSyncProbe) SyncStateFor(_ context.Context, orgID uint) (bool, bool, error) {
	if f.err != nil {
		return false, false, f.err
	}
	return f.pending[orgID], f.rejected[orgID], nil
}

type fakeSubjects struct {
	admissible map[string]bool
	err        error
}

func (f *fakeSubjects) Admissible(_ context.Context, subjectID string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.admissible[subjectID], nil
}

func requestedIntent(id string) Intent {
	return Intent{
		ID:           id,
		OwnerUserID:  42,
		State:        billingcontract.ProvisioningRequested,
		DeadlineAt:   time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC),
		StateVersion: 1,
	}
}

func fixedClock(t time.Time) func() time.Time { return func() time.Time { return t } }

var testNow = time.Date(2026, 8, 23, 11, 0, 0, 0, time.UTC)

func newTestDriver(intents IntentClient, orgs OrgProvisioner, probe SyncProbe, subjects SubjectProjection) *Driver {
	d := NewDriver(intents, orgs, probe, subjects, 10, testLogger())
	d.SetClock(fixedClock(testNow))
	return d
}

func TestHappyPathReachesActiveInOneCycle(t *testing.T) {
	intents := newFakeIntents(requestedIntent("intent-1"))
	orgs := newFakeProvisioner()
	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)

	stats, err := driver.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningActive {
		t.Fatalf("state = %q, want ACTIVE", got)
	}
	if orgs.creates != 1 {
		t.Errorf("created %d orgs, want 1", orgs.creates)
	}
	if stats.OrgsCreated != 1 || stats.Advanced != 3 {
		t.Errorf("stats = %+v, want 1 org and 3 advances", stats)
	}
	for i, req := range intents.applied {
		if req.OrganizationID == 0 || req.BillingSubjectID == "" {
			t.Errorf("transition %d (%s) omitted the org/subject: %+v", i, req.State, req)
		}
		if req.ExpectedVersion == 0 {
			t.Errorf("transition %d (%s) sent no expected_version", i, req.State)
		}
	}
}

func TestMidCrashResumeDoesNotMintASecondOrg(t *testing.T) {
	intents := newFakeIntents(requestedIntent("intent-1"))
	orgs := newFakeProvisioner()
	if _, err := orgs.EnsurePersonalOrg(context.Background(), "intent-1", 42, 0); err != nil {
		t.Fatalf("pre-create org: %v", err)
	}
	firstID := orgs.byIntent["intent-1"].ID

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if orgs.creates != 1 {
		t.Fatalf("created %d orgs across the crash, want 1 — a second public_id can never be retired (BS-4/BS-5)", orgs.creates)
	}
	if got := intents.byID["intent-1"].OrganizationID; got != firstID {
		t.Errorf("intent bound org %d, want the pre-existing %d", got, firstID)
	}
}

func TestRetryReusesTheOrgTheIntentAlreadyNames(t *testing.T) {
	orgs := newFakeProvisioner()
	view, err := orgs.EnsurePersonalOrg(context.Background(), "intent-1", 42, 0)
	if err != nil {
		t.Fatalf("seed org: %v", err)
	}
	revived := requestedIntent("intent-1")
	revived.OrganizationID = view.ID
	revived.BillingSubjectID = view.BillingSubjectID
	intents := newFakeIntents(revived)

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if orgs.creates != 1 {
		t.Errorf("creates = %d, want 1 (the retry must reuse)", orgs.creates)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningActive {
		t.Errorf("state = %q, want ACTIVE", got)
	}
}

func TestIntentNamingAMissingOrgFailsRatherThanReminting(t *testing.T) {
	stale := requestedIntent("intent-1")
	stale.OrganizationID = 9999
	stale.BillingSubjectID = "org_000000000000270f"
	intents := newFakeIntents(stale)
	orgs := newFakeProvisioner()

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningFailed {
		t.Fatalf("state = %q, want FAILED", got)
	}
	if got := intents.reason("intent-1"); got != billingcontract.ReasonCoreInsert {
		t.Errorf("reason = %q, want core_insert", got)
	}
	if orgs.creates != 0 {
		t.Error("must not mint a replacement org")
	}
}

func TestCoreInsertFailureFailsTheIntent(t *testing.T) {
	intents := newFakeIntents(requestedIntent("intent-1"))
	orgs := newFakeProvisioner()
	orgs.createErr = errors.New("unique violation on something else")

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got, want := intents.state("intent-1"), billingcontract.ProvisioningFailed; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
	if got := intents.reason("intent-1"); got != billingcontract.ReasonCoreInsert {
		t.Errorf("reason = %q, want core_insert", got)
	}
	if billingcontract.ProvisioningRevokesKey(billingcontract.ProvisioningFailed, billingcontract.ReasonCoreInsert) {
		t.Error("FAILED(core_insert) must not revoke the key")
	}
}

func TestDeadlineClosesTheIntentAsTimeout(t *testing.T) {
	expired := requestedIntent("intent-1")
	expired.DeadlineAt = testNow.Add(-time.Minute)
	intents := newFakeIntents(expired)
	orgs := newFakeProvisioner()

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
	stats, err := driver.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningFailed {
		t.Fatalf("state = %q, want FAILED", got)
	}
	if got := intents.reason("intent-1"); got != billingcontract.ReasonTimeout {
		t.Fatalf("reason = %q, want timeout", got)
	}
	if orgs.creates != 0 {
		t.Error("a dead intent must not cause an org insert")
	}
	if stats.Failed != 1 {
		t.Errorf("stats.Failed = %d, want 1", stats.Failed)
	}
	if !billingcontract.ProvisioningRevokesKey(billingcontract.ProvisioningFailed, billingcontract.ReasonTimeout) {
		t.Error("FAILED(timeout) must revoke the key (PP-5)")
	}
}

func TestDeadlineClosesFromEveryPolledState(t *testing.T) {
	for _, state := range []billingcontract.ProvisioningState{billingcontract.ProvisioningRequested, billingcontract.ProvisioningCore, billingcontract.ProvisioningBoth} {
		t.Run(string(state), func(t *testing.T) {
			expired := requestedIntent("intent-1")
			expired.State = state
			expired.OrganizationID = 500
			expired.BillingSubjectID = "org_00000000000001f4"
			expired.DeadlineAt = testNow.Add(-time.Minute)
			intents := newFakeIntents(expired)

			driver := newTestDriver(intents, newFakeProvisioner(), &fakeSyncProbe{}, nil)
			if _, err := driver.RunOnce(context.Background()); err != nil {
				t.Fatalf("RunOnce: %v", err)
			}
			if got := intents.state("intent-1"); got != billingcontract.ProvisioningFailed {
				t.Errorf("state = %q, want FAILED", got)
			}
		})
	}
}

func TestPendingAuthSyncHoldsTheIntentInProvisionedCore(t *testing.T) {
	intent := requestedIntent("intent-1")
	intent.State = billingcontract.ProvisioningCore
	intent.OrganizationID = 500
	intent.BillingSubjectID = "org_00000000000001f4"
	intents := newFakeIntents(intent)
	orgs := newFakeProvisioner()
	orgs.byID[500] = OrgView{ID: 500, BillingSubjectID: "org_00000000000001f4"}

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{pending: map[uint]bool{500: true}}, nil)
	stats, err := driver.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningCore {
		t.Fatalf("state = %q, want it held at PROVISIONED_CORE", got)
	}
	if stats.Skipped != 1 {
		t.Errorf("stats.Skipped = %d, want 1", stats.Skipped)
	}
	if len(intents.applied) != 0 {
		t.Errorf("sent %d transitions while the outbox was still pending", len(intents.applied))
	}
}

func TestPublicIDDivergenceIsAHardStop(t *testing.T) {
	intent := requestedIntent("intent-1")
	intent.State = billingcontract.ProvisioningCore
	intent.OrganizationID = 500
	intent.BillingSubjectID = "org_00000000000001f4"
	intents := newFakeIntents(intent)
	orgs := newFakeProvisioner()
	orgs.byID[500] = OrgView{ID: 500, BillingSubjectID: "org_deadbeefdeadbeef"}

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningFailed {
		t.Fatalf("state = %q, want FAILED", got)
	}
	if got := intents.reason("intent-1"); got != billingcontract.ReasonPublicIDDivergence {
		t.Errorf("reason = %q, want public_id_divergence", got)
	}
}

func TestArchivedOrgClosesTheIntentPerItsState(t *testing.T) {
	for _, tc := range []struct {
		from       billingcontract.ProvisioningState
		wantState  billingcontract.ProvisioningState
		wantRevoke bool
	}{
		{billingcontract.ProvisioningCore, billingcontract.ProvisioningFailed, false},
		{billingcontract.ProvisioningBoth, billingcontract.ProvisioningBlocked, true},
	} {
		t.Run(string(tc.from), func(t *testing.T) {
			intent := requestedIntent("intent-1")
			intent.State = tc.from
			intent.OrganizationID = 500
			intent.BillingSubjectID = "org_00000000000001f4"
			intents := newFakeIntents(intent)
			orgs := newFakeProvisioner()
			orgs.byID[500] = OrgView{ID: 500, BillingSubjectID: "org_00000000000001f4"}
			orgs.archive(500)

			driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
			if _, err := driver.RunOnce(context.Background()); err != nil {
				t.Fatalf("RunOnce: %v", err)
			}
			if got := intents.state("intent-1"); got != tc.wantState {
				t.Fatalf("state = %q, want %q", got, tc.wantState)
			}
			if got := intents.reason("intent-1"); got != billingcontract.ReasonSubjectNotAdmissible {
				t.Errorf("reason = %q, want subject_not_admissible", got)
			}
			if got := billingcontract.ProvisioningRevokesKey(tc.wantState, billingcontract.ReasonSubjectNotAdmissible); got != tc.wantRevoke {
				t.Errorf("billingcontract.ProvisioningRevokesKey(%q) = %v, want %v", tc.wantState, got, tc.wantRevoke)
			}
		})
	}
}

func TestMissingCoreRowBlocksTheIntent(t *testing.T) {
	intent := requestedIntent("intent-1")
	intent.State = billingcontract.ProvisioningBoth
	intent.OrganizationID = 500
	intent.BillingSubjectID = "org_00000000000001f4"
	intents := newFakeIntents(intent)

	driver := newTestDriver(intents, newFakeProvisioner(), &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningBlocked {
		t.Errorf("state = %q, want BLOCKED", got)
	}
}

func TestUnreadableBillingProjectionHoldsAtProvisionedBoth(t *testing.T) {
	intent := requestedIntent("intent-1")
	intent.State = billingcontract.ProvisioningBoth
	intent.OrganizationID = 500
	intent.BillingSubjectID = "org_00000000000001f4"
	intents := newFakeIntents(intent)
	orgs := newFakeProvisioner()
	orgs.byID[500] = OrgView{ID: 500, BillingSubjectID: "org_00000000000001f4"}

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, &fakeSubjects{err: errors.New("billing down")})
	stats, err := driver.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningBoth {
		t.Fatalf("state = %q, want it held", got)
	}
	if stats.Skipped != 1 {
		t.Errorf("stats.Skipped = %d, want 1", stats.Skipped)
	}
}

func TestNonAdmissibleSubjectBlocksActivation(t *testing.T) {
	intent := requestedIntent("intent-1")
	intent.State = billingcontract.ProvisioningBoth
	intent.OrganizationID = 500
	intent.BillingSubjectID = "org_00000000000001f4"
	intents := newFakeIntents(intent)
	orgs := newFakeProvisioner()
	orgs.byID[500] = OrgView{ID: 500, BillingSubjectID: "org_00000000000001f4"}

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, &fakeSubjects{admissible: map[string]bool{}})
	if _, err := driver.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningBlocked {
		t.Errorf("state = %q, want BLOCKED", got)
	}
}

func TestAuthRefusesTheTransition(t *testing.T) {
	intents := newFakeIntents(requestedIntent("intent-1"))
	intents.failWith[billingcontract.ProvisioningCore] = fmt.Errorf("%w: nope", ErrTransitionNotPermitted)
	orgs := newFakeProvisioner()

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
	stats, err := driver.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce should not fail the cycle on a permanent refusal: %v", err)
	}
	if stats.PermanentDrops != 1 {
		t.Errorf("stats.PermanentDrops = %d, want 1", stats.PermanentDrops)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningFailed {
		t.Fatalf("state = %q, want FAILED — a permanent refusal must be durably closed", got)
	}
	if got := intents.reason("intent-1"); got != billingcontract.ReasonAuthPermanent {
		t.Errorf("reason = %q, want auth_permanent", got)
	}
	if billingcontract.ProvisioningRevokesKey(billingcontract.ProvisioningFailed, billingcontract.ReasonAuthPermanent) {
		t.Error("FAILED(auth_permanent) must not revoke the key")
	}

	stats, err = driver.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("second cycle: %v", err)
	}
	if stats.Examined != 0 {
		t.Errorf("stats.Examined = %d on the next cycle, want 0 — the refusal must not be re-sent", stats.Examined)
	}
}

func TestSubjectDivergenceIsQuarantinedAsPublicIDDivergence(t *testing.T) {
	intents := newFakeIntents(requestedIntent("intent-1"))
	intents.failWith[billingcontract.ProvisioningCore] = fmt.Errorf("%w: two answers", ErrSubjectDivergence)

	driver := newTestDriver(intents, newFakeProvisioner(), &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningFailed {
		t.Fatalf("state = %q, want FAILED", got)
	}
	if got := intents.reason("intent-1"); got != billingcontract.ReasonPublicIDDivergence {
		t.Errorf("reason = %q, want public_id_divergence", got)
	}
}

func TestAuthPermanentRejectionOfTheSyncEventsFailsTheIntent(t *testing.T) {
	intent := requestedIntent("intent-1")
	intent.State = billingcontract.ProvisioningCore
	intent.OrganizationID = 500
	intent.BillingSubjectID = "org_00000000000001f4"
	intents := newFakeIntents(intent)
	orgs := newFakeProvisioner()
	orgs.byID[500] = OrgView{ID: 500, BillingSubjectID: "org_00000000000001f4"}

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{rejected: map[uint]bool{500: true}}, nil)
	if _, err := driver.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningFailed {
		t.Fatalf("state = %q, want FAILED", got)
	}
	if got := intents.reason("intent-1"); got != billingcontract.ReasonAuthPermanent {
		t.Errorf("reason = %q, want auth_permanent", got)
	}
}

func TestResumeReconcilesTheSyncWork(t *testing.T) {
	orgs := newFakeProvisioner()
	view, err := orgs.EnsurePersonalOrg(context.Background(), "intent-1", 42, 0)
	if err != nil {
		t.Fatalf("seed org: %v", err)
	}
	resumed := requestedIntent("intent-1")
	resumed.OrganizationID = view.ID
	resumed.BillingSubjectID = view.BillingSubjectID
	intents := newFakeIntents(resumed)

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if orgs.reconciles == 0 {
		t.Error("the resume path must reconcile the org, not just read it")
	}
	if orgs.creates != 1 {
		t.Errorf("creates = %d, want 1 (the seed only)", orgs.creates)
	}
}

func TestIncompleteOrgHoldsTheIntentInsteadOfFailingIt(t *testing.T) {
	intents := newFakeIntents(requestedIntent("intent-1"))
	orgs := newFakeProvisioner()
	orgs.createErr = fmt.Errorf("%w: snapshot enqueue failed", ErrOrgIncomplete)

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
	stats, err := driver.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningRequested {
		t.Fatalf("state = %q, want it held at REQUESTED", got)
	}
	if stats.Skipped != 1 {
		t.Errorf("stats.Skipped = %d, want 1", stats.Skipped)
	}
	if len(intents.applied) != 0 {
		t.Errorf("sent %d transitions for an incomplete org", len(intents.applied))
	}
}

func TestVersionConflictIsReReadNotRetried(t *testing.T) {
	intents := newFakeIntents(requestedIntent("intent-1"))
	intents.failWith[billingcontract.ProvisioningCore] = fmt.Errorf("%w: raced", ErrVersionConflict)

	driver := newTestDriver(intents, newFakeProvisioner(), &fakeSyncProbe{}, nil)
	stats, err := driver.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if stats.Conflicts != 1 {
		t.Errorf("stats.Conflicts = %d, want 1", stats.Conflicts)
	}
	if len(intents.applied) != 1 {
		t.Errorf("sent %d transitions, want exactly 1 (no blind retry)", len(intents.applied))
	}
}

func TestTransientTransitionFailureEndsTheCycle(t *testing.T) {
	intents := newFakeIntents(requestedIntent("intent-1"), requestedIntent("intent-2"))
	intents.transitionErr = errors.New("connection refused")

	driver := newTestDriver(intents, newFakeProvisioner(), &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err == nil {
		t.Fatal("expected the cycle to fail on a transient error")
	}
	if len(intents.applied) != 1 {
		t.Errorf("attempted %d transitions, want 1 — the cycle must stop at the first transient failure", len(intents.applied))
	}
}

func TestListFailureEndsTheCycle(t *testing.T) {
	intents := newFakeIntents()
	intents.listErr = errors.New("auth unreachable")

	driver := newTestDriver(intents, newFakeProvisioner(), &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err == nil {
		t.Fatal("expected the cycle to fail when the list call fails")
	}
}

func TestSyncProbeFailureEndsTheCycle(t *testing.T) {
	intent := requestedIntent("intent-1")
	intent.State = billingcontract.ProvisioningCore
	intent.OrganizationID = 500
	intent.BillingSubjectID = "org_00000000000001f4"
	intents := newFakeIntents(intent)
	orgs := newFakeProvisioner()
	orgs.byID[500] = OrgView{ID: 500, BillingSubjectID: "org_00000000000001f4"}

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{err: errors.New("db down")}, nil)
	if _, err := driver.RunOnce(context.Background()); err == nil {
		t.Fatal("expected the cycle to fail when the sync probe fails")
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningCore {
		t.Errorf("state = %q, want it held", got)
	}
}

func TestCoreReadBackFailureEndsTheCycle(t *testing.T) {
	intent := requestedIntent("intent-1")
	intent.State = billingcontract.ProvisioningCore
	intent.OrganizationID = 500
	intent.BillingSubjectID = "org_00000000000001f4"
	intents := newFakeIntents(intent)
	orgs := newFakeProvisioner()
	orgs.readErr = errors.New("db down")

	driver := newTestDriver(intents, orgs, &fakeSyncProbe{}, nil)
	if _, err := driver.RunOnce(context.Background()); err == nil {
		t.Fatal("expected the cycle to fail when the core read-back fails")
	}
	if got := intents.state("intent-1"); got != billingcontract.ProvisioningCore {
		t.Errorf("state = %q, want it held", got)
	}
	if len(intents.applied) != 0 {
		t.Errorf("sent %d transitions on an unreadable view", len(intents.applied))
	}
}

func TestUnconfiguredDriverIsANoOp(t *testing.T) {
	driver := NewDriver(nil, nil, nil, nil, 0, testLogger())
	if driver.Configured() {
		t.Fatal("a driver with no client or provisioner must not report configured")
	}
	stats, err := driver.RunOnce(context.Background())
	if err != nil || stats.Examined != 0 {
		t.Fatalf("RunOnce = (%+v, %v), want a clean no-op", stats, err)
	}
}

func TestTransitionTableMatchesTheContract(t *testing.T) {
	want := map[billingcontract.ProvisioningState][]billingcontract.ProvisioningState{
		billingcontract.ProvisioningRequested: {billingcontract.ProvisioningCore, billingcontract.ProvisioningFailed},
		billingcontract.ProvisioningCore:      {billingcontract.ProvisioningBoth, billingcontract.ProvisioningFailed},
		billingcontract.ProvisioningBoth:      {billingcontract.ProvisioningActive, billingcontract.ProvisioningBlocked, billingcontract.ProvisioningFailed},
		billingcontract.ProvisioningActive:    {billingcontract.ProvisioningBlocked},
		billingcontract.ProvisioningBlocked:   {},
		billingcontract.ProvisioningFailed:    {billingcontract.ProvisioningRequested, billingcontract.ProvisioningAbandoned},
		billingcontract.ProvisioningAbandoned: {},
	}
	for _, state := range billingcontract.AllProvisioningStates() {
		expected, ok := want[state]
		if !ok {
			t.Fatalf("state %q has no expectation — a new state must declare its edges", state)
		}
		for _, to := range billingcontract.AllProvisioningStates() {
			legal := false
			for _, candidate := range expected {
				if candidate == to {
					legal = true
					break
				}
			}
			reason := billingcontract.ReasonNone
			if to == billingcontract.ProvisioningFailed || to == billingcontract.ProvisioningBlocked || to == billingcontract.ProvisioningAbandoned {
				reason = billingcontract.ReasonTimeout
			}
			err := billingcontract.CheckProvisioningTransition(state, to, reason)
			if legal && err != nil {
				t.Errorf("billingcontract.CheckProvisioningTransition(%q -> %q) = %v, want legal", state, to, err)
			}
			if !legal && err == nil {
				t.Errorf("billingcontract.CheckProvisioningTransition(%q -> %q) = nil, want refused", state, to)
			}
		}
	}
	if !billingcontract.ProvisioningTerminal(billingcontract.ProvisioningBlocked) || !billingcontract.ProvisioningTerminal(billingcontract.ProvisioningAbandoned) {
		t.Error("BLOCKED and ABANDONED must be terminal")
	}
	if billingcontract.ProvisioningTerminal(billingcontract.ProvisioningFailed) {
		t.Error("FAILED must NOT be terminal — PP-6 allows an operator retry")
	}
}

func TestTerminalTransitionsRequireAReason(t *testing.T) {
	if err := billingcontract.CheckProvisioningTransition(billingcontract.ProvisioningRequested, billingcontract.ProvisioningFailed, billingcontract.ReasonNone); !errors.Is(err, billingcontract.ErrProvisioningReasonRequired) {
		t.Errorf("FAILED with no reason = %v, want billingcontract.ErrProvisioningReasonRequired", err)
	}
	if err := billingcontract.CheckProvisioningTransition(billingcontract.ProvisioningRequested, billingcontract.ProvisioningCore, billingcontract.ReasonTimeout); !errors.Is(err, billingcontract.ErrProvisioningReasonInvalid) {
		t.Errorf("forward step with a reason = %v, want billingcontract.ErrProvisioningReasonInvalid", err)
	}
	if err := billingcontract.CheckProvisioningTransition(billingcontract.ProvisioningRequested, billingcontract.ProvisioningFailed, billingcontract.ProvisioningFailureReason("made_up")); !errors.Is(err, billingcontract.ErrProvisioningReasonInvalid) {
		t.Errorf("reason outside the closed set = %v, want billingcontract.ErrProvisioningReasonInvalid", err)
	}
}

func TestRevokesKeyIsReasonSensitive(t *testing.T) {
	for _, tc := range []struct {
		state  billingcontract.ProvisioningState
		reason billingcontract.ProvisioningFailureReason
		want   bool
	}{
		{billingcontract.ProvisioningFailed, billingcontract.ReasonTimeout, true},
		{billingcontract.ProvisioningFailed, billingcontract.ReasonCoreInsert, false},
		{billingcontract.ProvisioningFailed, billingcontract.ReasonAuthPermanent, false},
		{billingcontract.ProvisioningFailed, billingcontract.ReasonPublicIDDivergence, false},
		{billingcontract.ProvisioningBlocked, billingcontract.ReasonSubjectNotAdmissible, true},
		{billingcontract.ProvisioningAbandoned, billingcontract.ReasonTimeout, true},
		{billingcontract.ProvisioningActive, billingcontract.ReasonNone, false},
		{billingcontract.ProvisioningBoth, billingcontract.ReasonNone, false},
	} {
		if got := billingcontract.ProvisioningRevokesKey(tc.state, tc.reason); got != tc.want {
			t.Errorf("billingcontract.ProvisioningRevokesKey(%q, %q) = %v, want %v", tc.state, tc.reason, got, tc.want)
		}
	}
}
