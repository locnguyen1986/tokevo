package inference

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func TestCheckModels(t *testing.T) {
	var mu sync.Mutex
	asked := map[string][]string{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		model := body["model"].(string)
		_, limited := body["max_tokens"]
		mu.Lock()
		asked[model] = append(asked[model], r.URL.Path)
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer fixture-key-value" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		refuse := func(status int, message string) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": message}})
		}
		switch {
		case model == "plain", model == "no-limit" && !limited, model == "responses-only" && strings.HasSuffix(r.URL.Path, "/responses"):
			_, _ = w.Write([]byte(`{}`))
		case model == "busy-once" && len(asked[model]) > 1:
			_, _ = w.Write([]byte(`{}`))
		case strings.HasPrefix(model, "busy"):
			refuse(http.StatusTooManyRequests, "slow down")
		case model == "broke":
			refuse(http.StatusPaymentRequired, "no credit for fixture-key-value")
		default:
			refuse(http.StatusBadRequest, "not this way")
		}
	}))
	defer upstream.Close()
	provider := &domainmodel.Provider{PublicID: "p", Kind: domainmodel.ProviderCustom, BaseURL: upstream.URL + "/v1"}
	key := "fixture-key-value"
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	checks := NewInferenceProvider(nil).CheckModels(ctx, provider, &key, []string{"plain", "no-limit", "responses-only", "busy", "busy-once", "broke", "gone"})

	require.Equal(t, []domainmodel.ModelCheck{
		{ModelID: "plain", Result: "ready", Status: 200},
		{ModelID: "no-limit", Result: "ready", Status: 200},
		{ModelID: "responses-only", Result: "ready", Status: 200},
		{ModelID: "busy", Result: "unknown", Status: 429, Message: "slow down"},
		{ModelID: "busy-once", Result: "ready", Status: 200},
		{ModelID: "broke", Result: "refused", Status: 402, Message: "no credit for [key]"},
		{ModelID: "gone", Result: "refused", Status: 400, Message: "not this way"},
	}, checks)
	require.Len(t, asked["plain"], 1)
	require.Len(t, asked["broke"], 1, "another request would not help")

	anthropic := modelCheckRequests(domainmodel.ProviderAnthropic, "claude")
	require.Len(t, anthropic, 1)
	require.Equal(t, "/messages", anthropic[0].path)
}

func TestCheckModelsThatCannotBeReached(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	key := ""
	checks := NewInferenceProvider(nil).CheckModels(t.Context(), &domainmodel.Provider{PublicID: "p", Kind: domainmodel.ProviderCustom, BaseURL: closed.URL}, &key, []string{"m"})
	require.Equal(t, domainmodel.ModelUnknown, checks[0].Result)
	require.NotEmpty(t, checks[0].Message)
}
