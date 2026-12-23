package websearch

import (
	"context"
	"time"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type SearchQuery struct {
	Query           string
	MaxResults      int
	IncludeDomains  []string
	ExcludeDomains  []string
	PublishedAfter  *time.Time
	PublishedBefore *time.Time
	IncludeContent  bool
	ProviderOptions map[string]any
	Mode            string
}

// Result is one search hit.
type Result struct {
	Title       string     `json:"title"`
	URL         string     `json:"url"`
	Snippet     string     `json:"snippet"`
	Content     *string    `json:"content"`
	PublishedAt *time.Time `json:"published_at"`
	SiteName    string     `json:"site_name,omitempty"`
}

type SearchResults struct {
	Results []Result
}

type FetchQuery struct {
	URL           string
	MaxCharacters int
}

type FetchedPage struct {
	URL       string
	Title     string
	Content   string
	Truncated bool
}

type Endpoint struct {
	Kind    domainmodel.ProviderKind
	BaseURL string
	APIKey  string
}

type Client interface {
	Search(ctx context.Context, ep Endpoint, req SearchQuery) (*SearchResults, error)
	Fetch(ctx context.Context, ep Endpoint, req FetchQuery) (*FetchedPage, error)
}

type Clients interface {
	ClientFor(kind domainmodel.ProviderKind) (Client, bool)
}

type HostGuard interface {
	CheckHost(ctx context.Context, host string) error
}
