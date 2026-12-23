package catalog

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/catalog/catalogadmin"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type sharedKey struct {
	svc                    *catalogadmin.Service
	db                     *gorm.DB
	one, two               uint
	cheap, expensive, half uint
}

func newSharedKey(t *testing.T, halfActive bool) sharedKey {
	t.Helper()
	svc, repos, db := newCatalogAdmin(t)
	ctx := context.Background()
	var providers [3]uint
	for i := range providers {
		require.NoError(t, db.Raw(`INSERT INTO providers(public_id, kind, display_name) VALUES (?, 'openai', 'P') RETURNING id`, fmt.Sprintf("prov_shared_%d", i)).Scan(&providers[i]).Error)
	}
	k := sharedKey{svc: svc, db: db}
	for i, publicID := range []string{"acme/m", "acme/m-alt"} {
		m := &domainmodel.ModelCatalog{PublicID: publicID, ModelDisplayName: "M"}
		require.NoError(t, repos.Catalogs.Create(ctx, m))
		require.NoError(t, repos.Catalogs.SetLifecycle(ctx, m.ID, domainmodel.LifecycleLive))
		if i == 0 {
			k.one = m.ID
		} else {
			k.two = m.ID
		}
	}
	text := func(amount domainmodel.MicroUSD) domainmodel.Pricing {
		return domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: amount, Currency: "USD"},
			{Unit: domainmodel.Per1KCompletionTokens, Amount: amount, Currency: "USD"}}}
	}
	for i, tc := range []struct {
		model  uint
		price  domainmodel.Pricing
		active bool
		into   *uint
	}{
		{k.one, text(1), true, &k.cheap},
		{k.one, text(9), true, &k.expensive},
		{k.two, domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 5, Currency: "USD"}}}, halfActive, &k.half},
	} {
		model := tc.model
		pm := &domainmodel.ProviderModel{
			PublicID: fmt.Sprintf("pmdl_shared_%d", i), ProviderID: providers[i], Kind: domainmodel.ProviderOpenAI,
			ModelCatalogID: &model, ModelPublicID: "acme/m", ModelDisplayName: "M", ProviderOriginalModelID: fmt.Sprintf("m%d", i),
			Active: true, Pricing: tc.price,
		}
		require.NoError(t, repos.Offerings.Create(ctx, pm))
		if !tc.active {
			require.NoError(t, repos.Offerings.SetActive(ctx, pm.ID, false))
		}
		*tc.into = pm.ID
	}
	return k
}

func (k sharedKey) paused(t *testing.T, id uint) bool {
	t.Helper()
	var n int64
	require.NoError(t, k.db.Raw(`SELECT count(*) FROM provider_models WHERE id = ? AND paused_at IS NOT NULL`, id).Scan(&n).Error)
	return n > 0
}

func TestRoutedGuardChecksEveryModelServingASharedKeyPostgres(t *testing.T) {
	k := newSharedKey(t, true)
	paused := true
	_, err := k.svc.UpdateOffering(context.Background(), "", k.cheap, catalogadmin.OfferingChange{Paused: &paused}, "maintenance")
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
	require.Contains(t, err.Error(), fmt.Sprintf("offering %d", k.half))
	require.False(t, k.paused(t, k.cheap))
}

func TestRoutedGuardSerializesWritesToModelsSharingAKeyPostgres(t *testing.T) {
	k := newSharedKey(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	other := k.db.WithContext(ctx).Begin()
	require.NoError(t, other.Error)
	defer other.Rollback()
	var locked []uint
	require.NoError(t, other.Raw(`SELECT id FROM model_catalogs WHERE id = ? FOR UPDATE`, k.two).Scan(&locked).Error)
	require.Len(t, locked, 1)
	var otherPID int64
	require.NoError(t, other.Raw(`SELECT pg_backend_pid()`).Scan(&otherPID).Error)

	done := make(chan error, 1)
	go func() {
		paused := true
		_, err := k.svc.UpdateOffering(ctx, "", k.cheap, catalogadmin.OfferingChange{Paused: &paused}, "maintenance")
		done <- err
	}()

	deadline := time.Now().Add(30 * time.Second)
	for {
		var waiting int64
		require.NoError(t, k.db.WithContext(ctx).Raw(
			`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND ? = ANY(pg_blocking_pids(pid))`, otherPID).Scan(&waiting).Error)
		if waiting > 0 {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the pause finished (%v) without waiting for the lock of model two, which serves the shared key", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the pause never waited for model two's lock")
		}
		time.Sleep(20 * time.Millisecond)
	}

	require.NoError(t, other.Exec(`UPDATE provider_models SET active = true WHERE id = ?`, k.half).Error)
	require.NoError(t, other.Commit().Error)

	select {
	case err := <-done:
		require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
		require.True(t, strings.Contains(err.Error(), fmt.Sprintf("offering %d", k.half)), "got %v", err)
	case <-ctx.Done():
		t.Fatal("the pause never finished")
	}
	require.False(t, k.paused(t, k.cheap))
}

