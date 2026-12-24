package credentialsource

type Scheme string

const (
	SchemeAPIKey Scheme = "api_key"
	SchemeBearer Scheme = "bearer"
)

type Source string

const (
	SourceProviderKey    Source = "provider_key"
	SourcePool           Source = "pool"
	SourceOrgKey         Source = "org_key"
	SourceOrgKeyFallback Source = "org_key_fallback"
)

type Credential struct {
	Secret             string
	Scheme             Scheme
	Source             Source
	PoolCredentialID   *int64
	OrgCredentialID    *int64
	AccountFingerprint string
	Headers            map[string]string
}

func ProviderKey(secret string) *Credential {
	return &Credential{Secret: secret, Scheme: SchemeAPIKey, Source: SourceProviderKey}
}

func ProviderKeyWithHeaders(secret string, headers map[string]string) *Credential {
	c := ProviderKey(secret)
	c.Headers = CloneUpstreamHeaders(headers)
	return c
}

func (c *Credential) IsPool() bool {
	return c != nil && c.Source == SourcePool
}

func (c *Credential) IsOrgKey() bool {
	return c != nil && c.Source == SourceOrgKey
}

func SourceOf(c *Credential) Source {
	if c == nil || c.Source == "" {
		return SourceProviderKey
	}
	return c.Source
}
