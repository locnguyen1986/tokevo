package models

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/catalog/catalogadmin"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	requestmodels "tokevo/core/internal/requests/models"
)

type fakeCatalogAdmin struct {
	err           error
	actor         string
	expectedOpen  *uint
	expectedPrice *domainmodel.Pricing
	remapped      uint
	upstream      *string
}

func (f *fakeCatalogAdmin) model() *domainmodel.ModelCatalog {
	return &domainmodel.ModelCatalog{ID: 1, PublicID: "acme/m", Lifecycle: domainmodel.LifecycleDraft}
}

func (f *fakeCatalogAdmin) offering() *domainmodel.ProviderModel {
	id := uint(1)
	return &domainmodel.ProviderModel{ID: 10, ModelCatalogID: &id, ProviderID: 7, Active: true}
}

func (f *fakeCatalogAdmin) ListModels(context.Context, catalogadmin.ListFilter) ([]catalogadmin.ModelSummary, error) {
	return []catalogadmin.ModelSummary{{Model: f.model()}}, f.err
}
func (f *fakeCatalogAdmin) CreateModel(_ context.Context, actor string, _ catalogadmin.CreateModelInput) (*domainmodel.ModelCatalog, error) {
	f.actor = actor
	return f.model(), f.err
}
func (f *fakeCatalogAdmin) GetModel(context.Context, uint) (*catalogadmin.ModelView, error) {
	return &catalogadmin.ModelView{Model: f.model(), Offerings: []catalogadmin.OfferingView{{Offering: f.offering()}}}, f.err
}
func (f *fakeCatalogAdmin) UpdateModel(_ context.Context, actor string, _ uint, _ catalogadmin.ModelAttributes, _ string) (*domainmodel.ModelCatalog, error) {
	f.actor = actor
	return f.model(), f.err
}
func (f *fakeCatalogAdmin) ChangeLifecycle(context.Context, string, uint, domainmodel.Lifecycle, string) (*domainmodel.ModelCatalog, []string, error) {
	return f.model(), nil, f.err
}
func (f *fakeCatalogAdmin) MapDiscovered(context.Context, string, uint, uint, bool, string) (*domainmodel.ProviderModel, error) {
	return f.offering(), f.err
}
func (f *fakeCatalogAdmin) RemapDiscovered(_ context.Context, _ string, _, _, offeringID uint, _ string) (*domainmodel.ProviderModel, error) {
	f.remapped = offeringID
	return f.offering(), f.err
}
func (f *fakeCatalogAdmin) UpdateOffering(_ context.Context, _ string, _ uint, ch catalogadmin.OfferingChange, _ string) (*domainmodel.ProviderModel, error) {
	f.upstream = ch.ExpectedUpstreamModelID
	return f.offering(), f.err
}
func (f *fakeCatalogAdmin) Reorder(context.Context, string, uint, []uint, string) (*catalogadmin.ReorderResult, error) {
	return &catalogadmin.ReorderResult{Offerings: []*domainmodel.ProviderModel{f.offering()}}, f.err
}
func (f *fakeCatalogAdmin) SellPriceHistory(context.Context, uint) (*catalogadmin.SellHistory, error) {
	return &catalogadmin.SellHistory{}, f.err
}
func (f *fakeCatalogAdmin) AppendSellPriceIfOpen(_ context.Context, _ string, _ uint, _, expectedOpen *uint, upstream *string, _ domainmodel.Pricing, _ string) (*domainmodel.SellPriceVersion, error) {
	f.expectedOpen, f.upstream = expectedOpen, upstream
	return &domainmodel.SellPriceVersion{ID: 3, ModelCatalogID: 1}, f.err
}
func (f *fakeCatalogAdmin) PreviewPrice(context.Context, uint, *uint, domainmodel.Pricing) (*offeringprice.PreviewResult, []uint, error) {
	return &offeringprice.PreviewResult{}, []uint{10}, f.err
}
func (f *fakeCatalogAdmin) CloseSellOverrideIfOpen(_ context.Context, _ string, _ uint, expectedOpen *uint, _ string) (*domainmodel.ProviderModel, error) {
	f.expectedOpen = expectedOpen
	return f.offering(), f.err
}
func (f *fakeCatalogAdmin) SetUnlinkedOfferingPrice(_ context.Context, _ string, _ uint, expected domainmodel.Pricing, upstream *string, _ domainmodel.Pricing, _ string) (*domainmodel.ProviderModel, error) {
	f.expectedPrice, f.upstream = &expected, upstream
	return f.offering(), f.err
}
func (f *fakeCatalogAdmin) CostHistory(context.Context, uint) ([]domainmodel.CostVersion, error) {
	return nil, f.err
}
func (f *fakeCatalogAdmin) AppendManualCost(context.Context, string, uint, domainmodel.Pricing, string) (*domainmodel.CostVersion, error) {
	return &domainmodel.CostVersion{ID: 4, Source: domainmodel.CostSourceManual}, f.err
}
func (f *fakeCatalogAdmin) RevertCostToSynced(context.Context, string, uint, string) (*domainmodel.ProviderModel, error) {
	return f.offering(), f.err
}
func (f *fakeCatalogAdmin) Discovery(context.Context, domainmodel.InboxView, *uint) ([]domainmodel.InboxRow, error) {
	return nil, f.err
}
func (f *fakeCatalogAdmin) Publish(_ context.Context, actor string, _ uint, models []catalogadmin.PricedModel, _ string) ([]catalogadmin.PublishedModel, error) {
	f.actor = actor
	out := []catalogadmin.PublishedModel{}
	for _, m := range models {
		out = append(out, catalogadmin.PublishedModel{UpstreamID: m.UpstreamID, PublicID: "acme/" + m.UpstreamID})
	}
	return append(out, catalogadmin.PublishedModel{UpstreamID: "broken", Err: errors.New("secret detail")}), f.err
}
func (f *fakeCatalogAdmin) IgnoreDiscovered(context.Context, string, uint, string) (*domainmodel.DiscoveredModel, error) {
	return &domainmodel.DiscoveredModel{ID: 5}, f.err
}
func (f *fakeCatalogAdmin) DecideCost(context.Context, string, uint, bool, catalogadmin.SeenCosts, string) (*domainmodel.DiscoveredModel, error) {
	return &domainmodel.DiscoveredModel{ID: 5}, f.err
}
func (f *fakeCatalogAdmin) OfferingViews(_ context.Context, pms []*domainmodel.ProviderModel) ([]catalogadmin.OfferingView, error) {
	out := []catalogadmin.OfferingView{}
	for _, pm := range pms {
		out = append(out, catalogadmin.OfferingView{Offering: pm})
	}
	return out, nil
}

