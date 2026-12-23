package delegation

import (
	"testing"

	pkgdelegation "tokevo/contract/authz/delegation"
)

func TestMintCarriesAgentAttributionForAPIKeys(t *testing.T) {
	m := newTestMinter(t)
	req := baseReq()
	req.Type = pkgdelegation.PrincipalAPIKey
	req.APIKeyID = "11111111-1111-1111-1111-111111111111"
	req.AgentType = "custom"
	req.AgentID = " custom:0123456789abcdef "
	req.AgentRevision = 4
	signed, err := m.Mint(req)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	claims := parseUnsignedClaims(t, signed)
	if claims.TokevoPrincipalAgentType != "custom" || claims.TokevoPrincipalAgentID != "custom:0123456789abcdef" || claims.TokevoPrincipalAgentRevision != 4 {
		t.Fatalf("agent claims not minted: type=%q id=%q rev=%d",
			claims.TokevoPrincipalAgentType, claims.TokevoPrincipalAgentID, claims.TokevoPrincipalAgentRevision)
	}

	req.AgentType, req.AgentID, req.AgentRevision = "", "", 0
	signed, err = m.Mint(req)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	claims = parseUnsignedClaims(t, signed)
	if claims.TokevoPrincipalAgentType != "" || claims.TokevoPrincipalAgentID != "" || claims.TokevoPrincipalAgentRevision != 0 {
		t.Fatalf("unassigned key must mint no agent claims: %+v", claims)
	}
}

func TestMintRefusesAgentAttributionOnNonAPIKeyPrincipals(t *testing.T) {
	m := newTestMinter(t)
	for name, mutate := range map[string]func(*MintRequest){
		"user with agent id":        func(r *MintRequest) { r.Type = pkgdelegation.PrincipalUser; r.AgentID = "codex" },
		"user with agent type":      func(r *MintRequest) { r.Type = pkgdelegation.PrincipalUser; r.AgentType = "codex" },
		"service with agent rev":    func(r *MintRequest) { r.Type = pkgdelegation.PrincipalService; r.AgentRevision = 2 },
		"user with only whitespace": func(r *MintRequest) { r.Type = pkgdelegation.PrincipalUser; r.AgentID = "  " },
	} {
		req := baseReq()
		mutate(&req)
		_, err := m.Mint(req)
		if name == "user with only whitespace" {
			if err != nil {
				t.Fatalf("%s: whitespace is empty, must mint: %v", name, err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("%s: expected refusal", name)
		}
	}
}

func TestMintRefusesMalformedAgentAttribution(t *testing.T) {
	m := newTestMinter(t)
	for name, mutate := range map[string]func(*MintRequest){
		"malformed identity":     func(r *MintRequest) { r.AgentType = "custom"; r.AgentID = "custom:zz"; r.AgentRevision = 1 },
		"unknown type":           func(r *MintRequest) { r.AgentType = "gpt"; r.AgentID = "gpt"; r.AgentRevision = 1 },
		"type disagrees with id": func(r *MintRequest) { r.AgentType = "codex"; r.AgentID = "claude_code"; r.AgentRevision = 1 },
		"custom label as type":   func(r *MintRequest) { r.AgentType = "custom"; r.AgentID = "codex"; r.AgentRevision = 1 },
		"revision zero":          func(r *MintRequest) { r.AgentType = "codex"; r.AgentID = "codex"; r.AgentRevision = 0 },
		"revision negative":      func(r *MintRequest) { r.AgentType = "codex"; r.AgentID = "codex"; r.AgentRevision = -1 },
		"type without identity":  func(r *MintRequest) { r.AgentType = "codex" },
		"revision without id":    func(r *MintRequest) { r.AgentRevision = 3 },
	} {
		req := baseReq()
		req.Type = pkgdelegation.PrincipalAPIKey
		req.APIKeyID = "11111111-1111-1111-1111-111111111111"
		mutate(&req)
		if _, err := m.Mint(req); err == nil {
			t.Fatalf("%s: expected refusal", name)
		}
	}
	req := baseReq()
	req.Type = pkgdelegation.PrincipalAPIKey
	req.APIKeyID = "11111111-1111-1111-1111-111111111111"
	req.AgentType, req.AgentID, req.AgentRevision = "claude_code", "claude_code", 1
	if _, err := m.Mint(req); err != nil {
		t.Fatalf("well-formed built-in attribution must mint: %v", err)
	}
}
