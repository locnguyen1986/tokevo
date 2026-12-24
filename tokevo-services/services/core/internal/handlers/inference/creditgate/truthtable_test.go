package creditgate_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/contract"
	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingbreaker"
	"tokevo/core/internal/domain/billing/billingceiling"
	"tokevo/core/internal/domain/billing/billingroute"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/billing"
)

const (
	testSubject = "org_00000000000000ab"
	testOrgID   = int64(42)
)

type billingPeer struct {
	mu sync.Mutex

	mode        billingattempt.Mode
	epoch       int64
	validFor    time.Duration
	statusCode  billingcontract.SubjectStatus
	freezeEpoch int64
	leaseFor    time.Duration
	omitLease   bool
	omitValid   bool

	refuseStatus int
	refuseCode   string
	omitCurrency bool
	reserveOnly  bool

	statusFails    bool
	authorizeFails bool

	answerAboutSubject string

	authorizes int
	cancels    int
	statuses   int
}

func newPeer() *billingPeer {
	return &billingPeer{
		mode:        billingattempt.ModeEnforced,
		epoch:       7,
		validFor:    30 * time.Second,
		statusCode:  billingcontract.SubjectStatusOK,
		freezeEpoch: 3,
		leaseFor:    30 * time.Second,
	}
}