func newCatalogAdminEngine(t *testing.T, svc *fakeCatalogAdmin) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: 42}})
		c.Next()
	})
	route := NewAdminModelRoute(nil, nil, nil, nil, &CatalogAdminHandler{svc: svc}, nil)
	route.RegisterRouter(engine.Group("/v1/admin"))
	return engine
}

func serve(engine *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	engine.ServeHTTP(rec, req)
	return rec
}

func typedErr(typ platformerrors.ErrorType) error {
	return platformerrors.NewError(context.Background(), platformerrors.LayerDomain, typ, "refused", nil, "test")
}

const manage = "/v1/admin/models/manage"

var pricingJSON = `{"lines":[{"unit":"per_1k_prompt_tokens","amount_micro_usd":5,"currency":"USD"}]}`

var catalogRoutes = []struct {
	method, path, body string
	success            int
	errs               []platformerrors.ErrorType
}{
	{http.MethodGet, manage + "/models?lifecycle=draft", "", http.StatusOK, []platformerrors.ErrorType{platformerrors.ErrorTypeValidation}},
	{http.MethodPost, manage + "/models", `{"public_id":"acme/new","reason":"r"}`, http.StatusCreated,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeValidation, platformerrors.ErrorTypeConflict}},
	{http.MethodPost, manage + "/publish", `{"provider_id":7,"reason":"r","models":[{"model_id":"m","price":{"lines":[]}}]}`, http.StatusOK,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeValidation}},
	{http.MethodGet, manage + "/models/1", "", http.StatusOK, []platformerrors.ErrorType{platformerrors.ErrorTypeNotFound}},
	{http.MethodPatch, manage + "/models/1", `{"display_name":"M","reason":"r"}`, http.StatusOK,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeValidation, platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict}},
	{http.MethodPost, manage + "/models/1/lifecycle", `{"to":"live","reason":"r"}`, http.StatusOK,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict}},
	{http.MethodPost, manage + "/models/1/offerings", `{"discovered_model_id":5,"active":true,"reason":"r"}`, http.StatusCreated,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict}},
	{http.MethodPatch, manage + "/offerings/10", `{"paused":true,"reason":"r"}`, http.StatusOK,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeValidation, platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict}},
	{http.MethodPut, manage + "/models/1/offering-order", `{"offering_ids":[10],"reason":"r"}`, http.StatusOK,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeValidation, platformerrors.ErrorTypeNotFound}},
	{http.MethodGet, manage + "/models/1/prices", "", http.StatusOK, []platformerrors.ErrorType{platformerrors.ErrorTypeNotFound}},
	{http.MethodPost, manage + "/models/1/prices", `{"price":` + pricingJSON + `,"reason":"r"}`, http.StatusCreated,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeValidation, platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict}},
	{http.MethodPost, manage + "/models/1/prices/preview", `{"price":` + pricingJSON + `}`, http.StatusOK,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeValidation, platformerrors.ErrorTypeNotFound}},
	{http.MethodDelete, manage + "/offerings/10/sell-override", `{"expected_open_version_id":7,"reason":"r"}`, http.StatusOK,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict}},
	{http.MethodPut, manage + "/offerings/10/price", `{"expected_price":{"lines":[]},"price":` + pricingJSON + `,"reason":"r"}`, http.StatusOK,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeValidation, platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict}},
	{http.MethodGet, manage + "/offerings/10/costs", "", http.StatusOK, []platformerrors.ErrorType{platformerrors.ErrorTypeNotFound}},
	{http.MethodPost, manage + "/offerings/10/costs", `{"price":` + pricingJSON + `,"reason":"r"}`, http.StatusCreated,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeValidation, platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict}},
	{http.MethodDelete, manage + "/offerings/10/costs/manual", `{"reason":"r"}`, http.StatusOK,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict}},
	{http.MethodGet, manage + "/discovery?view=new", "", http.StatusOK, []platformerrors.ErrorType{platformerrors.ErrorTypeValidation}},
	{http.MethodPost, manage + "/discovery/5/ignore", `{"reason":"r"}`, http.StatusOK, []platformerrors.ErrorType{platformerrors.ErrorTypeNotFound}},
	{http.MethodPost, manage + "/discovery/5/cost-decision", `{"accept":true,"reason":"r"}`, http.StatusOK,
		[]platformerrors.ErrorType{platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict}},
}

