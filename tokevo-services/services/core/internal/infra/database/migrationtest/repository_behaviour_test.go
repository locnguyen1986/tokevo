package migrationtest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/insights/outcome"
	"tokevo/core/internal/domain/limits/budgetalerts"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/claudepool"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/infra/database/repository/billing/billingbreakerrepo"
	"tokevo/core/internal/infra/database/repository/billing/billingsettlerepo"
	"tokevo/core/internal/infra/database/repository/catalog/modelrepo"
	"tokevo/core/internal/infra/database/repository/insights/insightsummaryrepo"
	"tokevo/core/internal/infra/database/repository/insights/outcomerepo"
	"tokevo/core/internal/infra/database/repository/limits/budgetalertrepo"
	"tokevo/core/internal/infra/database/repository/people/organizationrepo"
	"tokevo/core/internal/infra/database/repository/routing/claudepoolrepo"
	"tokevo/core/internal/infra/database/repository/usage/tokenusagerepo"
	"tokevo/core/internal/infra/database/transaction"
)

// migratedGorm is a schema with every migration applied, and the pooled handle
// the repositories use.
func migratedGorm(t *testing.T) (*Harness, *gorm.DB) {
	t.Helper()
	h := New(t)
	require.NoError(t, h.M.Up())
	db, err := gorm.Open(postgres.Open(BoundDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	t.Cleanup(func() {
		if conn, err := db.DB(); err == nil {
			_ = conn.Close()
		}
	})
	return h, db
}

// Budget alerts go to people who still have access to the organization.
func TestBudgetAlertRecipientsAreActiveMembers(t *testing.T) {
	h, db := migratedGorm(t)
	owner, former, member, left, stranger := seedUser(t, h, "owner"), seedUser(t, h, "former"), seedUser(t, h, "member"), seedUser(t, h, "left"), seedUser(t, h, "stranger")
	h.Exec(t, `UPDATE users SET email = subject || '@example.com'`)
	org := seedOrg(t, h, "org_alerts", "alerts", &owner)
	seedMember(t, h, org, owner, "admin")
	seedMember(t, h, org, former, "admin")
	seedMember(t, h, org, member, "member")
	seedMember(t, h, org, left, "member")
	h.Exec(t, `UPDATE organization_members SET disabled_at = now() WHERE user_id IN ($1, $2)`, former, left)
	var team uint
	require.NoError(t, h.DB.QueryRow(`INSERT INTO teams(public_id, organization_id, name, slug, kind_id)
		SELECT 'team_alerts', $1, 'T', 't', min(id) FROM team_kinds RETURNING id`, org).Scan(&team))
	for _, id := range []int64{member, left, stranger} {
		h.Exec(t, `INSERT INTO team_members(public_id, team_id, user_id) VALUES ($3, $1, $2)`, team, id, "tm_"+itoa(id))
	}
	repo := budgetalertrepo.NewRepository(transaction.NewDatabase(db))
	recipients := func(subject string, policy usagelimits.Policy) []string {
		orgID := uint(org)
		event := budgetalerts.Pending{Policy: policy}
		event.Event.OrganizationID, event.Event.SubjectKey = &orgID, subject
		got, err := repo.Recipients(context.Background(), event)
		require.NoError(t, err)
		var emails []string
		for _, r := range got {
			emails = append(emails, strings.TrimSuffix(r.Email, "@example.com"))
		}
		return emails
	}
	require.Equal(t, []string{"owner", "member"}, recipients("team:x", usagelimits.Policy{ScopeKind: usagelimits.ScopeTeam, ScopeID: &team}))
	require.Equal(t, []string{"owner", "member"}, recipients(fmt.Sprintf("user:%d", member), usagelimits.Policy{}))
	require.Equal(t, []string{"owner"}, recipients(fmt.Sprintf("user:%d", left), usagelimits.Policy{}))
	require.Equal(t, []string{"owner"}, recipients(fmt.Sprintf("user:%d", stranger), usagelimits.Policy{}))
}

// Two workers that hold the same owed trip count it once, and a trip that fails
// leaves the row owed.
func TestAnOwedBreakerTripIsCountedOnce(t *testing.T) {
	h, db := migratedGorm(t)
	tdb := transaction.NewDatabase(db)
	work, breaker := billingsettlerepo.NewPostgresRepository(tdb), billingbreakerrepo.NewPostgresRepository(tdb)
	ctx, id, key := context.Background(), uuid.New(), breakerKey()
	seedAttempt(t, h, id.String(), "LIMIT_RESERVED", "CREDIT_AUTHORIZED", uuid.New(), "1")
	h.Exec(t, `INSERT INTO billing_breaker_work(execution_id, child_seq, route_producer, provider_key, pricing_version, excess, reason)
		VALUES ($1, 1, $2, $3, $4, 0.25, 'overage')`, id, string(key.Producer), key.Provider, key.PricingVersion)
	excess := decimal.RequireFromString("0.25")

	_, err := work.Discharge(ctx, id, 1, nowUTC(), func(ctx context.Context) error {
		_, err := breaker.Trip(ctx, key, nowUTC(), excess, "overage")
		require.NoError(t, err)
		return errors.New("lost after the trip")
	})
	require.Error(t, err)
	require.Zero(t, h.QueryInt(t, `SELECT count(*) FROM billing_breaker_work WHERE completed_at IS NOT NULL`))
	_, found, err := breaker.Get(ctx, key)
	require.NoError(t, err)
	require.False(t, found, "the trip is undone with the row")

	var wg sync.WaitGroup
	done := make([]bool, 4)
	for i := range done {
		wg.Go(func() {
			ok, err := work.Discharge(ctx, id, 1, nowUTC(), func(ctx context.Context) error {
				time.Sleep(50 * time.Millisecond)
				_, err := breaker.Trip(ctx, key, nowUTC(), excess, "overage")
				return err
			})
			done[i] = ok && err == nil
		})
	}
	wg.Wait()
	state, _, err := breaker.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, int64(1), state.Overages)
	require.Len(t, slices.DeleteFunc(done, func(ok bool) bool { return !ok }), 1)
}

// Every allowed email domain matches, and matches literally.
func TestListUsersByEmailDomains(t *testing.T) {
	h, db := migratedGorm(t)
	for name, email := range map[string]string{"a": "a@one.example", "b": "B@Two.Example", "c": "c@other.example", "d": "d@axb.example"} {
		id := seedUser(t, h, name)
		h.Exec(t, `UPDATE users SET email = $2 WHERE id = $1`, id, email)
	}
	repo := organizationrepo.NewPostgresRepository(transaction.NewDatabase(db))
	for _, test := range []struct {
		domains []string
		want    []string
	}{
		{[]string{"one.example"}, []string{"a@one.example"}},
		{[]string{"one.example", "two.example"}, []string{"B@Two.Example", "a@one.example"}},
		{[]string{"a_b.example"}, nil},
	} {
		users, err := repo.ListUsersByEmailDomains(context.Background(), test.domains)
		require.NoError(t, err)
		var emails []string
		for _, u := range users {
			emails = append(emails, u.Email)
		}
		slices.Sort(emails)
		require.Equal(t, test.want, emails)
	}
}

// Clearing a provider's key, hint, metadata or headers is stored, and an edit
// does not write the sync time.
func TestProviderUpdateStoresClearedFields(t *testing.T) {
	h, db := migratedGorm(t)
	repo := modelrepo.NewProviderGormRepository(transaction.NewDatabase(db))
	ctx, hint := context.Background(), "...1234"
	p := &domainmodel.Provider{PublicID: "prov_clear", DisplayName: "P", Kind: domainmodel.ProviderCustom, BaseURL: "http://x",
		EncryptedAPIKey: "sealed", APIKeyHint: &hint, Metadata: map[string]string{"note": "n"},
		UpstreamHeaders: map[string]string{"X-A": "1"}, Active: true}
	require.NoError(t, repo.Create(ctx, p))
	h.Exec(t, `UPDATE providers SET last_synced_at = now() WHERE id = $1`, p.ID)
	p.EncryptedAPIKey, p.APIKeyHint, p.Metadata, p.UpstreamHeaders, p.Active = "", nil, nil, nil, false
	require.NoError(t, repo.Update(ctx, p))
	got, err := repo.FindByID(ctx, p.ID)
	require.NoError(t, err)
	require.Empty(t, got.EncryptedAPIKey)
	require.Nil(t, got.APIKeyHint)
	require.Empty(t, got.Metadata)
	require.Empty(t, got.UpstreamHeaders)
	require.False(t, got.Active)
	require.Equal(t, "P", got.DisplayName)
	require.NotNil(t, got.LastSyncedAt)
}

// A re-seal computed from a secret that has since been replaced changes nothing.
func TestClaudePoolRekeyKeepsANewerSecret(t *testing.T) {
	h, db := migratedGorm(t)
	user := seedUser(t, h, "pool")
	org := seedOrg(t, h, "org_pool", "pool", &user)
	h.Exec(t, `INSERT INTO claude_pool_credentials(id, organization_id, created_by, token_type, ciphertext, key_id) VALUES (1, $1, $2, 'api_key', 'new', 'v1')`, org, user)
	repo := claudepoolrepo.NewPostgresRepository(db)
	changed, err := repo.UpdateCiphertext(context.Background(), claudepool.Credential{ID: 1, Ciphertext: "old", KeyID: "v1"}, "old-resealed", "v2")
	require.NoError(t, err)
	require.False(t, changed)
	changed, err = repo.UpdateCiphertext(context.Background(), claudepool.Credential{ID: 1, Ciphertext: "new", KeyID: "v1"}, "new-resealed", "v2")
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, int64(1), h.QueryInt(t, `SELECT count(*) FROM claude_pool_credentials WHERE ciphertext = 'new-resealed' AND key_id = 'v2'`))
}

