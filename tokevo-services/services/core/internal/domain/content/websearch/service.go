package websearch

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/rs/zerolog/log"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type ProviderSource interface {
	FindAllActiveProvidersByCategory(ctx context.Context, category domainmodel.ProviderCategory) ([]*domainmodel.Provider, error)
	DecryptProviderAPIKey(ctx context.Context, p *domainmodel.Provider) (string, error)
}

type Service struct {
	providers ProviderSource
	clients   Clients
}

func NewService(providers ProviderSource, clients Clients) *Service {
	return &Service{providers: providers, clients: clients}
}

type Selected struct {
	Provider *domainmodel.Provider
	Settings domainmodel.WebSearchSettings
	Endpoint Endpoint
	Client   Client
}

func (s *Selected) PublicName() string { return s.Provider.PublicID }

func (s *Selected) ModelKey(capability domainmodel.WebCapability) string {
	return KindSlug(s.Provider.Kind) + "/web_" + string(capability)
}

func KindSlug(kind domainmodel.ProviderKind) string {
	if kind == domainmodel.ProviderDeepSeekSearch {
		return "deepseek"
	}
	return string(kind)
}

func (s *Service) Select(ctx context.Context, capability domainmodel.WebCapability, name string) (*Selected, error) {
	providers, err := s.providers.FindAllActiveProvidersByCategory(ctx, domainmodel.ProviderCategoryWebSearch)
	if err != nil {
		return nil, fmt.Errorf("list web search providers: %w", err)
	}
	type candidate struct {
		p *domainmodel.Provider
		s domainmodel.WebSearchSettings
	}
	var usable []candidate
	for _, p := range providers {
		if p == nil || !p.Active || !domainmodel.IsWebSearchKind(p.Kind) {
			continue
		}
		settings, err := domainmodel.ParseWebSearchSettings(p.Kind, p.Metadata)
		if err != nil {
			log.Warn().Err(err).Str("provider", p.PublicID).Msg("[websearch] skipping a provider whose settings do not parse")
			continue
		}
		if !settings.Supports(capability) {
			continue
		}
		usable = append(usable, candidate{p: p, s: settings})
	}

	name = strings.TrimSpace(name)
	var pick *candidate
	switch name {
	case "":
		for i := range usable {
			if usable[i].s.IsDefault(capability) {
				pick = &usable[i]
				break
			}
		}
		if pick == nil {
			return nil, ErrUnavailable
		}
	default:
		for i := range usable {
			if usable[i].p.PublicID == name {
				pick = &usable[i]
				break
			}
		}
		if pick == nil {
			var matches []int
			lower := strings.ToLower(name)
			for i := range usable {
				if KindSlug(usable[i].p.Kind) == lower || string(usable[i].p.Kind) == lower {
					matches = append(matches, i)
				}
			}
			switch len(matches) {
			case 0:
				return nil, &ProviderError{Message: fmt.Sprintf(
					"provider %q is not an active web search provider that supports %s", name, capability)}
			case 1:
				pick = &usable[matches[0]]
			default:
				ids := make([]string, 0, len(matches))
				for _, i := range matches {
					ids = append(ids, usable[i].p.PublicID)
				}
				sort.Strings(ids)
				return nil, &ProviderError{Message: fmt.Sprintf(
					"provider %q matches more than one web search provider; name one by id: %s", name, strings.Join(ids, ", "))}
			}
		}
	}

	client, ok := s.clients.ClientFor(pick.p.Kind)
	if !ok {
		return nil, fmt.Errorf("no web search adapter for provider kind %q", pick.p.Kind)
	}
	key, err := s.providers.DecryptProviderAPIKey(ctx, pick.p)
	if err != nil {
		return nil, fmt.Errorf("resolve the web search provider's key: %w", err)
	}
	if strings.TrimSpace(key) == "" {
		return nil, fmt.Errorf("web search provider %s has no API key", pick.p.PublicID)
	}
	return &Selected{
		Provider: pick.p,
		Settings: pick.s,
		Endpoint: Endpoint{Kind: pick.p.Kind, BaseURL: strings.TrimRight(pick.p.BaseURL, "/"), APIKey: key},
		Client:   client,
	}, nil
}
