package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"tokevo/contract/utils/crypto"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/config"
	domainmodel "tokevo/core/internal/domain/catalog/model"

	"github.com/rs/zerolog/log"
)

const (
	AuthServiceKeyMarker = domainmodel.AuthServiceKeyMarker
	SystemOrgID          = domainmodel.SystemOrgID
)

const reasonAuthServiceNotConfigured = "provider-apikey-auth-service-not-configured"

type ProviderAPIKeyClient struct {
	authServiceURL              string
	authServiceToken            string
	modelProviderSecretPrevious string
	modelProviderSecret         string
	httpClient                  *http.Client
	cache                       *apiKeyCache
}

func NewProviderAPIKeyClient(cfg *config.Config) *ProviderAPIKeyClient {
	authURL := ""
	authToken := ""
	modelProviderSecret := ""
	previous := ""
	if cfg != nil {
		authURL = cfg.AuthServiceURL
		authToken = cfg.AuthServiceToken
		modelProviderSecret = cfg.ModelProviderSecret
		previous = cfg.ModelProviderSecretPrevious
	}

	return &ProviderAPIKeyClient{
		authServiceURL:              strings.TrimRight(strings.TrimSpace(authURL), "/"),
		authServiceToken:            strings.TrimSpace(authToken),
		modelProviderSecret:         strings.TrimSpace(modelProviderSecret),
		modelProviderSecretPrevious: previous,
		httpClient:                  &http.Client{Timeout: 30 * time.Second},
		cache:                       newAPIKeyCache(apiKeyCacheTTL, apiKeyCacheMaxEntries),
	}
}

func (c *ProviderAPIKeyClient) apiKeyEndpoint(providerID string, orgID uint) string {
	return fmt.Sprintf("%s/api/auth/internal/providers/%s/api-key?org_id=%d",
		c.authServiceURL, url.PathEscape(providerID), orgID)
}

func cacheKey(orgID uint, providerID string) string {
	return fmt.Sprintf("%d:%s", orgID, providerID)
}

func (c *ProviderAPIKeyClient) ResolveAPIKey(ctx context.Context, storedKey, providerID string) (string, error) {
	switch {
	case strings.TrimSpace(storedKey) == "":
		return "", nil
	case storedKey == AuthServiceKeyMarker:
		key := cacheKey(SystemOrgID, providerID)
		if cached, ok := c.cache.get(key); ok {
			return cached, nil
		}
		apiKey, found, err := c.GetProviderAPIKey(ctx, SystemOrgID, providerID)
		if err != nil {
			return "", err
		}
		if !found {
			return "", platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeInternal,
				"provider API key not found in auth service", nil, "provider-apikey-not-found")
		}
		c.cache.set(key, apiKey)
		return apiKey, nil
	default:
		if c.modelProviderSecret == "" {
			return "", platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeInternal,
				"MODEL_PROVIDER_SECRET not configured", nil, "model-provider-secret-not-configured")
		}
		return crypto.DecryptWithPrevious(c.modelProviderSecret, c.modelProviderSecretPrevious, storedKey)
	}
}

type ProviderAPIKeyResponse struct {
	APIKey string `json:"api_key"`
}

func (c *ProviderAPIKeyClient) StoreProviderAPIKey(ctx context.Context, orgID uint, providerID, apiKey string) error {
	if c.authServiceURL == "" || c.authServiceToken == "" {
		return platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeInternal,
			"auth service not configured for provider API key storage", nil, reasonAuthServiceNotConfigured)
	}

	endpoint := c.apiKeyEndpoint(providerID, orgID)

	payload := map[string]string{"api_key": apiKey}
	body, err := json.Marshal(payload)
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "failed to marshal API key payload")
	}

	log.Debug().
		Str("provider_id", providerID).
		Str("endpoint", endpoint).
		Msg("[ProviderAPIKeyClient] Storing provider API key in auth service")

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(body))
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "failed to create PUT request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "failed to store provider API key")
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeExternal,
			fmt.Sprintf("auth service returned status %d when storing provider API key: %s", resp.StatusCode, string(respBody)), nil, "provider-apikey-store-error")
	}

	c.cache.delete(cacheKey(orgID, providerID))
	return nil
}

func (c *ProviderAPIKeyClient) GetProviderAPIKey(ctx context.Context, orgID uint, providerID string) (string, bool, error) {
	if c.authServiceURL == "" || c.authServiceToken == "" {
		return "", false, platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeInternal,
			"auth service not configured for provider API key retrieval", nil, reasonAuthServiceNotConfigured)
	}

	endpoint := c.apiKeyEndpoint(providerID, orgID)

	log.Debug().
		Str("provider_id", providerID).
		Str("endpoint", endpoint).
		Msg("[ProviderAPIKeyClient] Retrieving provider API key from auth service")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", false, platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "failed to create GET request")
	}
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", false, platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "failed to get provider API key")
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return "", false, nil
	}

	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", false, platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeExternal,
			fmt.Sprintf("auth service returned status %d when getting provider API key: %s", resp.StatusCode, string(respBody)), nil, "provider-apikey-get-error")
	}

	var result ProviderAPIKeyResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", false, platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "failed to decode API key response")
	}

	return result.APIKey, true, nil
}

func (c *ProviderAPIKeyClient) DeleteProviderAPIKey(ctx context.Context, orgID uint, providerID string) error {
	if c.authServiceURL == "" || c.authServiceToken == "" {
		return platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeInternal,
			"auth service not configured for provider API key deletion", nil, reasonAuthServiceNotConfigured)
	}

	endpoint := c.apiKeyEndpoint(providerID, orgID)

	log.Debug().
		Str("provider_id", providerID).
		Str("endpoint", endpoint).
		Msg("[ProviderAPIKeyClient] Deleting provider API key from auth service")

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil)
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "failed to create DELETE request")
	}
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "failed to delete provider API key")
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusNotFound {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeExternal,
			fmt.Sprintf("auth service returned status %d when deleting provider API key: %s", resp.StatusCode, string(respBody)), nil, "provider-apikey-delete-error")
	}

	c.cache.delete(cacheKey(orgID, providerID))
	return nil
}
