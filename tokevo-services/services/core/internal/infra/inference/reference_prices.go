package inference

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"tokevo/core/internal/config"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/logger"
)

const (
	referencePricesOff      = "off"
	referencePricesTTL      = time.Hour
	referencePricesRetry    = time.Minute
	referencePricesTimeout  = 5 * time.Second
	referencePricesMaxBytes = 16 << 20
)

// referencePriceList is a public price list, fetched on first use and kept for
// an hour. The request carries no key and no customer data. A failure means no
// suggestions, never a failed preview, and is retried after a minute.
type referencePriceList struct {
	endpoint string
	client   *http.Client

	mu      sync.Mutex
	prices  map[string]domainmodel.Pricing
	expires time.Time
}

func newReferencePriceList(cfg *config.Config) *referencePriceList {
	if cfg == nil {
		return nil
	}
	endpoint := strings.TrimSpace(cfg.ReferencePricesURL)
	if endpoint == "" || strings.EqualFold(endpoint, referencePricesOff) {
		return nil
	}
	return &referencePriceList{endpoint: endpoint, client: &http.Client{
		Timeout:       referencePricesTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// SuggestReferencePrices fills ReferencePricing on a first-party provider's
// previews that have no price of their own.
func (ip *InferenceProvider) SuggestReferencePrices(ctx context.Context, provider *domainmodel.Provider, previews []domainmodel.ProviderModelPreview) {
	if ip == nil || ip.referencePrices == nil || provider == nil || !domainmodel.HasReferencePrices(provider.Kind) {
		return
	}
	var prices map[string]domainmodel.Pricing
	for i := range previews {
		if len(previews[i].Pricing.Lines) > 0 || previews[i].ReferencePricing != nil {
			continue
		}
		if prices == nil {
			if prices = ip.referencePrices.load(ctx); len(prices) == 0 {
				return
			}
		}
		if pricing, ok := domainmodel.ReferencePrice(provider.Kind, previews[i].ProviderOriginalModelID, prices); ok {
			previews[i].ReferencePricing = &pricing
			previews[i].ReferencePricingSource = domainmodel.ReferencePricingFromPublicList
		}
	}
}

func (l *referencePriceList) load(ctx context.Context) map[string]domainmodel.Pricing {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Now().Before(l.expires) {
		return l.prices
	}
	prices, err := l.fetch(ctx)
	if err != nil {
		log := logger.GetLogger()
		log.Warn().Err(err).Msg("reference prices unavailable: provider previews suggest no prices")
		// The last good list stays better than none.
		l.expires = time.Now().Add(referencePricesRetry)
		return l.prices
	}
	l.prices, l.expires = prices, time.Now().Add(referencePricesTTL)
	return prices
}

func (l *referencePriceList) fetch(ctx context.Context) (map[string]domainmodel.Pricing, error) {
	u, err := url.Parse(l.endpoint)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && !isLoopbackHTTP(u)) {
		return nil, fmt.Errorf("reference price URL must be credential-free HTTPS")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build reference price request: %w", err)
	}
	resp, err := l.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch reference prices: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reference price list answered HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, referencePricesMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read reference prices: %w", err)
	}
	if len(body) > referencePricesMaxBytes {
		return nil, fmt.Errorf("reference price list is larger than %d bytes", referencePricesMaxBytes)
	}
	var doc struct {
		Data []struct {
			ID      string `json:"id"`
			Pricing struct {
				Prompt     priceString `json:"prompt"`
				Completion priceString `json:"completion"`
				CacheWrite priceString `json:"input_cache_write"`
				CacheRead  priceString `json:"input_cache_read"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode reference prices: %w", err)
	}
	prices := make(map[string]domainmodel.Pricing, len(doc.Data))
	for _, m := range doc.Data {
		p := m.Pricing
		if pricing, ok := domainmodel.PricingFromUSDPerToken(string(p.Prompt), string(p.Completion), string(p.CacheWrite), string(p.CacheRead)); ok {
			prices[strings.ToLower(m.ID)] = pricing
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("reference price list has no prices")
	}
	return prices, nil
}

func isLoopbackHTTP(u *url.URL) bool {
	host := u.Hostname()
	return u.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1")
}

// priceString keeps a price's exact text whether it is sent as a string or a
// number.
type priceString string

func (p *priceString) UnmarshalJSON(raw []byte) error {
	*p = priceString(strings.Trim(string(raw), `"`))
	return nil
}