// Several invite rows for one email count the person's usage once.
func TestInternalLeaderboardCountsAnInvitedUserOnce(t *testing.T) {
	h, db := migratedGorm(t)
	invited, pending := seedUser(t, h, "invited"), seedUser(t, h, "pending")
	h.Exec(t, `UPDATE users SET email = subject || '@guest.example'`)
	for i, row := range []struct{ email, status, deleted string }{
		{"invited@guest.example", "approved", "NULL"}, {"Invited@guest.example", "approved", "now()"},
		{"invited@guest.example", "rejected", "now()"}, {"pending@guest.example", "pending", "NULL"},
		{"pending@guest.example", "approved", "now()"},
	} {
		h.Exec(t, fmt.Sprintf(`INSERT INTO invite_requests(id, email, status, deleted_at, created_by) VALUES ('inv_%d', '%s', '%s', %s, %d)`,
			i, row.email, row.status, row.deleted, invited))
	}
	for _, id := range []int64{invited, pending} {
		h.Exec(t, `INSERT INTO token_usage(user_id, model, provider, prompt_tokens, completion_tokens, total_tokens, estimated_cost_usd) VALUES ($1, 'm', 'p', 60, 40, 100, 1)`, itoa(id))
	}
	repo := tokenusagerepo.NewTokenUsageGormRepository(db)
	now := time.Now().UTC()
	entries, total, err := repo.GetLeaderboard(context.Background(), tokenusage.LeaderboardFilter{
		StartDate: now.Add(-time.Hour), EndDate: now.Add(time.Hour), InternalOnly: true, Limit: 10})
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, entries, 1)
	require.Equal(t, int64(100), entries[0].TotalTokens)
	require.Equal(t, int64(1), entries[0].RequestCount)
}

