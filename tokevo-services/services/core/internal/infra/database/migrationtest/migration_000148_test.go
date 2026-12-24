package migrationtest

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/infra/database/repository/limits/usagelimitsrepo"
	"tokevo/core/internal/infra/database/transaction"
)

type agentBudgetFixture struct {
	svc   *usagelimits.Service
	org   uint
	agent uint
}

func newAgentBudgetFixture(t *testing.T) agentBudgetFixture {
	t.Helper()
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	owner := seedUser(t, h, "drive-owner")
	org := seedOrg(t, h, "org_0000000000d41fe0", "drive-acme", &owner)
	seedMember(t, h, org, owner, "owner")
	agent := seedUser(t, h, "sa_drive")
	h.Exec(t, `UPDATE users SET name = 'drive-api' WHERE id = $1`, agent)
	gdb, err := gorm.Open(postgres.Open(BoundDSN(t)), &gorm.Config{})
	require.NoError(t, err)
	db, err := gdb.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return agentBudgetFixture{svc: usagelimits.NewService(usagelimitsrepo.NewRepository(transaction.NewDatabase(gdb))), org: uint(org), agent: uint(agent)}
}

func (f agentBudgetFixture) create(t *testing.T, name string, mutate func(*usagelimits.Policy)) *usagelimits.Policy {
	t.Helper()
	org, agent := f.org, f.agent
	p := &usagelimits.Policy{ScopeKind: usagelimits.ScopeAgent, ScopeID: &agent, OrganizationID: &org, Name: &name,
		Allocation: usagelimits.AllocationShared, Enabled: true, EnforcementMode: usagelimits.EnforcementBlock, AlertThresholds: []int64{}}
	mutate(p)
	res, err := f.svc.CreatePolicy(context.Background(), p)
	require.NoError(t, err)
	return res.Policy
}

func requests(n int64) *int64 { return &n }

func Test000148_AgentTagBudgetAdmission(t *testing.T) {
	f := newAgentBudgetFixture(t)
	ctx := context.Background()
	f.create(t, "Agent cap", func(p *usagelimits.Policy) { p.LimitRequests = requests(10) })
	guestPool := f.create(t, "Guest pool", func(p *usagelimits.Policy) {
		p.TagMatch = []string{"tier:guest"}
		p.LimitRequests = requests(3)
	})
	eachGuest := f.create(t, "Each guest", func(p *usagelimits.Policy) {
		p.TagMatch = []string{"Tier:Guest"}
		p.Allocation = usagelimits.AllocationPerTag
		p.TagKey = strPtr148("user:")
		p.LimitRequests = requests(2)
	})
	require.Equal(t, []string{"tier:guest"}, []string(eachGuest.TagMatch))
	require.Equal(t, "user", *eachGuest.TagKey)
	f.create(t, "Each client", func(p *usagelimits.Policy) {
		p.TagMatch = []string{"tier:client"}
		p.Allocation = usagelimits.AllocationPerTag
		p.TagKey = strPtr148("user")
		p.LimitRequests = requests(5)
	})
	_, err := f.svc.CreatePolicy(ctx, &usagelimits.Policy{ScopeKind: usagelimits.ScopeAgent, ScopeID: &f.agent, OrganizationID: &f.org,
		TagMatch: []string{"tier:guest"}, Allocation: usagelimits.AllocationPerTag, TagKey: strPtr148("user"), LimitRequests: requests(4),
		Enabled: true, EnforcementMode: usagelimits.EnforcementBlock})
	var clamp *usagelimits.ClampError
	require.ErrorAs(t, err, &clamp)
	require.Equal(t, guestPool.ID, clamp.Violations[0].ParentPolicyID)

	admit := func(agent bool, tags ...string) (*usagelimits.CheckResult, error) {
		parsed, malformed := usagelimits.ParseRequestTags(tags)
		return f.svc.CheckAndReserve(ctx, usagelimits.CheckRequest{
			Subject: usagelimits.Subject{UserID: f.agent, OrganizationID: &f.org, Agent: agent, Tags: parsed, MalformedTagKeys: malformed},
			Amount:  usagelimits.Amount{Requests: 1},
		})
	}
	refusedBy := func(err error) *usagelimits.CheckResult {
		t.Helper()
		var exceeded *usagelimits.LimitExceededError
		require.True(t, errors.As(err, &exceeded), "expected a refusal, got %v", err)
		return exceeded.Result
	}

	for i := 0; i < 2; i++ {
		_, err := admit(true, "app:drive,tier:guest,user:g_a")
		require.NoError(t, err)
	}
	res := refusedBy(func() error { _, err := admit(true, "app:drive,tier:guest,user:g_a"); return err }())
	require.Equal(t, eachGuest.ID, res.Violations[0].Policy.ID)

	_, err = admit(true, "tier:guest,user:g_b")
	require.NoError(t, err)
	res = refusedBy(func() error { _, err := admit(true, "tier:guest,user:g_b"); return err }())
	require.Equal(t, guestPool.ID, res.Violations[0].Policy.ID)

	for i := 0; i < 5; i++ {
		_, err := admit(true, "tier:client,user:u_1")
		require.NoError(t, err)
	}
	res = refusedBy(func() error { _, err := admit(true, "tier:client,user:u_1"); return err }())
	require.Len(t, res.Violations, 1)

	for tags, reason := range map[string]string{
		"tier:guest":                   usagelimits.TagRefusalMissing,
		"tier:guest,user:g_c,user:g_d": usagelimits.TagRefusalAmbiguous,
		"tier:guest,user:G C":          usagelimits.TagRefusalMalformed,
	} {
		res = refusedBy(func() error { _, err := admit(true, tags); return err }())
		require.NotNil(t, res.TagRefusal, tags)
		require.Equal(t, reason, res.TagRefusal.Reason, tags)
		require.Equal(t, eachGuest.ID, res.TagRefusal.PolicyID, tags)
	}

	ok, err := admit(false, "tier:guest,user:g_a")
	require.NoError(t, err)
	require.True(t, ok.Allowed)
	require.Nil(t, ok.ReservationGroupID)

	f.create(t, "Trial users", func(p *usagelimits.Policy) {
		p.TagMatch = []string{"tier:trial"}
		p.Allocation = usagelimits.AllocationPerTag
		p.TagKey = strPtr148("user")
		p.EnforcementMode = usagelimits.EnforcementObserve
		p.LimitRequests = requests(1)
	})
	_, err = admit(true, "tier:trial")
	require.NoError(t, err)

	ws, err := f.svc.BudgetWorkspace(ctx, f.org)
	require.NoError(t, err)
	var agentTarget bool
	for _, target := range ws.Targets {
		agentTarget = agentTarget || (target.ScopeKind == usagelimits.ScopeAgent && target.ID == f.agent && target.Name == "drive-api")
	}
	require.True(t, agentTarget, "targets %+v", ws.Targets)
	subjects := map[string]int64{}
	for _, period := range ws.Periods {
		if period.PolicyID == eachGuest.ID {
			subjects[period.SubjectKey] = period.Used.Requests + period.Reserved.Requests
		}
	}
	require.Equal(t, map[string]int64{"tag:user:g_a": 2, "tag:user:g_b": 1}, subjects)
}

func strPtr148(v string) *string { return &v }
