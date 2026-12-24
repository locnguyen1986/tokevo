package inference

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"tokevo/core/internal/config"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/routing/credentialsource"
)

func capacityGroup(p *domainmodel.Provider) string {
	if group := p.Metadata["capacity_group"]; group != "" {
		return group
	}
	return fmt.Sprintf("endpoint-%x", sha256.Sum256([]byte(strings.TrimRight(p.BaseURL, "/"))))
}

func accountFingerprint(cred *credentialsource.Credential) string {
	if cred.AccountFingerprint != "" {
		return cred.AccountFingerprint
	}
	return fmt.Sprintf("key-%x", sha256.Sum256([]byte(cred.Secret)))
}

func modelScopeKey(group, model string) string { return group + "|" + model }

func (ip *InferenceProvider) capacityBuckets(p *domainmodel.Provider, cred *credentialsource.Credential, model string) []trafficlimit.Bucket {
	group := capacityGroup(p)
	buckets := []trafficlimit.Bucket{
		ip.capacity.Bucket("provider", group),
		ip.capacity.Bucket("account", accountFingerprint(cred)),
	}
	if model != "" {
		buckets = append(buckets, ip.capacity.Bucket("model", modelScopeKey(group, model)))
	}
	return buckets
}

func (ip *InferenceProvider) cooldownBuckets(p *domainmodel.Provider, cred *credentialsource.Credential, model string) []trafficlimit.Bucket {
	if cred.IsPool() || cred.IsOrgKey() {
		return []trafficlimit.Bucket{ip.capacity.Bucket("account", accountFingerprint(cred))}
	}
	group := capacityGroup(p)
	if model == "" {
		return []trafficlimit.Bucket{ip.capacity.Bucket("provider", group)}
	}
	return []trafficlimit.Bucket{ip.capacity.Bucket("model", modelScopeKey(group, model))}
}

func (ip *InferenceProvider) ReservePassthrough(ctx context.Context, p *domainmodel.Provider, cred *credentialsource.Credential, tokens int64, model string) (*credentialsource.Credential, *trafficlimit.Lease, error) {
	if ip.capacity == nil {
		return cred, nil, nil
	}
	if cred == nil {
		key, err := ip.providerAPIKeyClient.ResolveAPIKey(ctx, p.EncryptedAPIKey, p.PublicID)
		if err != nil {
			return nil, nil, trafficlimit.ErrUnavailable
		}
		cred = credentialsource.ProviderKeyWithHeaders(key, p.UpstreamHeaders)
	}
	lease, err := ip.capacity.Acquire(ctx, ip.capacityBuckets(p, cred, model), tokens)
	return cred, lease, err
}

const defaultCooldownMax = 60 * time.Second

func runtimeCooldownMax() time.Duration {
	if cfg := config.Runtime(); cfg != nil && cfg.InferenceCooldownMax > 0 {
		return cfg.InferenceCooldownMax
	}
	return defaultCooldownMax
}

func (ip *InferenceProvider) cooldownMaxNow() time.Duration {
	if ip == nil || ip.cooldownMax == nil {
		return defaultCooldownMax
	}
	if d := ip.cooldownMax(); d > 0 {
		return d
	}
	return defaultCooldownMax
}

func retryDelay(header http.Header, maxDelay time.Duration) time.Duration {
	if maxDelay <= 0 {
		maxDelay = defaultCooldownMax
	}
	raw := header.Get("Retry-After")
	if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 {
		if int64(seconds) >= int64(maxDelay/time.Second) {
			return maxDelay
		}
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(raw); err == nil {
		d := time.Until(at)
		if d < time.Second {
			d = time.Second
		}
		return min(d, maxDelay)
	}
	return min(30*time.Second, maxDelay)
}
