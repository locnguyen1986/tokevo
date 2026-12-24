package billingadmission_test

import (
	"context"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
)

type eventLog struct {
	mu     sync.Mutex
	events []string
}

func (l *eventLog) add(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, fmt.Sprintf(format, args...))
}

func (l *eventLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.events...)
}

func (l *eventLog) indexOf(prefix string) int {
	for i, e := range l.all() {
		if len(e) >= len(prefix) && e[:len(prefix)] == prefix {
			return i
		}
	}
	return -1
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type seqIDs struct {
	mu sync.Mutex
	n  int
}

func (s *seqIDs) NewUUID() uuid.UUID {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	var u uuid.UUID
	u[0] = 0x77
	u[15] = byte(s.n)
	u[14] = byte(s.n >> 8)
	u[6] = (u[6] & 0x0f) | 0x40
	u[8] = (u[8] & 0x3f) | 0x80
	return u
}

type txKey struct{}

type fakeUOW struct {
	respectCancellation bool
	log                 *eventLog
	failCommit          bool
}

func (u *fakeUOW) InTransaction(ctx context.Context) bool {
	_, in := ctx.Value(txKey{}).(bool)
	return in
}

func (u *fakeUOW) Within(ctx context.Context, fn func(context.Context) error) error {
	if u.respectCancellation && ctx.Err() != nil {
		return ctx.Err()
	}
	if _, nested := ctx.Value(txKey{}).(bool); nested {
		return fn(ctx)
	}
	u.log.add("tx:begin")
	err := fn(context.WithValue(ctx, txKey{}, true))
	if err != nil {
		u.log.add("tx:rollback")
		return err
	}
	if u.failCommit {
		u.log.add("tx:commit-failed")
		return fmt.Errorf("fake: commit failed")
	}
	u.log.add("tx:commit")
	return nil
}

type fakeRepo struct {
	mu       sync.Mutex
	log      *eventLog
	rows     map[uuid.UUID]*billingattempt.Attempt
	children map[uuid.UUID][]billingattempt.ProviderAttempt
	clock    *fakeClock

	failInsert  bool
	failApplyTo billingcontract.AttemptState
	failGet     error

	beforeClaimOne func()

	claimOneOverride func(row *billingattempt.Attempt) (*billingattempt.Attempt, bool, error)

	beforeClaimProviderCall func()
}

func newRepo(log *eventLog, clock *fakeClock) *fakeRepo {
	return &fakeRepo{
		log:      log,
		rows:     map[uuid.UUID]*billingattempt.Attempt{},
		children: map[uuid.UUID][]billingattempt.ProviderAttempt{},
		clock:    clock,
	}
}

func (r *fakeRepo) Insert(ctx context.Context, a *billingattempt.Attempt) error {
	if _, inTx := ctx.Value(txKey{}).(bool); !inTx {
		return fmt.Errorf("fake: Insert ran outside a transaction, violating AT-6")
	}
	if !billingattempt.IsBornState(a.State) {
		return fmt.Errorf("fake: an attempt is born CREATED or LIMIT_RESERVED, not %s (AT-6)", a.State)
	}
	if err := a.Validate(); err != nil {
		return err
	}
	if r.failInsert {
		return fmt.Errorf("fake: insert failed")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *a
	r.rows[a.ExecutionID] = &cp
	r.log.add("attempt:insert %s", a.State)
	return nil
}

func (r *fakeRepo) Get(_ context.Context, id uuid.UUID) (*billingattempt.Attempt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failGet != nil {
		return nil, r.failGet
	}
	row, ok := r.rows[id]
	if !ok {
		return nil, billingattempt.ErrNotFound
	}
	cp := *row
	return &cp, nil
}

func (r *fakeRepo) Apply(_ context.Context, t billingattempt.Transition) (billingattempt.TransitionOutcome, error) {
	if err := t.Validate(); err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	row, ok := r.rows[t.ExecutionID]
	if !ok {
		return "", billingattempt.ErrNotFound
	}
	if t.HeldFenceToken != nil && *t.HeldFenceToken != row.SettlementFenceToken {
		return "", billingattempt.ErrFenceLost
	}
	if t.RequireNoCompensationClaim && row.CompensationClaimedAt != nil {
		return "", fmt.Errorf("%w: %w: attempt is claimed for compensation",
			billingattempt.ErrStateConflict, billingattempt.ErrCompensationClaimed)
	}
	if row.State == t.To {
		r.log.add("attempt:already %s", t.To)
		return billingattempt.OutcomeAlreadyAtTarget, nil
	}
	if row.State.IsTerminal() {
		return "", fmt.Errorf("%w: %s is terminal", billingattempt.ErrStateConflict, row.State)
	}
	var allowed bool
	for _, f := range t.From {
		if f == row.State {
			allowed = true
		}
	}
	if !allowed {
		return "", fmt.Errorf("%w: row is %s, transition allows %v",
			billingattempt.ErrStateConflict, row.State, t.From)
	}
	if r.failApplyTo != "" && t.To == r.failApplyTo {
		return "", fmt.Errorf("fake: transition to %s failed", t.To)
	}

	row.State = t.To
	row.StateChangedAt = r.clock.Now()
	if t.AuthorizedAmount != nil {
		if row.AuthorizedAmount != nil {
			return "", billingattempt.ErrImmutable
		}
		row.AuthorizedAmount = t.AuthorizedAmount
	}
	if t.StaleAfter != nil {
		row.StaleAfter = t.StaleAfter
	}
	if t.EvidenceWindowUntil != nil {
		row.EvidenceWindowUntil = t.EvidenceWindowUntil
	}
	if t.ProviderFirstContactAt != nil {
		row.ProviderFirstContactAt = t.ProviderFirstContactAt
	}
	if t.LastError != "" {
		row.LastError = t.LastError
	}
	if t.ClearCompensation {
		row.CompensationAttempts = 0
		row.CompensationNextAt = nil
	}
	if t.SetStrandPending {
		row.StrandPending = true
	}
	if t.CompensationNextAt != nil {
		next := *t.CompensationNextAt
		row.CompensationNextAt = &next
	}
	r.log.add("attempt:%s", t.To)
	return billingattempt.OutcomeApplied, nil
}

func (r *fakeRepo) forceState(id uuid.UUID, s billingcontract.AttemptState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.rows[id]
	if !ok {
		panic("fake: forceState on an attempt that does not exist")
	}
	row.State = s
}

func (r *fakeRepo) ClaimFence(_ context.Context, c billingattempt.FenceClaim) (bool, error) {
	if err := c.Validate(); err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.rows[c.ExecutionID]
	if !ok {
		return false, billingattempt.ErrNotFound
	}
	if !billingcontract.IsFenceClaimable(row.State) {
		return false, nil
	}
	held := billingcontract.FenceClaim{HeldToken: row.SettlementFenceToken}
	if row.SettlementLeaseUntil != nil {
		held.LeaseUntilSec = row.SettlementLeaseUntil.Unix()
	}
	if !billingcontract.MayClaimFence(row.State, held, c.NewToken, c.Now.Unix()) {
		return false, nil
	}
	row.SettlementFenceToken = c.NewToken
	owner := c.OwnerID
	lease := c.LeaseUntil
	row.SettlementOwner = &owner
	row.SettlementLeaseUntil = &lease
	r.log.add("attempt:fence %d/%s", c.NewToken, c.OwnerID)
	return true, nil
}

func (r *fakeRepo) ClaimForCompensation(_ context.Context, c billingattempt.CompensationClaim) ([]billingattempt.Attempt, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []billingattempt.Attempt
	for _, row := range r.rows {
		if row.State.ProviderContactPossible() || row.State.IsTerminal() {
			continue
		}
		if !row.CreatedAt.Before(c.Now.Add(-c.MinAge)) {
			continue
		}
		if row.CompensationNextAt != nil && row.CompensationNextAt.After(c.Now) {
			continue
		}
		if row.CompensationClaimedAt == nil {
			at := c.Now
			row.CompensationClaimedAt = &at
		}
		owner := c.OwnerID
		row.CompensationOwner = &owner
		next := c.Now.Add(c.Lease)
		row.CompensationNextAt = &next
		r.log.add("attempt:claim %s", c.OwnerID)

		out = append(out, *row)
		if len(out) >= c.Limit && c.Limit > 0 {
			break
		}
	}
	return out, nil
}

func (r *fakeRepo) ClaimOneForCompensation(
	_ context.Context,
	id uuid.UUID,
	c billingattempt.AttemptClaim,
) (*billingattempt.Attempt, bool, error) {
	if err := c.Validate(); err != nil {
		return nil, false, err
	}
	if r.beforeClaimOne != nil {
		r.beforeClaimOne()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failGet != nil {
		return nil, false, r.failGet
	}
	row, ok := r.rows[id]
	if !ok {
		return nil, false, billingattempt.ErrNotFound
	}
	if r.claimOneOverride != nil {
		cp := *row
		return r.claimOneOverride(&cp)
	}
	if row.State.ProviderContactPossible() || row.State.IsTerminal() {
		cp := *row
		return &cp, false, nil
	}
	if row.CompensationClaimedAt == nil {
		at := c.Now
		row.CompensationClaimedAt = &at
	}
	if row.CompensationOwner == nil || *row.CompensationOwner == "" {
		owner := c.OwnerID
		row.CompensationOwner = &owner
	}
	next := c.Now.Add(c.Lease)
	row.CompensationNextAt = &next
	r.log.add("attempt:claim-one %s", c.OwnerID)
	cp := *row
	return &cp, true, nil
}

func (r *fakeRepo) ClaimStrandRetries(_ context.Context, c billingattempt.CompensationClaim) ([]billingattempt.Attempt, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []billingattempt.Attempt
	for _, row := range r.rows {
		if !row.StrandPending || row.State != billingcontract.AttemptUncertain {
			continue
		}
		if row.CompensationNextAt != nil && row.CompensationNextAt.After(c.Now) {
			continue
		}
		next := c.Now.Add(c.Lease)
		row.CompensationNextAt = &next
		out = append(out, *row)
		if len(out) >= c.Limit && c.Limit > 0 {
			break
		}
	}
	return out, nil
}

func (r *fakeRepo) DischargeStrandObligation(_ context.Context, id uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.rows[id]
	if !ok {
		return billingattempt.ErrNotFound
	}
	row.StrandPending = false
	row.CompensationNextAt = nil
	r.log.add("attempt:strand-discharged")
	return nil
}

func (r *fakeRepo) ListFinalizable(context.Context, time.Time, int) ([]billingattempt.Attempt, error) {
	return nil, nil
}

func (r *fakeRepo) ListStale(_ context.Context, now time.Time, limit int) ([]billingattempt.Attempt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []billingattempt.Attempt
	for _, row := range r.rows {
		if !row.State.ProviderContactPossible() || row.State.IsTerminal() {
			continue
		}
		if row.State == billingcontract.AttemptUncertain {
			continue
		}
		if row.StaleAfter == nil || row.StaleAfter.After(now) {
			continue
		}
		out = append(out, *row)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (r *fakeRepo) CountUncertain(context.Context) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	for _, row := range r.rows {
		if row.State == billingcontract.AttemptUncertain {
			n++
		}
	}
	return n, nil
}

func (r *fakeRepo) CountUnfinished(context.Context) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	for _, row := range r.rows {
		if !row.State.IsTerminal() {
			n++
		}
	}
	return n, nil
}

func (r *fakeRepo) RecordCompensationFailure(_ context.Context, id uuid.UUID, reason string, next time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.rows[id]
	if !ok {
		return billingattempt.ErrNotFound
	}
	row.CompensationAttempts++
	n := next
	row.CompensationNextAt = &n
	row.LastError = reason
	r.log.add("attempt:compensation-failed")
	return nil
}

func (r *fakeRepo) AppendProvider(ctx context.Context, p *billingattempt.ProviderAttempt) (int, error) {
	if _, inTx := ctx.Value(txKey{}).(bool); !inTx {
		return 0, fmt.Errorf("fake: AppendProvider ran outside a transaction; the child and the " +
			"parent's state change must commit together")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	parent, ok := r.rows[p.ExecutionID]
	if !ok {
		return 0, billingattempt.ErrNotFound
	}
	switch parent.State {
	case billingcontract.AttemptAdmitted,
		billingcontract.AttemptDispatching,
		billingcontract.AttemptProviderAccepted:
	default:
		return 0, fmt.Errorf("%w: fake: attempt is %s, which admits no provider child",
			billingattempt.ErrStateConflict, parent.State)
	}
	if p.State == billingattempt.ProviderDispatching {
		for _, kid := range r.children[p.ExecutionID] {
			if kid.State == billingattempt.ProviderDispatching {
				return 0, fmt.Errorf(
					"fake: uq_billing_attempt_providers_one_in_flight: child %d is still "+
						"DISPATCHING, so a second simultaneous interaction is refused", kid.ChildSeq)
			}
		}
	}

	seq := len(r.children[p.ExecutionID])
	p.ChildSeq = seq
	r.children[p.ExecutionID] = append(r.children[p.ExecutionID], *p)
	r.log.add("provider:append seq=%d %s", seq, p.ProviderKey)
	return seq, nil
}

func (r *fakeRepo) ClaimStaleProviderCall(
	_ context.Context,
	c billingattempt.ProviderCallClaim,
) (*billingattempt.ProviderAttempt, bool, error) {
	if err := c.Validate(); err != nil {
		return nil, false, err
	}
	if r.beforeClaimProviderCall != nil {
		r.beforeClaimProviderCall()
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	kids := r.children[c.ExecutionID]
	for i := range kids {
		kid := &kids[i]
		if kid.State != billingattempt.ProviderDispatching ||
			kid.ProviderKey != c.ProviderKey ||
			kid.RequestKey == nil {
			continue
		}
		if kid.CallLeaseUntil != nil && kid.CallLeaseUntil.After(c.Now) {
			return nil, false, nil
		}
		until := c.Now.Add(c.Lease)
		owner := c.OwnerID
		kid.CallLeaseUntil = &until
		kid.CallOwner = &owner
		r.log.add("provider:call-claimed seq=%d %s", kid.ChildSeq, c.OwnerID)
		cp := *kid
		return &cp, true, nil
	}
	return nil, false, nil
}

func (r *fakeRepo) RecordProviderOutcome(_ context.Context, o billingattempt.ProviderOutcome) error {
	if err := o.Validate(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	kids := r.children[o.ExecutionID]
	if o.ChildSeq < 0 || o.ChildSeq >= len(kids) {
		return fmt.Errorf("fake: no provider child %d", o.ChildSeq)
	}
	if kids[o.ChildSeq].State != billingattempt.ProviderDispatching {
		return fmt.Errorf("fake: child %d is %s, not DISPATCHING", o.ChildSeq, kids[o.ChildSeq].State)
	}
	kids[o.ChildSeq].State = o.State
	if o.ProviderRequestID != nil {
		kids[o.ChildSeq].ProviderRequestID = o.ProviderRequestID
	}
	if o.Outcome != "" {
		kids[o.ChildSeq].Outcome = o.Outcome
	}
	at := o.At
	kids[o.ChildSeq].FinishedAt = &at
	r.log.add("provider:%s seq=%d", o.State, o.ChildSeq)
	return nil
}

func (r *fakeRepo) ListProviders(_ context.Context, id uuid.UUID) ([]billingattempt.ProviderAttempt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]billingattempt.ProviderAttempt(nil), r.children[id]...), nil
}

type fakeBilling struct {
	mu    sync.Mutex
	log   *eventLog
	state map[uuid.UUID]billingcontract.AuthorizationState

	authorizeErr error
	landsAnyway  bool

	refuse *billingadmission.Refusal

	cancelErr error

	strandErr error

	currency string

	beforeCancel func()

	granted decimal.Decimal
}

func newBilling(log *eventLog) *fakeBilling {
	return &fakeBilling{
		log:      log,
		state:    map[uuid.UUID]billingcontract.AuthorizationState{},
		granted:  decimal.RequireFromString("5.000000000000"),
		currency: "USD",
	}
}

func (b *fakeBilling) stateOf(id uuid.UUID) billingcontract.AuthorizationState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state[id]
}

func (b *fakeBilling) apply(id uuid.UUID, op billingcontract.AuthorizationOp) billingcontract.AuthorizationOutcome {
	b.mu.Lock()
	defer b.mu.Unlock()
	from := b.state[id]
	out, ok := billingcontract.TransitionAuthorization(from, op, billingcontract.PayloadNA)
	if !ok {
		panic(fmt.Sprintf("billingcontract has no outcome for (%s, %s) — the protocol is "+
			"supposed to be total (ADR-0001 §2a)", from, op))
	}
	b.state[id] = out.Next
	b.log.add("billing:%s %s->%s %d %s", op, from, out.Next, out.HTTPStatus, out.Code)
	return out
}

func (b *fakeBilling) Authorize(_ context.Context, req billingadmission.AuthorizeRequest) (billingadmission.AuthorizeResult, error) {
	if b.authorizeErr != nil {
		if b.landsAnyway {
			b.apply(req.ChargeEventID, billingcontract.OpAuthorize)
		} else {
			b.log.add("billing:authorize-error")
		}
		return billingadmission.AuthorizeResult{}, b.authorizeErr
	}
	out := b.apply(req.ChargeEventID, billingcontract.OpAuthorize)
	if b.refuse != nil {
		return billingadmission.AuthorizeResult{Granted: false, Refusal: b.refuse}, nil
	}
	if out.Code == billingcontract.CodeAuthorizationCancelled {
		return billingadmission.AuthorizeResult{
			Granted: false,
			Refusal: &billingadmission.Refusal{
				HTTPStatus: 503,
				Code:       billingadmission.CodeBillingUnavailable,
				RetryAfter: true,
				Detail:     "authorize refused over a cancellation tombstone (AZ-8)",
			},
		}, nil
	}
	if out.Next != billingcontract.AuthorizationActive {
		return billingadmission.AuthorizeResult{
			Granted: false,
			Refusal: &billingadmission.Refusal{
				HTTPStatus: 503, Code: billingadmission.CodeBillingUnavailable,
				Detail: "authorize did not produce an ACTIVE hold: " + out.Code,
			},
		}, nil
	}
	return billingadmission.AuthorizeResult{
		Granted:          true,
		AuthorizedAmount: b.granted,
		Currency:         b.currency,
	}, nil
}

func (b *fakeBilling) Cancel(_ context.Context, req billingadmission.CancelRequest) error {
	if b.beforeCancel != nil {
		b.beforeCancel()
	}
	if b.cancelErr != nil {
		b.log.add("billing:cancel-error")
		return b.cancelErr
	}
	b.apply(req.ChargeEventID, billingcontract.OpCancel)
	return nil
}

func (b *fakeBilling) Strand(_ context.Context, req billingadmission.StrandRequest) error {
	if b.strandErr != nil {
		b.log.add("billing:strand-error")
		return b.strandErr
	}
	b.apply(req.ChargeEventID, billingcontract.OpStrand)
	return nil
}

type fakeLimits struct {
	log       *eventLog
	group     string
	refuse    error
	cancelErr error

	cancelled []string
}

func (l *fakeLimits) Reserve(ctx context.Context, _ billingadmission.LimitReserveRequest) (billingadmission.LimitReservation, error) {
	if _, inTx := ctx.Value(txKey{}).(bool); !inTx {
		return billingadmission.LimitReservation{}, fmt.Errorf(
			"fake: Reserve ran outside the attempt's transaction, violating AT-6")
	}
	if l.refuse != nil {
		l.log.add("limits:refused")
		return billingadmission.LimitReservation{Allowed: false, Err: l.refuse}, nil
	}
	l.log.add("limits:reserve %q", l.group)
	if l.group == "" {
		return billingadmission.LimitReservation{Allowed: true}, nil
	}
	g := l.group
	return billingadmission.LimitReservation{Allowed: true, GroupID: &g}, nil
}

func (l *fakeLimits) Cancel(_ context.Context, groupID string) error {
	if l.cancelErr != nil {
		l.log.add("limits:cancel-error")
		return l.cancelErr
	}
	l.cancelled = append(l.cancelled, groupID)
	l.log.add("limits:cancel %q", groupID)
	return nil
}

type fakeActivation struct {
	act billingadmission.Activation
	err error
}

func (a *fakeActivation) Resolve(context.Context, string) (billingadmission.Activation, error) {
	if a.err != nil {
		return billingadmission.Activation{}, a.err
	}
	return a.act, nil
}

type harness struct {
	log        *eventLog
	clock      *fakeClock
	ids        *seqIDs
	repo       *fakeRepo
	uow        *fakeUOW
	limits     *fakeLimits
	billing    *fakeBilling
	activation *fakeActivation
	status     *fakeStatus
	breaker    *fakeBreaker
	exposure   *fakeExposure
	coord      *billingadmission.Coordinator

	dec billingadmission.Decision
}

func (h *harness) admit(t *testing.T) billingadmission.Decision {
	t.Helper()
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed, "the harness expects an admitted attempt")
	h.dec = dec
	return dec
}

func (h *harness) decisionFor(t *testing.T) billingadmission.Decision {
	t.Helper()
	require.NotNil(t, h.dec.Attempt, "the harness has no admitted attempt; call admit() first")
	return h.dec
}

const testSubject = "org_00000000000000ab"

func newHarness(mode billingattempt.Mode) *harness {
	return newHarnessWithConfig(mode, billingadmission.Config{
		MaxRequestDuration: 2 * time.Minute,
		ClockSkewAllowance: 30 * time.Second,
		EvidenceWindow:     time.Hour,
	})
}

func newHarnessWithConfig(mode billingattempt.Mode, cfg billingadmission.Config) *harness {
	log := &eventLog{}
	clock := newClock()
	h := &harness{
		log:     log,
		clock:   clock,
		ids:     &seqIDs{},
		repo:    newRepo(log, clock),
		uow:     &fakeUOW{log: log},
		limits:  &fakeLimits{log: log, group: "grp-1"},
		billing: newBilling(log),
		activation: &fakeActivation{act: billingadmission.Activation{
			Mode:       mode,
			Epoch:      7,
			ValidUntil: clock.Now().Add(time.Hour),
		}},
	}
	h.status = &fakeStatus{}
	h.breaker = &fakeBreaker{}
	h.exposure = &fakeExposure{}
	h.coord = billingadmission.NewCoordinator(
		billingadmission.Deps{
			Attempts:   h.repo,
			Providers:  h.repo,
			UOW:        h.uow,
			Limits:     h.limits,
			Billing:    h.billing,
			Activation: h.activation,
			Clock:      h.clock,
			IDs:        h.ids,
			Status:     h.status,
			Breaker:    h.breaker,
			Exposure:   h.exposure,
		},
		cfg,
		zerolog.New(io.Discard),
	)
	return h
}

type fakeStatus struct {
	lease billingadmission.StatusLease
	err   error
	calls int
}

func (s *fakeStatus) Status(context.Context, string) (billingadmission.StatusLease, error) {
	s.calls++
	if s.err != nil {
		return billingadmission.StatusLease{}, s.err
	}
	if s.lease.LeaseID == "" {
		return billingadmission.StatusLease{}, billingadmission.ErrNoStatusSource
	}
	return s.lease, nil
}

type fakeBreaker struct {
	mu      sync.Mutex
	tripped map[billingadmission.BreakerKey]bool
	err     error
	calls   int
}

func (b *fakeBreaker) Tripped(_ context.Context, k billingadmission.BreakerKey) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	if b.err != nil {
		return false, b.err
	}
	return b.tripped[k], nil
}

func (b *fakeBreaker) trip(k billingadmission.BreakerKey) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tripped == nil {
		b.tripped = map[billingadmission.BreakerKey]bool{}
	}
	b.tripped[k] = true
}

type fakeExposure struct {
	snap billingadmission.Exposure
	err  error
}

func (e *fakeExposure) Outstanding(context.Context, string) (billingadmission.Exposure, error) {
	if e.err != nil {
		return billingadmission.Exposure{}, e.err
	}
	return e.snap, nil
}

func testPlan() billingadmission.ProviderPlan {
	return billingadmission.ProviderPlan{ProviderKey: "anthropic"}
}

func newTestReaper(h *harness) *billingadmission.Reaper {
	return billingadmission.NewReaper(h.coord, 10, "test-reaper", time.Minute, time.Nanosecond)
}

func (h *harness) admitRequest() billingadmission.AdmitRequest {
	return billingadmission.AdmitRequest{
		BillingSubjectID: testSubject,
		CredentialID:     "key_test",
		Classification:   billingRouteChat(),
		MaxAmount:        decimal.RequireFromString("5.000000000000"),
		CostIsBoundable:  true,
		PricingVersion:   "pv-1",
		ProviderKey:      "anthropic",
	}
}