func (p *billingPeer) serve(t testing.TB) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/internal/v1/subjects/", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.statuses++
		require.Equal(t, "Bearer svc-token", r.Header.Get("Authorization"),
			"core->billing is a service-token call; the subject travels in the path, never as an identity")
		if p.statusFails {
			writeNested(w, http.StatusServiceUnavailable, "billing_unavailable", "peer is down")
			return
		}
		now := time.Now()
		answered := testSubject
		if p.answerAboutSubject != "" {
			answered = p.answerAboutSubject
		}
		body := map[string]any{
			"billing_subject_id": answered,
			"activation": map[string]any{
				"mode":  string(p.mode),
				"epoch": p.epoch,
			},
			"credits": map[string]any{
				"ledger_balance": "12.500000000000", "available": "10.000000000000",
				"reserved": "2.500000000000", "outstanding_debt": "0.000000000000",
			},
		}
		if !p.omitValid {
			body["activation"].(map[string]any)["valid_until"] = now.Add(p.validFor).Format(time.RFC3339Nano)
		}
		if !p.omitLease {
			body["status"] = map[string]any{
				"lease_id":     "lease_1",
				"status":       string(p.statusCode),
				"freeze_epoch": p.freezeEpoch,
				"issued_at":    now.Format(time.RFC3339Nano),
				"not_after":    now.Add(p.leaseFor).Format(time.RFC3339Nano),
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	})

	mux.HandleFunc("/internal/v1/authorizations", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.authorizes++
		if p.authorizeFails {
			hj, _ := w.(http.Hijacker)
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
			}
			return
		}
		var req struct {
			MaxAmount string `json:"max_amount"`
			Currency  string `json:"currency"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &req)

		if p.refuseStatus != 0 {
			writeNested(w, p.refuseStatus, p.refuseCode, "scripted refusal")
			return
		}
		body := map[string]any{
			"charge_event_id": "ignored",
			"state":           "ACTIVE",
			"code":            billingcontract.CodeAuthorized,
			"reserved":        req.MaxAmount,
		}
		if !p.reserveOnly {
			body["authorized_amount"] = req.MaxAmount
		}
		if !p.omitCurrency {
			body["currency"] = req.Currency
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	})

	mux.HandleFunc("/internal/v1/authorizations/", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/cancel") {
			p.cancels++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"state":"CANCELLED","code":"` + billingcontract.CodeCancelled + `"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func writeNested(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	if status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "5")
	}
	w.WriteHeader(status)
	body := map[string]any{"error": map[string]any{"code": code, "message": message}}
	if status == http.StatusServiceUnavailable {
		body["error"].(map[string]any)["retry_after_seconds"] = 5
	}
	_ = json.NewEncoder(w).Encode(body)
}

type memAttempts struct {
	mu   sync.Mutex
	rows map[uuid.UUID]*billingattempt.Attempt

	children []billingattempt.ProviderAttempt
}

func newMemAttempts() *memAttempts {
	return &memAttempts{rows: map[uuid.UUID]*billingattempt.Attempt{}}
}

func (m *memAttempts) Insert(_ context.Context, a *billingattempt.Attempt) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *a
	m.rows[a.ExecutionID] = &cp
	return nil
}

func (m *memAttempts) Get(_ context.Context, id uuid.UUID) (*billingattempt.Attempt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.rows[id]
	if !ok {
		return nil, billingattempt.ErrNotFound
	}
	cp := *row
	return &cp, nil
}

func (m *memAttempts) Apply(_ context.Context, tr billingattempt.Transition) (billingattempt.TransitionOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.rows[tr.ExecutionID]
	if !ok {
		return "", billingattempt.ErrNotFound
	}
	if row.State == tr.To {
		return billingattempt.OutcomeAlreadyAtTarget, nil
	}
	allowed := false
	for _, from := range tr.From {
		if row.State == from {
			allowed = true
		}
	}
	if !allowed {
		return "", billingattempt.ErrStateConflict
	}
	if tr.HeldFenceToken != nil && row.SettlementFenceToken != *tr.HeldFenceToken {
		return "", billingattempt.ErrFenceLost
	}
	row.State = tr.To
	if tr.SetFenceToken != nil {
		row.SettlementFenceToken = *tr.SetFenceToken
		row.SettlementOwner, row.SettlementLeaseUntil = nil, nil
	}
	if tr.AuthorizedAmount != nil {
		row.AuthorizedAmount = tr.AuthorizedAmount
	}
	if tr.LastError != "" {
		row.LastError = tr.LastError
	}
	if tr.CompensationNextAt != nil {
		row.CompensationNextAt = tr.CompensationNextAt
	}
	return billingattempt.OutcomeApplied, nil
}

func (m *memAttempts) ClaimOneForCompensation(_ context.Context, id uuid.UUID, c billingattempt.AttemptClaim) (*billingattempt.Attempt, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.rows[id]
	if !ok {
		return nil, false, billingattempt.ErrNotFound
	}
	if row.State.IsTerminal() || row.State.ProviderContactPossible() {
		cp := *row
		return &cp, false, nil
	}
	row.CompensationClaimedAt = &c.Now
	owner := c.OwnerID
	row.CompensationOwner = &owner
	cp := *row
	return &cp, true, nil
}

func (m *memAttempts) RecordCompensationFailure(_ context.Context, id uuid.UUID, reason string, next time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.rows[id]
	if !ok {
		return billingattempt.ErrNotFound
	}
	row.LastError = reason
	row.CompensationAttempts++
	row.CompensationNextAt = &next
	return nil
}

func (m *memAttempts) ClaimFence(_ context.Context, c billingattempt.FenceClaim) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.rows[c.ExecutionID]
	if !ok || a == nil {
		return false, billingattempt.ErrNotFound
	}
	if a.SettlementLeaseUntil != nil && a.SettlementLeaseUntil.After(c.Now) {
		return false, nil
	}
	if c.NewToken <= a.SettlementFenceToken {
		return false, nil
	}
	a.SettlementFenceToken = c.NewToken
	owner, until := c.OwnerID, c.LeaseUntil
	a.SettlementOwner, a.SettlementLeaseUntil = &owner, &until
	return true, nil
}
func (m *memAttempts) ClaimForCompensation(context.Context, billingattempt.CompensationClaim) ([]billingattempt.Attempt, error) {
	return nil, nil
}
func (m *memAttempts) ClaimStrandRetries(context.Context, billingattempt.CompensationClaim) ([]billingattempt.Attempt, error) {
	return nil, nil
}
func (m *memAttempts) DischargeStrandObligation(context.Context, uuid.UUID) error { return nil }
func (m *memAttempts) ListStale(context.Context, time.Time, int) ([]billingattempt.Attempt, error) {
	return nil, nil
}
func (m *memAttempts) CountUncertain(context.Context) (int64, error) { return 0, nil }

func (m *memAttempts) ListFinalizable(context.Context, time.Time, int) ([]billingattempt.Attempt, error) {
	return nil, nil
}

func (m *memAttempts) CountUnfinished(context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for _, row := range m.rows {
		if !row.State.IsTerminal() {
			n++
		}
	}
	return n, nil
}

func (m *memAttempts) AppendProvider(_ context.Context, p *billingattempt.ProviderAttempt) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	seq := 1
	for _, c := range m.children {
		if c.ExecutionID == p.ExecutionID {
			seq++
		}
	}
	cp := *p
	cp.ChildSeq = seq
	m.children = append(m.children, cp)
	return seq, nil
}

func (m *memAttempts) ListProviders(_ context.Context, id uuid.UUID) ([]billingattempt.ProviderAttempt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []billingattempt.ProviderAttempt
	for _, c := range m.children {
		if c.ExecutionID == id {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *memAttempts) providers() []billingattempt.ProviderAttempt {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]billingattempt.ProviderAttempt, len(m.children))
	copy(out, m.children)
	return out
}

func (m *memAttempts) RecordProviderOutcome(_ context.Context, o billingattempt.ProviderOutcome) error {
	if err := o.Validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.children {
		c := &m.children[i]
		if c.ExecutionID != o.ExecutionID || c.ChildSeq != o.ChildSeq {
			continue
		}
		if c.State != billingattempt.ProviderDispatching {
			return nil
		}
		c.State = o.State
		c.Outcome = o.Outcome
		c.ProviderRequestID = o.ProviderRequestID
		finished := o.At
		c.FinishedAt = &finished
		return nil
	}
	return nil
}
func (m *memAttempts) ClaimStaleProviderCall(context.Context, billingattempt.ProviderCallClaim) (*billingattempt.ProviderAttempt, bool, error) {
	return nil, false, nil
}

func (m *memAttempts) Within(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}
func (m *memAttempts) InTransaction(context.Context) bool { return false }

func (m *memAttempts) Outstanding(_ context.Context, subject string) (billingadmission.Exposure, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := billingadmission.Exposure{Authorized: decimal.Zero}
	for _, row := range m.rows {
		if row.BillingSubjectID != subject {
			continue
		}
		if row.AdmissionKind != billingcontract.AdmissionCreditAuthorized {
			continue
		}
		if row.State == billingcontract.AttemptSettled || row.State == billingcontract.AttemptCancelled {
			continue
		}
		out.Count++
		if row.AuthorizedAmount != nil {
			out.Authorized = out.Authorized.Add(*row.AuthorizedAmount)
		}
	}
	return out, nil
}

func (m *memAttempts) all() []billingattempt.Attempt {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]billingattempt.Attempt, 0, len(m.rows))
	for _, r := range m.rows {
		out = append(out, *r)
	}
	return out
}

type memCatalog struct {
	entries map[string]pricing.Catalog
	err     error
}

func (c memCatalog) LookupCatalog(model string) (pricing.Catalog, bool, error) {
	if c.err != nil {
		return pricing.Catalog{}, false, c.err
	}
	e, ok := c.entries[model]
	return e, ok, nil
}

func line(unit domainmodel.PriceUnit, micro int64) domainmodel.PriceLine {
	return domainmodel.PriceLine{Unit: unit, Amount: domainmodel.MicroUSD(micro), Currency: "USD"}
}

const (
	paidModel     = "vendor/paid-model"
	freeModel     = "vendor/free-model"
	unpricedModel = "vendor/unpriced-model"
	imageModel    = "vendor/image-model"
	cachedModel   = "vendor/cached-model"
)

func testCatalog() memCatalog {
	return memCatalog{entries: map[string]pricing.Catalog{
		paidModel: {
			Lines: []domainmodel.PriceLine{
				line(domainmodel.Per1KPromptTokens, 3000),
				line(domainmodel.Per1KCompletionTokens, 15000),
			},
			MaxCompletionTokens: 8192, ContextLength: 200000,
		},
		freeModel: {
			Lines: []domainmodel.PriceLine{
				line(domainmodel.Per1KPromptTokens, 0),
				line(domainmodel.Per1KCompletionTokens, 0),
			},
			MaxCompletionTokens: 8192, ContextLength: 200000,
		},
		imageModel: {
			Lines: []domainmodel.PriceLine{line(domainmodel.PerImage, 40000)},
		},
		cachedModel: {
			Lines: []domainmodel.PriceLine{
				line(domainmodel.Per1KPromptTokens, 3000),
				line(domainmodel.Per1KCompletionTokens, 15000),
				line(domainmodel.Per1KCacheReadTokens, 300),
				line(domainmodel.Per1KCacheCreationTokens, 3750),
			},
			MaxCompletionTokens: 8192, ContextLength: 200000,
		},
	}}
}

type rig struct {
	peer        *billingPeer
	srv         *httptest.Server
	gate        *creditgate.Gate
	attempts    *memAttempts
	cache       *billing.CachedActivationSource
	breaker     *billingbreaker.Breaker
	coordinator *billingadmission.Coordinator
	engine      *gin.Engine

	subjectClaim string
}

type rigOpts struct {
	Unbound bool

	WithBreaker bool

	WithExposure bool
	Caps         billingadmission.Config

	Limits *countingLimits

	Catalog pricing.CatalogSource

	MaxChoices int64
}

type countingLimits struct {
	mu       sync.Mutex
	reserves int
	cancels  int
	orgKey   []bool
	teams    []*uint
	headroom *billingadmission.BudgetHeadroom
}

func (l *countingLimits) Reserve(_ context.Context, req billingadmission.LimitReserveRequest) (billingadmission.LimitReservation, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reserves++
	l.orgKey = append(l.orgKey, req.OrgKey)
	var team *uint
	if req.TeamID != nil {
		v := *req.TeamID
		team = &v
	}
	l.teams = append(l.teams, team)
	group := fmt.Sprintf("grp-%d", l.reserves)
	return billingadmission.LimitReservation{Allowed: true, GroupID: &group, Headroom: l.headroom}, nil
}

func (l *countingLimits) Cancel(context.Context, string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cancels++
	return nil
}

func reserverFor(opts rigOpts) billingadmission.LimitReserver {
	if opts.Limits != nil {
		return opts.Limits
	}
	return allowAllLimits{}
}

func rebuildGateWithCatalog(t testing.TB, r *rig, catalog pricing.CatalogSource) *creditgate.Gate {
	t.Helper()
	return creditgate.New(creditgate.Deps{
		Coordinator: r.coordinator,
		Subjects:    fixedSubject{},
		Catalog:     catalog,
		Reserver:    allowAllLimits{},
		Enabled:     r.cache.DeliveryEnabled,
		Authority:   func() bool { return r.cache.Ceiling() == billing.CeilingAuthority },
		Ceiling: billingceiling.Config{
			InputSafetyBasisPoints: billingceiling.NoInputSafetyMargin,
		},
		MaxImages:   10,
		WebSearches: 5,
	}, zerolog.New(io.Discard))
}

func buildRig(t testing.TB, peer *billingPeer, ceiling billing.ModeCeiling) *rig {
	return buildRigWith(t, peer, ceiling, rigOpts{})
}

func buildRigWith(t testing.TB, peer *billingPeer, ceiling billing.ModeCeiling, opts rigOpts) *rig {
	t.Helper()
	srv := peer.serve(t)
	log := zerolog.New(io.Discard)
	cc := billing.ClientConfig{BaseURL: srv.URL, ServiceToken: "svc-token", Timeout: 5 * time.Second}

	status := billing.NewStatusClient(cc, log)
	cache, err := billing.NewCachedActivationSource(status, ceiling, 0, log)
	require.NoError(t, err)

	attempts := newMemAttempts()
	deps := billingadmission.Deps{
		Attempts:   attempts,
		Providers:  attempts,
		UOW:        attempts,
		Limits:     reserverFor(opts),
		Billing:    billing.NewAuthorizationClient(cc, log),
		Activation: cache,
		Status:     cache,
		Clock:      systemClock{},
		IDs:        uuidSource{},
	}

	var breaker *billingbreaker.Breaker
	if opts.WithBreaker {
		breaker = billingbreaker.New(newMemBreakerStore(), nil, time.Nanosecond, log)
		deps.Breaker = billing.NewBreakerGate(breaker)
	}
	if opts.WithExposure {
		deps.Exposure = attempts
	}

	cfg := opts.Caps
	cfg.MaxRequestDuration = 2 * time.Minute
	cfg.ClockSkewAllowance = 30 * time.Second
	cfg.EvidenceWindow = time.Hour
	cfg.StatusLeaseMaxLifetime = time.Minute

	var catalog pricing.CatalogSource = testCatalog()
	if opts.Catalog != nil {
		catalog = opts.Catalog
	}
	var reserver billingadmission.LimitReserver = allowAllLimits{}
	if opts.Limits != nil {
		reserver = opts.Limits
	}

	coord := billingadmission.NewCoordinator(deps, cfg, log)
	gate := creditgate.New(creditgate.Deps{
		Coordinator: coord,
		Subjects:    fixedSubject{},
		Catalog:     catalog,
		Reserver:    reserver,
		Enabled:     cache.DeliveryEnabled,
		Authority:   func() bool { return cache.Ceiling() == billing.CeilingAuthority },
		Ceiling:     billingceiling.Config{InputSafetyBasisPoints: billingceiling.NoInputSafetyMargin},
		MaxImages:   10,
		WebSearches: 5,
		MaxChoices:  opts.MaxChoices,
	}, log)

	gin.SetMode(gin.TestMode)
	subjectClaim := testSubject
	if opts.Unbound {
		subjectClaim = ""
	}
	return &rig{
		peer: peer, srv: srv, gate: gate, attempts: attempts,
		cache: cache, breaker: breaker, coordinator: coord, engine: gin.New(),
		subjectClaim: subjectClaim,
	}
}

type memBreakerStore struct {
	mu   sync.Mutex
	rows map[string]billingbreaker.State
}

func newMemBreakerStore() *memBreakerStore {
	return &memBreakerStore{rows: map[string]billingbreaker.State{}}
}

func (s *memBreakerStore) Trip(_ context.Context, k billingbreaker.Key, at time.Time, excess decimal.Decimal, reason string) (billingbreaker.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.rows[k.String()]
	if !ok {
		st = billingbreaker.State{Key: k, TrippedAt: at, LastOverageAt: at, Overages: 1,
			ExcessTotal: excess, Reason: reason}
	} else {
		st.LastOverageAt, st.Overages = at, st.Overages+1
		st.ExcessTotal = st.ExcessTotal.Add(excess)
		st.ClearedAt, st.ClearedBy = nil, nil
	}
	s.rows[k.String()] = st
	return st, nil
}

func (s *memBreakerStore) Get(_ context.Context, k billingbreaker.Key) (billingbreaker.State, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.rows[k.String()]
	return st, ok, nil
}

func (s *memBreakerStore) ListTripped(context.Context, int) ([]billingbreaker.State, error) {
	return nil, nil
}

func (s *memBreakerStore) Clear(_ context.Context, k billingbreaker.Key, at time.Time, by string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.rows[k.String()]
	if !ok || !st.Tripped() {
		return false, nil
	}
	st.ClearedAt, st.ClearedBy = &at, &by
	s.rows[k.String()] = st
	return true, nil
}

type allowAllLimits struct{}

func (allowAllLimits) Reserve(context.Context, billingadmission.LimitReserveRequest) (billingadmission.LimitReservation, error) {
	return billingadmission.LimitReservation{Allowed: true}, nil
}
func (allowAllLimits) Cancel(context.Context, string) error { return nil }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

type uuidSource struct{}

func (uuidSource) NewUUID() uuid.UUID { return uuid.New() }

type fixedSubject struct{}

const resolverSubject = "org_00000000000000ff"

func (fixedSubject) BillingSubject(_ context.Context, orgID int64) (string, error) {
	if orgID <= 0 {
		return "", fmt.Errorf("%w: the principal carries no organization id",
			billing.ErrSubjectUnresolvable)
	}
	return resolverSubject, nil
}

func (r *rig) mount(path string, build func(*gin.Context) creditgate.Request, contacted *bool) {
	r.engine.POST(path, func(c *gin.Context) {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{
			Principal: contract.Principal{
				ID: 7, OrgID: testOrgID, Type: contract.PrincipalAPIKey,
				BillingSubjectID: r.subjectClaim,
			},
		})
		ticket, err := r.gate.Admit(c.Request.Context(), c, build(c))
		if err != nil {
			if creditgate.WriteAdmissionRefusal(c, err) {
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if dispatchErr := r.gate.Dispatch(c.Request.Context(), ticket,
			func(context.Context, uuid.UUID) error {
				if contacted != nil {
					*contacted = true
				}
				return nil
			}); dispatchErr != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": dispatchErr.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"execution_id": ticket.ExecutionID.String()})
	})
}

func (r *rig) post(t testing.TB, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
	r.engine.ServeHTTP(rec, req)
	return rec
}

type envelope struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Billing struct {
		Code              string `json:"code"`
		Retryable         bool   `json:"retryable"`
		RetryAfterSeconds int    `json:"retry_after_seconds"`
		BalanceURL        string `json:"balance_url"`
		TopUpURL          string `json:"top_up_url"`
	} `json:"billing"`
}

func decode(t testing.TB, rec *httptest.ResponseRecorder) envelope {
	t.Helper()
	var env envelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env), "body: %s", rec.Body.String())
	return env
}

func chatRequest(model string) func(*gin.Context) creditgate.Request {
	return dialectRequest("POST", "/v1/chat/completions", billingceiling.DialectOpenAIChat, model)
}

func dialectRequest(method, path string, dialect billingceiling.Dialect, model string) func(*gin.Context) creditgate.Request {
	return func(*gin.Context) creditgate.Request {
		return creditgate.Request{
			Classification: billingroute.MustLookup(method, path),
			Dialect:        dialect,
			ModelKey:       model,
			ProviderKey:    "anthropic",
			Units:          billingceiling.Units{InputTokens: 1000, Requests: 1},
			Limit: billingadmission.LimitReserveRequest{
				UserID: 7, Provider: "anthropic", Model: model, Source: "proxy",
				EstimatedInputToks: 1000, EstimatedOutputToks: 4096,
			},
		}
	}
}

func producerRequest(p billingroute.Producer, dialect billingceiling.Dialect, model string) func(*gin.Context) creditgate.Request {
	return func(*gin.Context) creditgate.Request {
		return creditgate.Request{
			Classification: billingroute.MustLookupProducer(p),
			Dialect:        dialect,
			ModelKey:       model,
			ProviderKey:    "anthropic",
			Units:          billingceiling.Units{InputTokens: 1000, Requests: 1},
			Limit: billingadmission.LimitReserveRequest{
				UserID: 7, Provider: "anthropic", Model: model, Source: "passthrough",
			},
		}
	}
}

func imageRequest(p billingroute.Producer) func(*gin.Context) creditgate.Request {
	return func(*gin.Context) creditgate.Request {
		return creditgate.Request{
			Classification: billingroute.MustLookupProducer(p),
			Dialect:        billingceiling.DialectImages,
			ModelKey:       imageModel,
			ProviderKey:    "image",
			Units:          billingceiling.Units{InputTokens: 25, Images: 2, Requests: 1},
			Limit: billingadmission.LimitReserveRequest{
				UserID: 7, Provider: "image", Model: imageModel, Source: "image",
			},
		}
	}
}

func setPrincipal(c *gin.Context) {
	setPrincipalWithSubject(c, testSubject)
}

func setPrincipalWithSubject(c *gin.Context, subject string) {
	contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{
		Principal: contract.Principal{
			ID: 7, OrgID: testOrgID, Type: contract.PrincipalAPIKey,
			BillingSubjectID: subject,
		},
	})
}

func decodeInto(raw []byte, v any) error { return json.Unmarshal(raw, v) }

func mustDecimal(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func breakerKeyFor(pricingVersion string) billingbreaker.Key {
	return billingbreaker.Key{
		Producer:       billingroute.ProducerChatCompletions,
		Provider:       "anthropic",
		PricingVersion: pricingVersion,
	}
}

func buildRigUnbound(t *testing.T, peer *billingPeer, ceiling billing.ModeCeiling) *rig {
	return buildRigWith(t, peer, ceiling, rigOpts{Unbound: true})
}

func buildRigWithBreaker(t *testing.T, peer *billingPeer, ceiling billing.ModeCeiling) *rig {
	return buildRigWith(t, peer, ceiling, rigOpts{WithBreaker: true})
}

func buildRigWithCaps(t *testing.T, peer *billingPeer, cfg billingadmission.Config) *rig {
	return buildRigWith(t, peer, billing.CeilingAuthority, rigOpts{WithExposure: true, Caps: cfg})
}
