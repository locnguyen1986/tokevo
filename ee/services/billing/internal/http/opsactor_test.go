package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/billing/internal/domain/billing"
)

type actorRecorder struct{ actor, reason, onBehalfOf string }

type replayStore struct {
	billing.DepositStore
	rec *actorRecorder
}

func (s replayStore) ReplayInboxEvent(_ context.Context, providerEventID, actor,
	onBehalfOf, reason string, _ time.Time) (billing.PaymentEvent, error) {
	s.rec.actor, s.rec.reason, s.rec.onBehalfOf = actor, reason, onBehalfOf
	return billing.PaymentEvent{ProviderEventID: providerEventID}, nil
}

type closeStore struct {
	billing.DepositStore
	rec *actorRecorder
}

func (s closeStore) CloseDepositManually(_ context.Context,
	cmd billing.CloseDepositCommand) (billing.Deposit, error) {
	s.rec.actor, s.rec.reason, s.rec.onBehalfOf = cmd.Actor, cmd.Reason, cmd.OnBehalfOf
	return billing.Deposit{DepositID: cmd.DepositID}, nil
}

type reconcileStore struct {
	billing.DepositStore
	rec *actorRecorder
}

func (s reconcileStore) RecordOperatorReconcile(_ context.Context,
	cmd billing.OperatorReconcileCommand) (billing.Deposit, error) {
	s.rec.actor, s.rec.reason, s.rec.onBehalfOf = cmd.Actor, cmd.Reason, cmd.OnBehalfOf
	return billing.Deposit{DepositID: cmd.DepositID}, nil
}

type stubReconciler struct{}

func (stubReconciler) ReconcileNow(_ context.Context, depositID string,
	_ billing.ReconcileCandidate) (billing.Deposit, error) {
	return billing.Deposit{DepositID: depositID}, nil
}

type auditDisputeStore struct {
	billing.DisputeStore
	rec *actorRecorder
}

func (s auditDisputeStore) RecordDisputeOpsAction(_ context.Context,
	cmd billing.DisputeOpsAuditCommand) error {
	s.rec.actor, s.rec.reason, s.rec.onBehalfOf = cmd.Actor, cmd.Reason, cmd.OnBehalfOf
	return nil
}

func (s auditDisputeStore) ReleaseFreezeHold(_ context.Context,
	_ billing.ReleaseFreezeHoldCommand) (billing.FreezeResult, error) {
	return billing.FreezeResult{}, nil
}

type stubDisputeCloser struct{ rec *actorRecorder }

func (s stubDisputeCloser) DecideWriteOff(_ context.Context, audit billing.DisputeOpsAuditCommand,
	_ billing.WriteOffDecision) (billing.SettleDisputeResult, error) {
	s.rec.actor, s.rec.reason, s.rec.onBehalfOf = audit.Actor, audit.Reason, audit.OnBehalfOf
	return billing.SettleDisputeResult{Dispute: billing.Dispute{DisputeID: audit.DisputeID}}, nil
}

func (stubDisputeCloser) CloseDisputeManually(_ context.Context, disputeID, _,
	_ string) (billing.SettleDisputeResult, error) {
	return billing.SettleDisputeResult{
		Dispute: billing.Dispute{DisputeID: disputeID, State: billing.DisputeLost},
	}, nil
}

type activationStore struct {
	billing.ActivationStore
	rec *actorRecorder
}

type customerBinder struct{ rec *actorRecorder }

func (b customerBinder) BindParkedCustomer(_ context.Context, cmd billing.BindProviderCustomerCommand) error {
	b.rec.actor, b.rec.reason, b.rec.onBehalfOf = cmd.Actor, cmd.Reason, cmd.OnBehalfOf
	return nil
}

func (s activationStore) SetActivation(_ context.Context,
	cmd billing.SetActivationCommand) (billing.Wallet, error) {
	s.rec.actor, s.rec.reason = cmd.Actor, cmd.Reason
	return billing.Wallet{}, nil
}

type opsVerb struct {
	name         string
	route        string
	target       string
	build        func(rec *actorRecorder) *OpsAPI
	handler      func(*OpsAPI) gin.HandlerFunc
	noOnBehalfOf bool
}

