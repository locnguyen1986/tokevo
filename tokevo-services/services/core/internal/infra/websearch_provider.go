package infrastructure

import (
	domainmodel "tokevo/core/internal/domain/catalog/model"
	domainwebsearch "tokevo/core/internal/domain/content/websearch"
	infrawebsearch "tokevo/core/internal/infra/websearch"
)

// ProvideWebSearchService wires POST /v1/web_search and /v1/web_fetch: the
// providers are the console's web search provider rows (provider service),
// served by one adapter per kind.
func ProvideWebSearchService(providers *domainmodel.ProviderService) *domainwebsearch.Service {
	return domainwebsearch.NewService(providers, infrawebsearch.NewRegistry())
}

// ProvideWebFetchHostGuard is the DNS check a fetch URL's host must pass.
func ProvideWebFetchHostGuard() domainwebsearch.HostGuard {
	return infrawebsearch.NewHostGuard()
}
