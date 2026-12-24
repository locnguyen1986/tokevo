package application

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tokevo/auth/internal/domain/mcpgrant"
)

const RegisteredClientPrefix = "tmcp_client_"

const (
	maxRegisteredRedirects  = 10
	maxRegisteredRedirectLn = 2048
	maxClientNameRunes      = 100
)

type MCPRegistrationRequest struct {
	RedirectURIs            []string        `json:"redirect_uris"`
	ClientName              string          `json:"client_name"`
	TokenEndpointAuthMethod json.RawMessage `json:"token_endpoint_auth_method"`
	GrantTypes              []string        `json:"grant_types"`
	ResponseTypes           []string        `json:"response_types"`
}

type MCPRegistration struct {
	ClientID                string   `json:"client_id"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at"`
	ClientName              string   `json:"client_name,omitempty"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

type MCPClientInfo struct {
	ClientID     string   `json:"client_id"`
	Name         string   `json:"name"`
	Verified     bool     `json:"verified"`
	RedirectURIs []string `json:"redirect_uris,omitempty"`
}

func ValidRegisteredClientID(id string) bool {
	if !strings.HasPrefix(id, RegisteredClientPrefix) {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(id, RegisteredClientPrefix))
	return err == nil && len(decoded) == 16
}

var issuedGrantTypes = []string{"authorization_code", "refresh_token"}

func (s *MCPService) Register(ctx context.Context, req MCPRegistrationRequest) (MCPRegistration, error) {
	if !s.Configured() {
		return MCPRegistration{}, mcpgrant.ErrUnavailable
	}
	if req.TokenEndpointAuthMethod != nil {
		var method string
		if json.Unmarshal(req.TokenEndpointAuthMethod, &method) != nil || method != "none" {
			return MCPRegistration{}, mcpgrant.ErrInvalidClientMetadata
		}
	}
	grantTypes, ok := registrationValues(req.GrantTypes, issuedGrantTypes, "authorization_code", "refresh_token")
	if !ok || !slices.Contains(grantTypes, "authorization_code") {
		return MCPRegistration{}, mcpgrant.ErrInvalidClientMetadata
	}
	responseTypes, ok := registrationValues(req.ResponseTypes, []string{"code"}, "code")
	if !ok {
		return MCPRegistration{}, mcpgrant.ErrInvalidClientMetadata
	}
	if len(req.RedirectURIs) == 0 || len(req.RedirectURIs) > maxRegisteredRedirects {
		return MCPRegistration{}, mcpgrant.ErrInvalidRedirectURI
	}
	for _, raw := range req.RedirectURIs {
		if !validRegisteredRedirect(raw) {
			return MCPRegistration{}, mcpgrant.ErrInvalidRedirectURI
		}
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return MCPRegistration{}, err
	}
	now := time.Now().UTC().Truncate(time.Second)
	client := mcpgrant.RegisteredClient{ID: RegisteredClientPrefix + base64.RawURLEncoding.EncodeToString(random[:]), Name: CleanClientName(req.ClientName), RedirectURIs: append([]string(nil), req.RedirectURIs...), CreatedAt: now}
	if err := s.store.CreateMCPClient(ctx, client); err != nil {
		return MCPRegistration{}, err
	}
	return MCPRegistration{ClientID: client.ID, ClientIDIssuedAt: now.Unix(), ClientName: client.Name, RedirectURIs: client.RedirectURIs, GrantTypes: append([]string(nil), issuedGrantTypes...), ResponseTypes: responseTypes, TokenEndpointAuthMethod: "none"}, nil
}

func (s *MCPService) Client(ctx context.Context, clientID string) (MCPClientInfo, error) {
	if !s.Configured() {
		return MCPClientInfo{}, mcpgrant.ErrUnavailable
	}
	if clientID == "tokevo-cli" {
		return MCPClientInfo{ClientID: clientID, Name: "Tokevo CLI", Verified: true}, nil
	}
	for _, client := range s.config.Clients {
		if client.ID == clientID {
			return MCPClientInfo{ClientID: clientID, Name: clientID, Verified: true, RedirectURIs: client.RedirectURIs}, nil
		}
	}
	if !s.registeredClient(clientID) {
		return MCPClientInfo{}, mcpgrant.ErrNotFound
	}
	client, err := s.store.MCPClient(ctx, clientID)
	if err != nil {
		return MCPClientInfo{}, err
	}
	return MCPClientInfo{ClientID: client.ID, Name: client.Name, RedirectURIs: client.RedirectURIs}, nil
}

func CleanClientName(name string) string {
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "")
	}
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, name)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if utf8.RuneCountInString(cleaned) > maxClientNameRunes {
		cleaned = strings.TrimSpace(string([]rune(cleaned)[:maxClientNameRunes]))
	}
	return cleaned
}

func registrationValues(values, defaults []string, allowed ...string) ([]string, bool) {
	if len(values) == 0 {
		return defaults, true
	}
	if len(values) > len(allowed)*2 {
		return nil, false
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		found := false
		for _, candidate := range allowed {
			found = found || value == candidate
		}
		if !found {
			return nil, false
		}
		duplicate := false
		for _, existing := range out {
			duplicate = duplicate || existing == value
		}
		if !duplicate {
			out = append(out, value)
		}
	}
	return out, true
}

func loopbackHost(host string) bool {
	return host == "127.0.0.1" || host == "::1" || strings.EqualFold(host, "localhost")
}

var mcpResponseParameters = []string{"code", "state", "iss", "error", "error_description", "error_uri"}

var registeredHostPattern = regexp.MustCompile(`^[A-Za-z0-9_](?:[A-Za-z0-9_.-]*[A-Za-z0-9_])?$`)

func validRedirectHost(parsed *url.URL) bool {
	host := parsed.Hostname()
	if strings.HasPrefix(parsed.Host, "[") {
		ip := net.ParseIP(host)
		return ip != nil && strings.Contains(host, ":") && !strings.Contains(host, "%")
	}
	return registeredHostPattern.MatchString(host) && !strings.Contains(parsed.Host, "%")
}

func validRegisteredRedirect(raw string) bool {
	if raw == "" || len(raw) > maxRegisteredRedirectLn || strings.ContainsAny(raw, " \t\r\n\\") {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Opaque != "" || parsed.User != nil || parsed.ForceQuery || parsed.Fragment != "" || strings.Contains(raw, "#") || !validRedirectHost(parsed) {
		return false
	}
	if parsed.RawQuery != "" {
		query, err := url.ParseQuery(parsed.RawQuery)
		if err != nil {
			return false
		}
		for _, name := range mcpResponseParameters {
			if _, taken := query[name]; taken {
				return false
			}
		}
	}
	if port := parsed.Port(); port != "" {
		if number, err := strconv.Atoi(port); err != nil || number <= 0 || number > 65535 {
			return false
		}
	}
	switch parsed.Scheme {
	case "https":
		return true
	case "http":
		return loopbackHost(parsed.Hostname())
	}
	return false
}

func loopbackRedirectMatches(registered string, candidate *url.URL) bool {
	want, err := url.Parse(registered)
	if err != nil || want.Scheme != "http" || !loopbackHost(want.Hostname()) {
		return false
	}
	if candidate.Scheme != "http" || !strings.EqualFold(candidate.Hostname(), want.Hostname()) || candidate.EscapedPath() != want.EscapedPath() || candidate.RawQuery != want.RawQuery || candidate.ForceQuery != want.ForceQuery {
		return false
	}
	if port := candidate.Port(); port != "" {
		number, err := strconv.Atoi(port)
		return err == nil && number > 0 && number <= 65535
	}
	return true
}
