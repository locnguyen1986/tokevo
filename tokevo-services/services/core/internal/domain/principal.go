package domain

type AuthMethod string

const (
	AuthMethodJWT    AuthMethod = "jwt"
	AuthMethodAPIKey AuthMethod = "apikey"
)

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
	Scopes          []string
	Attributes      map[string]any
	Credentials     map[string]string
}
