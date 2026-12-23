package domain

// AuthMethod describes how a caller authenticated with the API.
type AuthMethod string

const (
	AuthMethodJWT    AuthMethod = "jwt"
	AuthMethodAPIKey AuthMethod = "apikey"
)

// Principal captures normalized caller identity independent of auth mechanism.
type Principal struct {
	ID              string
	AuthMethod      AuthMethod
	Subject         string
	Issuer          string
	AuthorizedParty string
	Audience        []string
	Username        string
	Email           string
	Name            string
	Roles           []string
	FeatureFlags    []string
	Scopes          []string
	Attributes      map[string]any
	Credentials     map[string]string
}