func holdModelLock(t *testing.T, ctx context.Context, db *gorm.DB, id uint) (*gorm.DB, int64) {
	t.Helper()
	tx := db.WithContext(ctx).Begin()
	require.NoError(t, tx.Error)
	var locked []uint
	require.NoError(t, tx.Raw(`SELECT id FROM model_catalogs WHERE id = ? FOR UPDATE`, id).Scan(&locked).Error)
	require.Len(t, locked, 1)
	var pid int64
	require.NoError(t, tx.Raw(`SELECT pg_backend_pid()`).Scan(&pid).Error)
	return tx, pid
}

func waitBlockedBy(t *testing.T, ctx context.Context, db *gorm.DB, pid int64, done <-chan error, what string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		var waiting int64
		require.NoError(t, db.WithContext(ctx).Raw(
			`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND ? = ANY(pg_blocking_pids(pid))`, pid).Scan(&waiting).Error)
		if waiting > 0 {
			return
		}
		select {
		case err := <-done:
			t.Fatalf("%s finished (%v) without waiting for the held model lock", what, err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never waited for the held model lock", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

type unlinkedKey struct {
	svc              *catalogadmin.Service
	db               *gorm.DB
	model            uint
	promptOnly, bare uint
}

func newUnlinkedKey(t *testing.T, promptActive bool) unlinkedKey {
	t.Helper()
	svc, repos, db := newCatalogAdmin(t)
	ctx := context.Background()
	var providers [2]uint
	for i := range providers {
		require.NoError(t, db.Raw(`INSERT INTO providers(public_id, kind, display_name) VALUES (?, 'openai', 'P') RETURNING id`, fmt.Sprintf("prov_unlinked_%d", i)).Scan(&providers[i]).Error)
	}
	m := &domainmodel.ModelCatalog{PublicID: "acme/u", ModelDisplayName: "U"}
	require.NoError(t, repos.Catalogs.Create(ctx, m))
	require.NoError(t, repos.Catalogs.SetLifecycle(ctx, m.ID, domainmodel.LifecycleLive))
	k := unlinkedKey{svc: svc, db: db, model: m.ID}
	prompt := &domainmodel.ProviderModel{PublicID: "pmdl_unlinked_p", ProviderID: providers[0], Kind: domainmodel.ProviderOpenAI,
		ModelCatalogID: &m.ID, ModelPublicID: "acme/u", ModelDisplayName: "U", ProviderOriginalModelID: "u-prompt", Active: true,
		Pricing: domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 5, Currency: "USD"}}}}
	require.NoError(t, repos.Offerings.Create(ctx, prompt))
	if !promptActive {
		require.NoError(t, repos.Offerings.SetActive(ctx, prompt.ID, false))
	}
	bare := &domainmodel.ProviderModel{PublicID: "pmdl_unlinked_b", ProviderID: providers[1], Kind: domainmodel.ProviderOpenAI,
		ModelPublicID: "acme/u", ModelDisplayName: "U", ProviderOriginalModelID: "u-bare", Active: true,
		Pricing: domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 1, Currency: "USD"},
			{Unit: domainmodel.Per1KCompletionTokens, Amount: 1, Currency: "USD"}}}}
	require.NoError(t, repos.Offerings.Create(ctx, bare))
	k.promptOnly, k.bare = prompt.ID, bare.ID
	return k
}