func mutatingOpsVerbs() []opsVerb {
	return []opsVerb{
		{
			name: "inbox replay", route: "/inbox/:providerEventId/replay",
			target: "/inbox/evt_1/replay",
			build: func(rec *actorRecorder) *OpsAPI {
				return &OpsAPI{Store: replayStore{rec: rec}, Now: time.Now}
			},
			handler: func(o *OpsAPI) gin.HandlerFunc { return o.PostInboxReplay },
		},
		{
			name: "deposit close", route: "/deposits/:depositId/close",
			target: "/deposits/dep_1/close",
			build: func(rec *actorRecorder) *OpsAPI {
				return &OpsAPI{Store: closeStore{rec: rec}, Now: time.Now}
			},
			handler: func(o *OpsAPI) gin.HandlerFunc { return o.PostDepositClose },
		},
		{
			name: "deposit reconcile", route: "/deposits/:depositId/reconcile",
			target: "/deposits/dep_1/reconcile",
			build: func(rec *actorRecorder) *OpsAPI {
				return &OpsAPI{
					Store: reconcileStore{rec: rec}, Reconciler: stubReconciler{}, Now: time.Now,
				}
			},
			handler: func(o *OpsAPI) gin.HandlerFunc { return o.PostDepositReconcile },
		},
		{
			name: "dispute close", route: "/disputes/:disputeId/close",
			target: "/disputes/dp_1/close",
			build: func(rec *actorRecorder) *OpsAPI {
				return &OpsAPI{
					Disputes:      auditDisputeStore{rec: rec},
					DisputeCloser: stubDisputeCloser{}, Now: time.Now,
				}
			},
			handler: func(o *OpsAPI) gin.HandlerFunc { return o.PostDisputeClose },
		},
		{
			name: "dispute write-off", route: "/disputes/:disputeId/write-off",
			target: "/disputes/dp_1/write-off",
			build: func(rec *actorRecorder) *OpsAPI {
				return &OpsAPI{DisputeCloser: stubDisputeCloser{rec: rec}, Now: time.Now}
			},
			handler: func(o *OpsAPI) gin.HandlerFunc { return o.PostDisputeWriteOff },
		},
		{
			name: "freeze override", route: "/wallets/:billingSubjectId/freeze-override",
			target: "/wallets/org_00000000000000ab/freeze-override",
			build: func(rec *actorRecorder) *OpsAPI {
				return &OpsAPI{Disputes: auditDisputeStore{rec: rec}, Now: time.Now}
			},
			handler: func(o *OpsAPI) gin.HandlerFunc { return o.PostFreezeOverride },
		},
		{
			name: "wallet activation", route: "/wallets/:billingSubjectId/activation",
			target: "/wallets/org_00000000000000ab/activation",
			build: func(rec *actorRecorder) *OpsAPI {
				return &OpsAPI{Activation: activationStore{rec: rec}, Now: time.Now}
			},
			handler:      func(o *OpsAPI) gin.HandlerFunc { return o.PostWalletActivation },
			noOnBehalfOf: true,
		},
		{
			name: "provider customer bind", route: "/wallets/:billingSubjectId/provider-customers/:provider",
			target: "/wallets/org_00000000000000ab/provider-customers/airwallex",
			build: func(rec *actorRecorder) *OpsAPI {
				return &OpsAPI{Customers: customerBinder{rec: rec}, Now: time.Now}
			},
			handler: func(o *OpsAPI) gin.HandlerFunc { return o.PostProviderCustomerBind },
		},
	}
}

func callOpsVerb(v opsVerb, ops *OpsAPI, body string, withPrincipal bool) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	if withPrincipal {
		router.POST(v.route, withOpsPrincipal, v.handler(ops))
	} else {
		router.POST(v.route, v.handler(ops))
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, v.target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	return rec
}

func TestEveryMutatingOpsVerbAuditsTheVerifiedPrincipal(t *testing.T) {
	const body = `{"actor":"someone-else","on_behalf_of":"ticket-4471",` +
		`"reason":"audited by test","state":"SHADOW","provider_customer_id":"cus_1","decision":"platform_loss"}`

	for _, v := range mutatingOpsVerbs() {
		t.Run(v.name, func(t *testing.T) {
			rec := &actorRecorder{}
			resp := callOpsVerb(v, v.build(rec), body, true)
			if resp.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", resp.Code, resp.Body.String())
			}
			if rec.actor != verifiedOpsPrincipal {
				t.Errorf("audited actor = %q, want the verified principal %q — the audit "+
					"column holds text the caller chose", rec.actor, verifiedOpsPrincipal)
			}
			if rec.actor == "someone-else" {
				t.Error("the request body chose the audited actor")
			}
			if rec.reason != "audited by test" {
				t.Errorf("reason = %q; the REASON is the caller's to supply and must survive",
					rec.reason)
			}
		})
	}
}

