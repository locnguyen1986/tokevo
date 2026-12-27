package projectrepo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"tokevo/core/internal/domain/insights/projectcost"
	"tokevo/core/internal/infra/database/migrationtest"
)

const (
	org       = uint(1)
	otherOrg  = uint(2)
	firstKey  = "11111111-1111-4111-8111-111111111111"
	secondKey = "22222222-2222-4222-8222-222222222222"
)

var now = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

func open(t *testing.T) (*migrationtest.Harness, *gorm.DB, *projectcost.Service) {
	h := migrationtest.New(t)
	h.MigrateTo(t, 13)
	db, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: h.DB}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	return h, db, projectcost.NewService(NewPostgresRepository(db)).WithClock(func() time.Time { return now })
}

func tag(value string) projectcost.Source {
	return projectcost.Source{Kind: projectcost.SourceTag, Value: value}
}

func key(value string) projectcost.Source {
	return projectcost.Source{Kind: projectcost.SourceAPIKey, Value: value, Label: "ci"}
}

func create(t *testing.T, s *projectcost.Service, orgID uint, name string, sources ...projectcost.Source) string {
	t.Helper()
	p, err := s.Create(context.Background(), orgID, projectcost.Draft{Name: name, Sources: sources})
	require.NoError(t, err)
	return p.ID
}

func TestAProjectOwnsItsSources(t *testing.T) {
	h, _, s := open(t)
	ctx := context.Background()
	web := create(t, s, org, "Web shop", tag("repo:acme/web"), key(firstKey))
	create(t, s, otherOrg, "Web shop", tag("repo:acme/web"))

	_, err := s.Create(ctx, org, projectcost.Draft{Name: "web SHOP"})
	require.ErrorIs(t, err, projectcost.ErrNameTaken)
	_, err = s.Create(ctx, org, projectcost.Draft{Name: "API", Sources: []projectcost.Source{tag("repo:acme/web")}})
	require.ErrorIs(t, err, projectcost.ErrSourceIn)
	require.ErrorContains(t, err, "repo:acme/web is in Web shop")
	all, err := s.List(ctx, org)
	require.NoError(t, err)
	require.Len(t, all, 1, "a refused project is not kept")
	require.Equal(t, []projectcost.Source{tag("repo:acme/web"), key(firstKey)}, all[0].Sources)

	p, err := s.Update(ctx, org, web, projectcost.Draft{Name: "Shop", Sources: []projectcost.Source{tag("repo:acme/web"), tag("app:shop")}})
	require.NoError(t, err)
	require.Equal(t, "Shop", p.Name)
	require.Len(t, p.Sources, 2)
	_, err = s.Update(ctx, otherOrg, web, projectcost.Draft{Name: "Stolen"})
	require.ErrorIs(t, err, projectcost.ErrNotFound)

	p, err = s.SetArchived(ctx, org, web, true)
	require.NoError(t, err)
	require.NotNil(t, p.ArchivedAt)
	_, err = s.Create(ctx, org, projectcost.Draft{Name: "API", Sources: []projectcost.Source{tag("repo:acme/web")}})
	require.ErrorIs(t, err, projectcost.ErrSourceIn, "an archived project keeps its sources")
	create(t, s, org, "Shop")
	_, err = s.SetArchived(ctx, org, web, false)
	require.ErrorIs(t, err, projectcost.ErrNameTaken)
	_, err = s.SetArchived(ctx, org, "prj_none", true)
	require.ErrorIs(t, err, projectcost.ErrNotFound)

	h.MigrateDown(t)
	h.MigrateTo(t, 13)
}