func (k unlinkedKey) state(t *testing.T) (paused, active bool) {
	t.Helper()
	var row struct {
		Paused bool
		Active bool
	}
	require.NoError(t, k.db.Raw(`SELECT paused_at IS NOT NULL AS paused, active FROM provider_models WHERE id = ?`, k.bare).Scan(&row).Error)
	return row.Paused, row.Active
}

func TestRoutedGuardProtectsAnOfferingWithNoModelPostgres(t *testing.T) {
	k := newUnlinkedKey(t, true)
	paused, inactive := true, false
	_, err := k.svc.UpdateOffering(context.Background(), "", k.bare, catalogadmin.OfferingChange{Paused: &paused}, "maintenance")
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
	require.Contains(t, err.Error(), fmt.Sprintf("offering %d", k.promptOnly))
	_, err = k.svc.UpdateOffering(context.Background(), "", k.bare, catalogadmin.OfferingChange{Active: &inactive}, "retire")
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
	p, a := k.state(t)
	require.False(t, p)
	require.True(t, a)
}

func TestRoutedGuardSerializesAnUnlinkedPauseWithTheKeysModelPostgres(t *testing.T) {
	k := newUnlinkedKey(t, true)
	require.NoError(t, k.db.Exec(`UPDATE provider_models SET pricing = ? WHERE id = ?`,
		`{"lines":[{"unit":"per_1k_prompt_tokens","amount_micro_usd":9,"currency":"USD"},{"unit":"per_1k_completion_tokens","amount_micro_usd":9,"currency":"USD"}]}`, k.promptOnly).Error)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	other, pid := holdModelLock(t, ctx, k.db, k.model)
	defer other.Rollback()

	done := make(chan error, 1)
	go func() {
		paused := true
		_, err := k.svc.UpdateOffering(ctx, "", k.bare, catalogadmin.OfferingChange{Paused: &paused}, "maintenance")
		done <- err
	}()
	waitBlockedBy(t, ctx, k.db, pid, done, "the unlinked offering's pause")

	require.NoError(t, other.Exec(`UPDATE provider_models SET pricing = ? WHERE id = ?`,
		`{"lines":[{"unit":"per_1k_prompt_tokens","amount_micro_usd":5,"currency":"USD"}]}`, k.promptOnly).Error)
	require.NoError(t, other.Commit().Error)
	select {
	case err := <-done:
		require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
		require.Contains(t, err.Error(), fmt.Sprintf("offering %d", k.promptOnly))
	case <-ctx.Done():
		t.Fatal("the pause never finished")
	}
	p, _ := k.state(t)
	require.False(t, p)
}

func TestGoLiveChecksEveryCatalogServingTheKeyPostgres(t *testing.T) {
	k := newSharedKey(t, true)
	ctx := context.Background()
	require.NoError(t, k.db.Exec(`UPDATE model_catalogs SET lifecycle = 'retired', active = false WHERE id = ?`, k.one).Error)
	require.NoError(t, k.db.Exec(`UPDATE provider_models SET paused_at = now(), paused_reason = 'admin' WHERE id = ?`, k.cheap).Error)
	_, _, err := k.svc.ChangeLifecycle(ctx, "", k.one, domainmodel.LifecycleLive, "relaunch")
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
	require.Contains(t, err.Error(), fmt.Sprintf("offering %d (m2)", k.half))
	var lifecycle string
	require.NoError(t, k.db.Raw(`SELECT lifecycle FROM model_catalogs WHERE id = ?`, k.one).Scan(&lifecycle).Error)
	require.Equal(t, "retired", lifecycle)
}

func (k sharedKey) lifecycle(t *testing.T, id uint) string {
	t.Helper()
	var lifecycle string
	require.NoError(t, k.db.Raw(`SELECT lifecycle FROM model_catalogs WHERE id = ?`, id).Scan(&lifecycle).Error)
	return lifecycle
}

func (k sharedKey) active(t *testing.T, id uint) bool {
	t.Helper()
	var active bool
	require.NoError(t, k.db.Raw(`SELECT active FROM provider_models WHERE id = ?`, id).Scan(&active).Error)
	return active
}

