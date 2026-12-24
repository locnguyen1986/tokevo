package claudepool

import (
	"context"
	"errors"
)

type NativeModel struct {
	ID             string `json:"id"`
	DisplayName    string `json:"display_name"`
	MaxInputTokens int    `json:"max_input_tokens"`
	MaxTokens      int    `json:"max_tokens"`
}

type ModelDiscoverer interface {
	ListModels(context.Context, string, string, ...string) ([]NativeModel, error)
}

func (s *Service) AllowsEndpoint(endpoint string) bool {
	return s != nil && s.endpointsAllowed([]string{endpoint})
}

func (s *Service) DiscoverSharedModels(ctx context.Context, orgID uint, endpoint string, aliases ...string) ([]NativeModel, error) {
	if !s.PlatformEnabled() || orgID == 0 || !s.endpointsAllowed([]string{endpoint}) {
		return nil, errors.New("native model discovery is not enabled for this target")
	}
	st, err := s.repo.GetOrgSettings(ctx, orgID)
	if err != nil || st == nil || !st.Enabled {
		return nil, errors.New("native model discovery requires an enabled pool organization")
	}
	discoverer, ok := s.validator.(ModelDiscoverer)
	if !ok {
		return nil, errors.New("native model discovery client is unavailable")
	}
	rows, err := s.repo.ListSelectable(ctx, orgID, 0)
	if err != nil {
		return nil, errors.New("native model discovery could not read credentials")
	}
	attempts := 0
	for _, row := range rows {
		if !row.Shared || !row.Selectable(s.now(), s.cfg.UtilizationCeiling) {
			continue
		}
		if attempts >= s.cfg.MaxRetries+1 {
			break
		}
		attempts++
		secret, err := s.cipher.Decrypt(row.KeyID, row.Ciphertext, AAD(orgID))
		if err != nil {
			continue
		}
		models, err := discoverer.ListModels(ctx, endpoint, secret, aliases...)
		if err == nil && len(models) > 0 {
			return models, nil
		}
	}
	return nil, errors.New("native model discovery failed; existing routes were retained")
}
