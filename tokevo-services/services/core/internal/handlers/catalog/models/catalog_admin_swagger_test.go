package models

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestManageRoutesAreInTheSwaggerSpec(t *testing.T) {
	raw, err := os.ReadFile("../../../../swagger/swagger.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	NewAdminModelRoute(nil, nil, nil, nil, &CatalogAdminHandler{}, nil).RegisterRouter(engine.Group("/v1/admin"))
	param := regexp.MustCompile(`:([A-Za-z0-9_]+)`)
	n := 0
	for _, r := range engine.Routes() {
		if !strings.HasPrefix(r.Path, "/v1/admin/models/manage/") {
			continue
		}
		n++
		path := param.ReplaceAllString(r.Path, "{$1}")
		if _, ok := spec.Paths[path][strings.ToLower(r.Method)]; !ok {
			t.Errorf("%s %s is registered but not in swagger/swagger.json; run make swagger", r.Method, path)
		}
	}
	if n == 0 {
		t.Fatal("no manage route was registered")
	}
}

func TestManageSchemasAreInTheSwaggerSpec(t *testing.T) {
	raw, err := os.ReadFile("../../../../swagger/swagger.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Definitions map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"definitions"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"modelresponses.ProviderModelResponse":          {"offering_id", "upstream_model_key", "pricing_source"},
		"requestmodels.AppendSellPriceRequest":          {"expected_upstream_model_id"},
		"requestmodels.UpdateOfferingRequest":           {"expected_upstream_model_id"},
		"requestmodels.SetUnlinkedOfferingPriceRequest": {"expected_upstream_model_id"},
	}
	for schema, props := range want {
		def, ok := spec.Definitions[schema]
		if !ok {
			t.Errorf("%s is not in swagger/swagger.json; run make swagger", schema)
			continue
		}
		for _, p := range props {
			if _, ok := def.Properties[p]; !ok {
				t.Errorf("%s has no property %q in swagger/swagger.json; run make swagger", schema, p)
			}
		}
	}
}
