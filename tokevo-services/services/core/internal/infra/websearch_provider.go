package infrastructure

import (
	domainmodel "tokevo/core/internal/domain/catalog/model"
	domainwebsearch "tokevo/core/internal/domain/content/websearch"
	infrawebsearch "tokevo/core/internal/infra/websearch"
)

func ProvideWebSearchService(providers *domainmodel.ProviderService) *domainwebsearch.Service {
	return domainwebsearch.NewService(providers, infrawebsearch.NewRegistry())
}

func ProvideWebFetchHostGuard() domainwebsearch.HostGuard {
	return infrawebsearch.NewHostGuard()
}
