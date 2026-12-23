package realtime

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
	"tokevo/core/internal/domain/routing/inferencemetrics"
)

func pinnedPM(id, providerID uint) *domainmodel.ProviderModel {
	pm := realtimePM("gpt-realtime-2.1")
	pm.ID, pm.ProviderID = id, providerID
	return pm
}

func TestCalls_RecordTheOfferingAndProviderTheyWereCreatedOn(t *testing.T) {
	up, url, _ := harness(t)
	up.h.resolver = fakeResolver{models: map[string]*domainmodel.ProviderModel{"gpt-realtime-2.1": pinnedPM(5, 2)}}
	up.callScript = func(send func(v any), _ int) { time.Sleep(50 * time.Millisecond) }
	resp := postCall(t, url, map[string]any{"type": "realtime", "model": "gpt-realtime-2.1"}) //nolint:bodyclose // the post helper closes the body in t.Cleanup
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	rec, found, _ := up.h.loadCall(context.Background(), "rtc_test")
	require.True(t, found)
	require.Equal(t, uint(5), rec.ProviderModelID)
	require.Equal(t, uint(2), rec.ProviderID)
}

func TestHangup_UsesTheRecordedProviderWithoutALookup(t *testing.T) {
	up, url, _ := harness(t)
	up.h.resolver = fakeResolver{fail: true, byID: map[uint]*domainmodel.ProviderModel{5: pinnedPM(5, 2)}}
	require.NoError(t, up.h.saveCall(context.Background(), callRecord{CallID: "rtc_pin", UserID: 7, Model: "gpt-realtime-2.1",
		ProviderModelID: 5, ProviderID: 2, Started: time.Now(), Expires: time.Now().Add(time.Minute)}))
	resp, err := http.Post("http"+strings.TrimPrefix(url, "ws")+"/v1/realtime/calls/rtc_pin/hangup", "application/json", strings.NewReader("{}"))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, []string{"rtc_pin"}, up.hung())
}

func TestSweep_HangsUpAPinnedCallWhoseOfferingStoppedServing(t *testing.T) {
	up, _, _ := harness(t)
	paused := pinnedPM(5, 2)
	at := time.Now()
	paused.PausedAt = &at
	up.h.resolver = fakeResolver{fail: true, byID: map[uint]*domainmodel.ProviderModel{5: paused}}
	require.NoError(t, up.h.saveCall(context.Background(), callRecord{CallID: "rtc_pin", UserID: 7, Model: "gpt-realtime-2.1",
		ProviderModelID: 5, ProviderID: 2, Started: time.Now(), Expires: time.Now().Add(time.Minute)}))
	up.h.sweepOnce(context.Background())
	require.Equal(t, []string{"rtc_pin"}, up.hung())
	_, found, _ := up.h.loadCall(context.Background(), "rtc_pin")
	require.False(t, found)
}

func TestHangup_AnOldRecordFindsItsProviderWithoutASelection(t *testing.T) {
	up, url, _ := harness(t)
	up.h.resolver = fakeResolver{fail: true, inactive: map[string]*domainmodel.ProviderModel{"gpt-old": pinnedPM(5, 2)}}
	pricesource.Install(pricesource.New(pricesource.Offerings, failingPrices{}))
	t.Cleanup(func() { pricesource.Install(nil) })
	require.NoError(t, up.h.saveCall(context.Background(), callRecord{CallID: "rtc_old", UserID: 7, Model: "gpt-old",
		Started: time.Now(), Expires: time.Now().Add(time.Minute)}))
	resp, err := http.Post("http"+strings.TrimPrefix(url, "ws")+"/v1/realtime/calls/rtc_old/hangup", "application/json", strings.NewReader("{}"))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, []string{"rtc_old"}, up.hung())
}

type failingPrices struct{}

func (failingPrices) ResolveMany(context.Context, []*domainmodel.ProviderModel) (map[uint]offeringprice.Resolved, error) {
	return nil, errors.New("price store down")
}

func TestReattach_UsesTheRecordedOfferingAtItsLegacyPriceInEveryMode(t *testing.T) {
	up, _, _ := harness(t)
	pinned := pinnedPM(5, 2)
	other := pinnedPM(9, 3)
	up.h.resolver = fakeResolver{models: map[string]*domainmodel.ProviderModel{"gpt-realtime-2.1": other},
		byID: map[uint]*domainmodel.ProviderModel{5: pinned}}
	t.Cleanup(func() { pricesource.Install(nil) })
	rec := callRecord{CallID: "rtc_pin", Model: "gpt-realtime-2.1", ProviderModelID: 5, ProviderID: 2}

	for _, mode := range []pricesource.Mode{pricesource.Legacy, pricesource.Shadow, pricesource.Offerings} {
		pricesource.Install(pricesource.New(mode, failingPrices{}))
		errs := inferencemetrics.PriceShadowCount(inferencemetrics.PriceStageRoute, inferencemetrics.PriceResultError)
		m, status, problem := up.h.resolveCallModel(context.Background(), rec)
		require.Empty(t, problem, "%s: status %d", mode, status)
		require.Equal(t, uint(5), m.providerModel.ID, "%s: the recorded offering, not routing's pick", mode)
		require.Equal(t, uint(2), m.provider.ID)
		require.Equal(t, pinned.Pricing, m.providerModel.Pricing, "%s: at its provider_models.pricing", mode)
		require.Nil(t, m.providerModel.Offering, "%s: no offering prices", mode)
		require.Equal(t, errs, inferencemetrics.PriceShadowCount(inferencemetrics.PriceStageRoute, inferencemetrics.PriceResultError), "%s: no price read", mode)
	}

	paused := *pinned
	at := time.Now()
	paused.PausedAt = &at
	up.h.resolver = fakeResolver{byID: map[uint]*domainmodel.ProviderModel{5: &paused}}
	_, status, problem := up.h.resolveCallModel(context.Background(), rec)
	require.NotEmpty(t, problem)
	require.Equal(t, http.StatusNotFound, status, "an offering that no longer serves is hung up")
}