func TestEveryMutatingOpsVerbStillRequiresAReason(t *testing.T) {
	for _, v := range mutatingOpsVerbs() {
		t.Run(v.name, func(t *testing.T) {
			for _, body := range []string{`{}`, `{"actor":"oncall"}`, `{"reason":"  "}`} {
				rec := &actorRecorder{}
				resp := callOpsVerb(v, v.build(rec), body, true)
				if resp.Code == http.StatusOK {
					t.Errorf("body %s must be refused, got 200", body)
				}
				if rec.actor != "" || rec.reason != "" {
					t.Errorf("body %s reached the store (actor=%q reason=%q)",
						body, rec.actor, rec.reason)
				}
			}
		})
	}
}

func TestEveryMutatingOpsVerbFailsClosedWithNoVerifiedPrincipal(t *testing.T) {
	const body = `{"reason":"audited by test","state":"SHADOW","provider_customer_id":"cus_1","decision":"platform_loss"}`
	for _, v := range mutatingOpsVerbs() {
		t.Run(v.name, func(t *testing.T) {
			rec := &actorRecorder{}
			resp := callOpsVerb(v, v.build(rec), body, false)
			if resp.Code == http.StatusOK {
				t.Fatalf("a mutating verb with no verified principal must be refused, "+
					"got 200: %s", resp.Body.String())
			}
			if rec.actor != "" {
				t.Errorf("an unattributable request reached the store as actor %q", rec.actor)
			}
		})
	}
}

func TestEveryMutatingOpsVerbPersistsOnBehalfOf(t *testing.T) {
	const body = `{"on_behalf_of":"ticket-4471","reason":"audited by test","state":"SHADOW","provider_customer_id":"cus_1","decision":"platform_loss"}`
	for _, v := range mutatingOpsVerbs() {
		if v.noOnBehalfOf {
			continue
		}
		t.Run(v.name, func(t *testing.T) {
			rec := &actorRecorder{}
			resp := callOpsVerb(v, v.build(rec), body, true)
			if resp.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", resp.Code, resp.Body.String())
			}
			if rec.onBehalfOf != "ticket-4471" {
				t.Errorf("on_behalf_of reached the store as %q, want %q — the name was logged "+
					"and lost", rec.onBehalfOf, "ticket-4471")
			}
			if rec.actor != verifiedOpsPrincipal {
				t.Errorf("audited actor = %q, want the verified principal", rec.actor)
			}
		})
	}
}

func TestTheLegacyActorFieldIsPersistedAsOnBehalfOf(t *testing.T) {
	for _, v := range mutatingOpsVerbs() {
		if v.noOnBehalfOf {
			continue
		}
		t.Run(v.name, func(t *testing.T) {
			rec := &actorRecorder{}
			resp := callOpsVerb(v, v.build(rec), `{"actor":"oncall","reason":"audited by test","provider_customer_id":"cus_1","decision":"platform_loss"}`, true)
			if resp.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", resp.Code, resp.Body.String())
			}
			if rec.onBehalfOf != "oncall" {
				t.Errorf("legacy actor reached the store as on_behalf_of %q, want %q", rec.onBehalfOf, "oncall")
			}
		})
	}
}

func TestEveryMutatingOpsVerbRefusesAnOverlongOnBehalfOf(t *testing.T) {
	tooLong := strings.Repeat("x", maxOnBehalfOfLen+1)
	fits := strings.Repeat("é", maxOnBehalfOfLen)
	for _, v := range mutatingOpsVerbs() {
		if v.noOnBehalfOf {
			continue
		}
		t.Run(v.name, func(t *testing.T) {
			for _, body := range []string{
				`{"on_behalf_of":"` + tooLong + `","reason":"audited by test","state":"SHADOW","provider_customer_id":"cus_1","decision":"platform_loss"}`,
				`{"actor":"` + tooLong + `","reason":"audited by test","state":"SHADOW","provider_customer_id":"cus_1","decision":"platform_loss"}`,
			} {
				rec := &actorRecorder{}
				resp := callOpsVerb(v, v.build(rec), body, true)
				if resp.Code != http.StatusUnprocessableEntity {
					t.Errorf("an overlong on_behalf_of must be the surface's invalid_request refusal, got %d: %s", resp.Code, resp.Body.String())
				}
				if rec.actor != "" || rec.onBehalfOf != "" {
					t.Errorf("an overlong on_behalf_of reached the store (actor=%q on_behalf_of=%q)",
						rec.actor, rec.onBehalfOf)
				}
			}
			rec := &actorRecorder{}
			resp := callOpsVerb(v, v.build(rec),
				`{"on_behalf_of":"`+fits+`","reason":"audited by test","state":"SHADOW","provider_customer_id":"cus_1","decision":"platform_loss"}`, true)
			if resp.Code != http.StatusOK {
				t.Errorf("a name of exactly %d characters must be accepted, got %d: %s",
					maxOnBehalfOfLen, resp.Code, resp.Body.String())
			}
		})
	}
}