func TestRoutedGuardProtectsAFallbackRateFromANonLiveModelPostgres(t *testing.T) {
	k := newSharedKey(t, true)
	ctx := context.Background()
	require.NoError(t, k.db.Exec(`UPDATE model_catalogs SET lifecycle = 'retired', active = false WHERE id = ?`, k.one).Error)
	require.NoError(t, k.db.Exec(`UPDATE provider_models SET pricing = '{"lines":[]}' WHERE id = ?`, k.half).Error)
	inactive := false
	_, err := k.svc.UpdateOffering(ctx, "", k.cheap, catalogadmin.OfferingChange{Active: &inactive}, "off")
	require.NoError(t, err)

	promptOnly := domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 9, Currency: "USD"}}}
	_, err = k.svc.AppendSellPrice(ctx, "", k.one, &k.expensive, promptOnly, "prompt only")
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
	require.Contains(t, err.Error(), fmt.Sprintf("offering %d", k.half))
	var sells int64
	require.NoError(t, k.db.Raw(`SELECT count(*) FROM model_sell_prices WHERE provider_model_id = ?`, k.expensive).Scan(&sells).Error)
	require.Zero(t, sells, "a refused override left a sell version")

	_, err = k.svc.UpdateOffering(ctx, "", k.expensive, catalogadmin.OfferingChange{Active: &inactive}, "off")
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
	require.Contains(t, err.Error(), fmt.Sprintf("offering %d", k.half))
	require.True(t, k.active(t, k.expensive))
}

func TestRetiringChecksTheRoutesThatSurviveOnOtherCatalogsPostgres(t *testing.T) {
	ctx := context.Background()
	k := newSharedKey(t, true)
	_, _, err := k.svc.ChangeLifecycle(ctx, "", k.one, domainmodel.LifecycleRetired, "sunset")
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
	require.Contains(t, err.Error(), fmt.Sprintf("offering %d (m2)", k.half))
	require.Equal(t, "live", k.lifecycle(t, k.one))

	alone := newSharedKey(t, false)
	_, _, err = alone.svc.ChangeLifecycle(ctx, "", alone.one, domainmodel.LifecycleRetired, "sunset")
	require.NoError(t, err)
	require.Equal(t, "retired", alone.lifecycle(t, alone.one))
}

func TestRenamingADraftKeepsTheRoutesOfItsOldKeyBillablePostgres(t *testing.T) {
	k := newSharedKey(t, true)
	ctx := context.Background()
	require.NoError(t, k.db.Exec(`UPDATE model_catalogs SET lifecycle = 'draft', active = false WHERE id = ?`, k.one).Error)
	require.NoError(t, k.db.Exec(`UPDATE provider_models SET pricing = '{"lines":[]}' WHERE id = ?`, k.half).Error)
	keyed := func(id uint) string {
		var key string
		require.NoError(t, k.db.Raw(`SELECT model_public_id FROM provider_models WHERE id = ?`, id).Scan(&key).Error)
		return key
	}
	publicID := func() string {
		var id string
		require.NoError(t, k.db.Raw(`SELECT public_id FROM model_catalogs WHERE id = ?`, k.one).Scan(&id).Error)
		return id
	}

	newID := "acme/m-renamed"
	_, err := k.svc.UpdateModel(ctx, "", k.one, catalogadmin.ModelAttributes{PublicID: &newID}, "rename")
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
	require.Contains(t, err.Error(), fmt.Sprintf("offering %d", k.half))
	require.Equal(t, "acme/m", publicID())
	require.Equal(t, "acme/m", keyed(k.cheap))
	require.Equal(t, "acme/m", keyed(k.expensive))

	require.NoError(t, k.db.Exec(`UPDATE provider_models SET pricing = '{"lines":[{"unit":"per_1k_prompt_tokens","amount_micro_usd":5,"currency":"USD"},{"unit":"per_1k_completion_tokens","amount_micro_usd":5,"currency":"USD"}]}' WHERE id = ?`, k.half).Error)
	_, err = k.svc.UpdateModel(ctx, "", k.one, catalogadmin.ModelAttributes{PublicID: &newID}, "rename")
	require.NoError(t, err)
	require.Equal(t, newID, publicID())
	require.Equal(t, newID, keyed(k.cheap))
}