// Refresh work of an installation the operator no longer approves takes no
// slot, and a settled pull request is not refreshed every hour.
func TestGitHubJobsAreApprovedAndUnsettled(t *testing.T) {
	h, db := migratedGorm(t)
	user := seedUser(t, h, "gh")
	org := seedOrg(t, h, "org_gh", "gh", &user)
	for _, id := range []int64{1, 2} {
		h.Exec(t, `INSERT INTO github_installations(id, organization_id, approved_by, reporter_ns, required_checks) VALUES ($1, $2, $3, 'ns', '[]')`, id, org, user)
	}
	for n := range 6 {
		h.Exec(t, `INSERT INTO github_evidence_queue(installation_id, repository, pr_number, available_at) VALUES (2, 'o/r', $1, now() - interval '1 day')`, n+1)
	}
	for n, row := range []string{
		`'pending', NULL, now() - interval '2 hours'`,                        // 1 open
		`'pending', now() - interval '3 days', now() - interval '2 hours'`,   // 2 merged, being observed
		`'pending', now() - interval '15 days', now() - interval '2 days'`,   // 3 observation over, not yet read
		`'pending', now() - interval '30 days', now() - interval '2 hours'`,  // 4 observed without green checks
		`'accepted', now() - interval '30 days', now() - interval '2 hours'`, // 5
		`'rejected', NULL, now() - interval '2 hours'`,                       // 6
		`'pending', NULL, now()`,                                             // 7 just read
	} {
		h.Exec(t, fmt.Sprintf(`INSERT INTO github_pr_evidence(installation_id, repository, pr_number, state, merged_at, refreshed_at) VALUES (1, 'o/r', %d, %s)`, n+1, row))
	}
	repo := outcomerepo.NewRepository(db)
	jobs, err := repo.GitHubJobs(context.Background(), map[int64]int64{1: org, 2: org + 1})
	require.NoError(t, err)
	var got []int64
	for _, j := range jobs {
		require.Equal(t, int64(1), j.InstallationID)
		got = append(got, j.PRNumber)
	}
	slices.Sort(got)
	require.Equal(t, []int64{1, 2, 3}, got)
	none, err := repo.GitHubJobs(context.Background(), nil)
	require.NoError(t, err)
	require.Equal(t, []outcome.GitHubJob{}, none)
}

// A session's count of prompts waiting for a summary follows their deletion.
func TestSweepingCapturesUpdatesThePendingCount(t *testing.T) {
	h, db := migratedGorm(t)
	user := seedUser(t, h, "sweep")
	org := seedOrg(t, h, "org_sweep", "sweep", &user)
	session := strings.Repeat("a", 64)
	h.Exec(t, `INSERT INTO client_sessions(id, organization_id, user_id, client_name, session_id, source, started_at, last_seen_at)
		VALUES ($3, $1, $2, 'claude-code', 'x', 'api', now(), now())`, org, user, session)
	h.Exec(t, `INSERT INTO client_session_summaries(session_row_id, organization_id, user_id, prompts_pending) VALUES ($3, $1, $2, 2)`, org, user, session)
	for i, age := range []string{"40 days", "1 hour"} {
		h.Exec(t, `INSERT INTO client_prompt_captures(event_id, organization_id, user_id, session_row_id, occurred_at, prompt, created_at)
			VALUES ($1, $2, $3, $5, now(), 'p', now() - $4::interval)`, fmt.Sprintf("%064d", i), org, user, age, session)
	}
	n, err := insightsummaryrepo.NewRepository(db).SweepCaptures(context.Background(), time.Now().Add(-30*24*time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	require.Equal(t, int64(1), h.QueryInt(t, `SELECT prompts_pending FROM client_session_summaries WHERE session_row_id = $1`, session))
}