func TestCostFollowsTagsAndKeys(t *testing.T) {
	h, db, s := open(t)
	ctx := context.Background()
	web := create(t, s, org, "Web", tag("repo:acme/web"), tag("app:web"), key(firstKey))
	api := create(t, s, org, "API", tag("repo:acme/api"))
	idle := create(t, s, org, "Idle")
	h.Exec(t, `INSERT INTO organizations(id,public_id,name,slug) VALUES (1,'org_one','One','one'),(2,'org_two','Two','two')`)
	h.Exec(t, `INSERT INTO teams(id,public_id,organization_id,name,slug,kind_id) SELECT 5,'team_five',1,'Platform','platform',min(id) FROM team_kinds`)
	use := func(orgID uint, user string, at time.Time, cost, model, apiKey, tags string, team any) string {
		id := uuid.NewString()
		require.NoError(t, db.Exec(`INSERT INTO token_usage (user_id, model, provider, estimated_cost_usd, organization_id, created_at, api_key_id, tags, team_id, execution_id)
			VALUES (?, ?, 'synthetic', ?::numeric, ?, ?, NULLIF(?, '')::uuid, NULLIF(?, '')::text[], ?, ?::uuid)`,
			user, model, cost, orgID, at, apiKey, tags, team, id).Error)
		return id
	}
	today, before := now.Add(-time.Hour), now.AddDate(0, 0, -10)
	both := use(org, "7", today, "1.5", "acme/small", firstKey, "{repo:acme/web,app:web}", 5)
	use(org, "8", today, "2", "large", "", "{repo:acme/web,repo:acme/api}", nil)
	use(org, "8", today, "4", "large", secondKey, "{repo:acme/new}", nil)
	use(org, "8", today, "8", "large", "", "", nil)
	use(org, "7", before, "0.5", "small", firstKey, "", 5)
	use(otherOrg, "7", today, "99", "large", firstKey, "{repo:acme/web}", nil)

	costs, err := s.Costs(ctx, org, now.AddDate(0, 0, -7), now)
	require.NoError(t, err)
	require.Equal(t, "15.5", costs.Total.CostUSD.String(), "a request in two projects counts once in the total")
	require.EqualValues(t, 4, costs.Total.Requests)
	require.Equal(t, "0.5", costs.Total.PreviousCostUSD.String())
	require.Equal(t, "12", costs.Unassigned.CostUSD.String())
	got := map[string]string{}
	for _, p := range costs.Projects {
		got[p.Project.ID] = fmt.Sprintf("%s/%d/%s", p.CostUSD, p.Requests, p.PreviousCostUSD)
	}
	require.Equal(t, map[string]string{web: "3.5/2/0.5", api: "2/1/0", idle: "0/0/0"}, got, "three matching sources count a request once")

	split, err := s.Breakdown(ctx, org, web, now.AddDate(0, 0, -7), now)
	require.NoError(t, err)
	require.Equal(t, "3.5", split.Total.CostUSD.String())
	require.Equal(t, []string{"", "Platform"}, []string{split.Teams[0].Name, split.Teams[1].Name})
	require.Equal(t, "1.5", split.Teams[1].CostUSD.String())
	require.Equal(t, "0.5", split.Teams[1].PreviousCostUSD.String())
	require.Equal(t, []string{"large", "small"}, []string{split.Models[0].Name, split.Models[1].Name})
	_, err = s.Breakdown(ctx, otherOrg, web, now.AddDate(0, 0, -7), now)
	require.ErrorIs(t, err, projectcost.ErrNotFound)
	empty, err := s.Breakdown(ctx, org, idle, now.AddDate(0, 0, -7), now)
	require.NoError(t, err)
	require.Empty(t, empty.Teams)

	mine, err := s.Mine(ctx, org, "7", now.AddDate(0, 0, -7), now, true)
	require.NoError(t, err)
	require.Len(t, mine.Projects, 1, "only projects the caller used")
	require.Equal(t, []string{web, "3.5", "1.5"}, []string{mine.Projects[0].ID, mine.Projects[0].CostUSD.String(), mine.Projects[0].OwnCostUSD.String()})
	mine, err = s.Mine(ctx, org, "9", now.AddDate(0, 0, -7), now, true)
	require.NoError(t, err)
	require.Empty(t, mine.Projects)

	suggested, err := s.Suggestions(ctx, org)
	require.NoError(t, err)
	require.Len(t, suggested, 1)
	require.Equal(t, "repo:acme/new", suggested[0].Tag)

	undone := use(org, "7", today, "2.5", "large", firstKey, "{repo:acme/web,app:web}", 5)
	open := use(org, "7", today, "70", "large", firstKey, "", 5)
	h.Exec(t, `INSERT INTO usage_outcomes(id,organization_id,kind,occurred_at,reporter_ns,acceptance_status) VALUES
		(4,1,'pr_merged','2026-12-25T08:30:00Z','user:7','reverted'),(5,1,'pull_request','2026-12-25T08:30:00Z','github:1','pending')`)
	for i, kind := range []string{"pr_merged", "ticket_closed", "deploy"} {
		h.Exec(t, fmt.Sprintf(`INSERT INTO usage_outcomes(id,organization_id,kind,occurred_at,reporter_ns) VALUES (%d,1,'%s','2026-12-25T08:30:00Z','user:7')`, i+1, kind))
	}
	h.Exec(t, fmt.Sprintf(`INSERT INTO outcome_execution_allocations(execution_id,outcome_id) VALUES ('%s',1),('%s',4),('%s',5)`, both, undone, open))
	costs, err = s.Costs(ctx, org, now.AddDate(0, 0, -7), now)
	require.NoError(t, err)
	for _, p := range costs.Projects {
		want := projectcost.Outcomes{}
		if p.Project.ID == web {
			four := decimal.RequireFromString("4")
			want.MergedPullRequests, want.CostPerPullRequest = 1, &four
		}
		if want.CostPerPullRequest != nil {
			require.Equal(t, "4", p.Outcomes.CostPerPullRequest.String(), "the reverted one is a cost and not a result, the open one is neither")
			p.Outcomes.CostPerPullRequest = want.CostPerPullRequest
		}
		require.Equal(t, want, p.Outcomes, p.Project.Name)
	}

	week, err := s.LastWeek(ctx, org)
	require.NoError(t, err)
	require.Equal(t, "0.5", week.Total.CostUSD.String())
}