func TestCatalogAdminRoutesSuccessAndErrorCodes(t *testing.T) {
	for _, rt := range catalogRoutes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			rec := serve(newCatalogAdminEngine(t, &fakeCatalogAdmin{}), rt.method, rt.path, rt.body)
			require.Equal(t, rt.success, rec.Code, rec.Body.String())
			require.True(t, json.Valid(rec.Body.Bytes()))
			for _, typ := range rt.errs {
				rec := serve(newCatalogAdminEngine(t, &fakeCatalogAdmin{err: typedErr(typ)}), rt.method, rt.path, rt.body)
				require.Equal(t, platformerrors.ErrorTypeToHTTPStatus(typ), rec.Code, "%s: %s", typ, rec.Body.String())
			}
		})
	}
}

func TestCatalogAdminMapOntoAnExistingOffering(t *testing.T) {
	svc := &fakeCatalogAdmin{}
	rec := serve(newCatalogAdminEngine(t, svc), http.MethodPost, manage+"/models/1/offerings", `{"discovered_model_id":5,"offering_id":10,"reason":"r"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, uint(10), svc.remapped)
	for _, typ := range []platformerrors.ErrorType{platformerrors.ErrorTypeValidation, platformerrors.ErrorTypeNotFound, platformerrors.ErrorTypeConflict} {
		rec := serve(newCatalogAdminEngine(t, &fakeCatalogAdmin{err: typedErr(typ)}), http.MethodPost, manage+"/models/1/offerings", `{"discovered_model_id":5,"offering_id":10,"reason":"r"}`)
		require.Equal(t, platformerrors.ErrorTypeToHTTPStatus(typ), rec.Code, "%s: %s", typ, rec.Body.String())
	}
	svc = &fakeCatalogAdmin{}
	rec = serve(newCatalogAdminEngine(t, svc), http.MethodPost, manage+"/models/1/offerings", `{"discovered_model_id":5,"offering_id":0,"reason":"r"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Zero(t, svc.remapped)
}

func TestCatalogAdminRoutesValidateInput(t *testing.T) {
	for _, rt := range catalogRoutes {
		if rt.body == "" || !strings.Contains(rt.body, `"reason"`) {
			continue
		}
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			body := strings.Replace(rt.body, `"reason":"r"`, `"reason":""`, 1)
			rec := serve(newCatalogAdminEngine(t, &fakeCatalogAdmin{}), rt.method, rt.path, body)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
	rec := serve(newCatalogAdminEngine(t, &fakeCatalogAdmin{}), http.MethodGet, manage+"/models/abc", "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	rec = serve(newCatalogAdminEngine(t, &fakeCatalogAdmin{}), http.MethodPost, manage+"/models/1/lifecycle", `{"to":"draft","reason":"r"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestCatalogAdminPassesTheActor(t *testing.T) {
	svc := &fakeCatalogAdmin{}
	rec := serve(newCatalogAdminEngine(t, svc), http.MethodPost, manage+"/models", `{"public_id":"acme/new","reason":"r"}`)
	require.Equal(t, http.StatusCreated, rec.Code)
	require.Equal(t, "42", svc.actor)
}

func TestAppendSellPricePassesTheExpectedOpenVersion(t *testing.T) {
	for _, tc := range []struct {
		extra string
		want  *uint
	}{
		{"", nil},
		{`,"expected_open_version_id":null`, nil},
		{`,"expected_open_version_id":0`, uptr(0)},
		{`,"expected_open_version_id":17`, uptr(17)},
	} {
		svc := &fakeCatalogAdmin{}
		rec := serve(newCatalogAdminEngine(t, svc), http.MethodPost, manage+"/models/1/prices", `{"price":`+pricingJSON+`,"reason":"r"`+tc.extra+`}`)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		require.Equal(t, tc.want, svc.expectedOpen, tc.extra)
	}
}

func uptr(v uint) *uint { return &v }

func TestCatalogWritesPassTheExpectedUpstreamModelID(t *testing.T) {
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/models/1/prices", `{"offering_id":10,"price":` + pricingJSON + `,"reason":"r"`},
		{http.MethodPatch, "/offerings/10", `{"token_limits":{"context_length":1000},"reason":"r"`},
		{http.MethodPut, "/offerings/10/price", `{"expected_price":` + pricingJSON + `,"price":` + pricingJSON + `,"reason":"r"`},
	} {
		for _, extra := range []string{"", `,"expected_upstream_model_id":"vendor-b"`} {
			svc := &fakeCatalogAdmin{}
			rec := serve(newCatalogAdminEngine(t, svc), tc.method, manage+tc.path, tc.body+extra+"}")
			require.Less(t, rec.Code, 300, "%s %s: %s", tc.method, tc.path, rec.Body.String())
			if extra == "" {
				require.Nil(t, svc.upstream, tc.path)
			} else {
				require.NotNil(t, svc.upstream, tc.path)
				require.Equal(t, "vendor-b", *svc.upstream, tc.path)
			}
		}
	}
}

func TestSetUnlinkedOfferingPriceRequiresTheExpectedPrice(t *testing.T) {
	svc := &fakeCatalogAdmin{}
	rec := serve(newCatalogAdminEngine(t, svc), http.MethodPut, manage+"/offerings/10/price", `{"price":`+pricingJSON+`,"reason":"r"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Nil(t, svc.expectedPrice)
	rec = serve(newCatalogAdminEngine(t, svc), http.MethodPut, manage+"/offerings/10/price", `{"expected_price":`+pricingJSON+`,"price":`+pricingJSON+`,"reason":"r"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotNil(t, svc.expectedPrice)
	require.Len(t, svc.expectedPrice.Lines, 1)
	require.EqualValues(t, 5, svc.expectedPrice.Lines[0].Amount)
}

func TestCloseSellOverrideRequiresTheExpectedOpenVersion(t *testing.T) {
	for _, body := range []string{`{"reason":"r"}`, `{"expected_open_version_id":null,"reason":"r"}`} {
		svc := &fakeCatalogAdmin{}
		rec := serve(newCatalogAdminEngine(t, svc), http.MethodDelete, manage+"/offerings/10/sell-override", body)
		require.Equal(t, http.StatusBadRequest, rec.Code, body)
		require.Nil(t, svc.expectedOpen, body)
	}
	svc := &fakeCatalogAdmin{}
	rec := serve(newCatalogAdminEngine(t, svc), http.MethodDelete, manage+"/offerings/10/sell-override", `{"expected_open_version_id":17,"reason":"r"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, uptr(17), svc.expectedOpen)
}

func TestGoLiveRefusalListsTheBlocks(t *testing.T) {
	gl := &catalogadmin.GoLiveError{Blocks: []string{"the model has no default sell price"}}
	err := platformerrors.NewError(context.Background(), platformerrors.LayerDomain, platformerrors.ErrorTypeConflict, gl.Error(), gl, "test")
	rec := serve(newCatalogAdminEngine(t, &fakeCatalogAdmin{err: err}), http.MethodPost, manage+"/models/1/lifecycle", `{"to":"live","reason":"r"}`)
	require.Equal(t, http.StatusConflict, rec.Code)
	var body struct {
		Blocks   []string `json:"blocks"`
		Warnings []string `json:"warnings"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, gl.Blocks, body.Blocks)
	require.NotNil(t, body.Warnings)
}

func TestCatalogAdminRoutesRequirePlatformScope(t *testing.T) {
	contract.ResetProcessManifest()
	t.Cleanup(contract.ResetProcessManifest)
	newCatalogAdminEngine(t, &fakeCatalogAdmin{})
	seen := 0
	for _, p := range contract.ProcessManifest() {
		if !strings.HasPrefix(p.Path, manage+"/") {
			continue
		}
		seen++
		require.Equal(t, contract.ScopePlatform, p.ScopeKind, "%s %s", p.Method, p.Path)
		require.Equal(t, contract.AuthzAuthOnly, p.AuthzKind, "%s %s", p.Method, p.Path)
		require.NotContains(t, p.Path, ":id", "R11: scoped camelCase params")
	}
	require.Equal(t, len(catalogRoutes), seen)
}

type editableCatalogs struct {
	*catalogRows
}

func (e editableCatalogs) UpdateEditableColumns(_ context.Context, m *domainmodel.ModelCatalog, columns []string) error {
	row := e.rows[m.PublicID]
	for _, col := range columns {
		if col == domainmodel.ModelCatalogColumnDescription {
			row.Description = m.Description
		}
	}
	return nil
}

func (e editableCatalogs) FindByID(_ context.Context, id uint) (*domainmodel.ModelCatalog, error) {
	for _, row := range e.rows {
		if row.ID == id {
			cp := *row
			return &cp, nil
		}
	}
	return nil, nil
}

func (e editableCatalogs) FindByPublicIDs(_ context.Context, ids []string) ([]*domainmodel.ModelCatalog, error) {
	out := []*domainmodel.ModelCatalog{}
	for _, id := range ids {
		if row, ok := e.rows[id]; ok {
			cp := *row
			out = append(out, &cp)
		}
	}
	return out, nil
}

func oldCatalogHandler(active bool, offeringActive bool) (*ModelCatalogHandler, editableCatalogs) {
	catalogs := editableCatalogs{&catalogRows{rows: map[string]*domainmodel.ModelCatalog{
		"acme/m": {ID: 1, PublicID: "acme/m", Active: &active},
	}}}
	pms := domainmodel.NewProviderModelService(&modelsByCatalog{rows: []*domainmodel.ProviderModel{servedBy(1, offeringActive, 1000)}}, nil)
	return NewModelCatalogHandler(domainmodel.NewModelCatalogService(catalogs), pms, nil), catalogs
}

func TestOldCatalogEndpointsRefuseOnlyAChange(t *testing.T) {
	ctx := context.Background()
	h, rows := oldCatalogHandler(true, true)
	on, off, desc := true, false, "new description"

	_, err := h.UpdateCatalog(ctx, "acme/m", requestmodels.UpdateModelCatalogRequest{Active: &off, Description: &desc})
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
	require.Nil(t, rows.rows["acme/m"].Description)

	_, err = h.UpdateCatalog(ctx, "acme/m", requestmodels.UpdateModelCatalogRequest{Active: &on, Description: &desc})
	require.NoError(t, err)
	require.Equal(t, desc, *rows.rows["acme/m"].Description)

	res, err := h.BulkToggleCatalogs(ctx, requestmodels.BulkToggleCatalogsRequest{Enable: &on, CatalogIDs: []string{"acme/m"}})
	require.NoError(t, err)
	require.Zero(t, res.UpdatedCount)
	_, err = h.BulkToggleCatalogs(ctx, requestmodels.BulkToggleCatalogsRequest{Enable: &off, CatalogIDs: []string{"acme/m"}})
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)

	h, _ = oldCatalogHandler(false, true)
	_, err = h.BulkToggleCatalogs(ctx, requestmodels.BulkToggleCatalogsRequest{Enable: &off, CatalogIDs: []string{"acme/m"}})
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "an active offering would change: %v", err)
	h, _ = oldCatalogHandler(false, false)
	_, err = h.BulkToggleCatalogs(ctx, requestmodels.BulkToggleCatalogsRequest{Enable: &off, CatalogIDs: []string{"acme/m"}})
	require.NoError(t, err)
}

func TestOldProviderModelBulkToggleRefusesOnlyAChange(t *testing.T) {
	h, _ := newTestProviderModelHandler(syncedRow())
	on, off := true, false
	res, err := h.BulkEnableDisableProviderModels(context.Background(), requestmodels.BulkEnableModelsRequest{Enable: &on})
	require.NoError(t, err)
	require.Zero(t, res.UpdatedCount)
	require.Equal(t, 1, res.SkippedCount)
	_, err = h.BulkEnableDisableProviderModels(context.Background(), requestmodels.BulkEnableModelsRequest{Enable: &off})
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "got %v", err)
	res, err = h.BulkEnableDisableProviderModels(context.Background(), requestmodels.BulkEnableModelsRequest{Enable: &off, ExceptModels: []string{"acme/m"}})
	require.NoError(t, err)
	require.Zero(t, res.UpdatedCount)
}

func TestCatalogAdminBindErrorsCarryACode(t *testing.T) {
	rec := serve(newCatalogAdminEngine(t, &fakeCatalogAdmin{}), http.MethodPost, manage+"/models", `{"public_id":"x"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	var body struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.NotEmpty(t, body.Code)
}

func TestCatalogAdminBindErrorsNameJSONFields(t *testing.T) {
	cases := []struct {
		method, path, body, want string
	}{
		{http.MethodPost, manage + "/models", `{"public_id":"x"}`, "invalid request body: reason is required"},
		{http.MethodPost, manage + "/models/1/lifecycle", `{"to":"draft","reason":"r"}`, "invalid request body: to must be one of: live retired"},
		{http.MethodPut, manage + "/models/1/offering-order", `{"offering_ids":[3,0],"reason":"r"}`, "invalid request body: offering_ids[1] must be at least 1"},
		{http.MethodPost, manage + "/models", `{"public_id":"` + strings.Repeat("x", 65) + `","reason":"r"}`, "invalid request body: public_id must be at most 64 characters"},
		{http.MethodPost, manage + "/models", `{"public_id":"x","reason":"r","context_length":-1}`, "invalid request body: context_length must be at least 0"},
		{http.MethodPost, manage + "/discovery/1/ignore", `{"reason":5}`, "invalid request body: reason has the wrong type"},
		{http.MethodPost, manage + "/discovery/1/ignore", `{"reason":`, "invalid request body: the body is not valid JSON"},
		{http.MethodPost, manage + "/models", `{"public_id":"x","reason":"r","display_name":5}`, "invalid request body: display_name has the wrong type"},
		{http.MethodPost, manage + "/models", `{"public_id":"x","reason":"r","supports_tools":"yes"}`, "invalid request body: supports_tools has the wrong type"},
		{http.MethodPost, manage + "/models", `{"public_id":"x","reason":"r","description":1}`, "invalid request body: description has the wrong type"},
		{http.MethodPost, manage + "/models", `{"public_id":"x","reason":"r","context_length":"big"}`, "invalid request body: context_length has the wrong type"},
		{http.MethodPatch, manage + "/models/1", `{"display_name":5,"reason":"r"}`, "invalid request body: display_name has the wrong type"},
		{http.MethodPatch, manage + "/models/1", `{"supports_tools":"yes","reason":"r"}`, "invalid request body: supports_tools has the wrong type"},
		{http.MethodPatch, manage + "/models/1", `{"description":1,"reason":"r"}`, "invalid request body: description has the wrong type"},
		{http.MethodPatch, manage + "/models/1", `{"context_length":"big","reason":"r"}`, "invalid request body: context_length has the wrong type"},
		{http.MethodPost, manage + "/models", `{"public_id":"x","reason":"r","default_price":{"lines":5}}`, "invalid request body: default_price.lines has the wrong type"},
	}
	for _, tc := range cases {
		rec := serve(newCatalogAdminEngine(t, &fakeCatalogAdmin{}), tc.method, tc.path, tc.body)
		require.Equal(t, http.StatusBadRequest, rec.Code, tc.body)
		var body struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.NotEmpty(t, body.Code)
		require.Equal(t, tc.want, body.Message, tc.body)
		for _, leak := range []string{"Key:", "Error:Field", "tag", "Request.", "Attributes", "CatalogModelAttributes"} {
			require.NotContains(t, body.Message, leak, tc.body)
		}
		require.NotRegexp(t, `[A-Z][a-z]`, strings.TrimPrefix(body.Message, "invalid request body: "), tc.body)
	}
}

func TestOldAdminEndpointsBindErrorsCarryACode(t *testing.T) {
	cases := []struct{ method, path string }{
		{http.MethodPatch, "/v1/admin/models/catalogs/acme/m"},
		{http.MethodPost, "/v1/admin/models/catalogs/bulk-toggle"},
		{http.MethodPatch, "/v1/admin/models/provider-models/pm_1"},
		{http.MethodPost, "/v1/admin/models/provider-models/bulk-toggle"},
	}
	for _, tc := range cases {
		rec := serve(newCatalogAdminEngine(t, &fakeCatalogAdmin{}), tc.method, tc.path, `{"enable":`)
		require.Equal(t, http.StatusBadRequest, rec.Code, tc.path)
		var body struct {
			Code string `json:"code"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.NotEmpty(t, body.Code, tc.path)
	}
}

func TestPublishReportsEachModel(t *testing.T) {
	svc := &fakeCatalogAdmin{}
	engine := newCatalogAdminEngine(t, svc)
	price := `{"lines":[{"unit":"per_1k_prompt_tokens","amount_micro_usd":1}]}`
	rec := serve(engine, http.MethodPost, "/v1/admin/models/manage/publish", `{"provider_id":7,"reason":"r","models":[{"model_id":"m","price":`+price+`}]}`)
	want := `{"data":[{"model_id":"m","public_id":"acme/m"},{"model_id":"broken","error":"the model could not be saved"}]}`
	if rec.Code != http.StatusOK || rec.Body.String() != want || svc.actor != "42" {
		t.Fatalf("got %d %s, actor %q", rec.Code, rec.Body.String(), svc.actor)
	}
	if rec := serve(engine, http.MethodPost, "/v1/admin/models/manage/publish", `{"provider_id":7,"reason":"r","models":[]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("no models: %d", rec.Code)
	}
}
