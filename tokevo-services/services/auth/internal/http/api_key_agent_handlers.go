package httpapi

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/apikey"
	authrbac "tokevo/auth/internal/domain/rbac"
	authpostgres "tokevo/auth/internal/repository/postgres"
	"tokevo/contract"
	"tokevo/contract/agentattr"
)

const (
	permOrgUsageView = "org.usage_limits.manage"
	permOrgAdmin     = "org.admin"
)

type setAPIKeyAgentRequest struct {
	AgentType        string `json:"agent_type"`
	AgentLabel       string `json:"agent_label,omitempty"`
	ExpectedRevision *int64 `json:"expected_revision"`
}

func handleSetAPIKeyAgent(c *gin.Context, authz *authorizer, svc *application.APIKeyService, keyID string) {
	user, ok := currentUser(c, authz)
	if !ok {
		return
	}
	if !validAPIKeyID(c, keyID) {
		return
	}
	var req setAPIKeyAgentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	if req.ExpectedRevision == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected_revision is required", "code": "expected_revision_required"})
		return
	}
	key, err := svc.SetAgent(c.Request.Context(), user, keyID, application.SetAgentInput{
		AgentType:        req.AgentType,
		AgentLabel:       req.AgentLabel,
		ExpectedRevision: *req.ExpectedRevision,
	})
	if err != nil {
		writeAPIKeyError(c, err)
		return
	}
	c.JSON(http.StatusOK, apiKeyResponseFromKey(key, "", svc.BindingDeadline()))
}

type agentKeyProjection struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	IsSystem      bool   `json:"is_system"`
	Status        string `json:"status"`
	Own           bool   `json:"own"`
	OwnerUserID   int64  `json:"owner_user_id,omitempty"`
	OwnerEmail    string `json:"owner_email,omitempty"`
	OwnerName     string `json:"owner_name,omitempty"`
	DefaultTeamID int64  `json:"default_team_id,omitempty"`
	AgentRevision int64  `json:"agent_revision"`
}

const maxProjectedKeysPerClass = 100

type agentGroupProjection struct {
	AgentID             string               `json:"agent_id"`
	AgentType           string               `json:"agent_type"`
	Label               string               `json:"label"`
	LinkedKeys          int                  `json:"linked_keys"`
	ExpiredKeys         int                  `json:"expired_keys"`
	DisabledKeys        int                  `json:"disabled_keys"`
	RevokedKeys         int                  `json:"revoked_keys"`
	LinkedOwners        int                  `json:"linked_owners"`
	Keys                []agentKeyProjection `json:"keys"`
	KeysOmitted         int                  `json:"keys_omitted"`
	InactiveKeysOmitted int                  `json:"inactive_keys_omitted"`
}

type projectedKey struct {
	proj       agentKeyProjection
	inactiveAt time.Time
}

func inactiveSince(k authpostgres.AgentKeyView, status string, now time.Time) time.Time {
	var since time.Time
	switch status {
	case apikey.StatusRevoked:
		if k.RevokedAt != nil {
			since = *k.RevokedAt
		}
	case apikey.StatusDisabled:
		if k.DisabledAt != nil {
			since = *k.DisabledAt
		}
	case apikey.StatusExpired:
		since = k.ExpiresAt
	default:
		return time.Time{}
	}
	if !k.ExpiresAt.After(now) && (since.IsZero() || k.ExpiresAt.Before(since)) {
		since = k.ExpiresAt
	}
	return since
}

type groupAccumulator struct {
	group    *agentGroupProjection
	owners   map[int64]bool
	active   []projectedKey
	inactive []projectedKey
}

func newGroupAccumulator(group *agentGroupProjection) *groupAccumulator {
	return &groupAccumulator{group: group, owners: map[int64]bool{}}
}

func (a *groupAccumulator) finish(includeInactive bool) agentGroupProjection {
	sort.SliceStable(a.active, func(i, j int) bool {
		if a.active[i].proj.Name != a.active[j].proj.Name {
			return a.active[i].proj.Name < a.active[j].proj.Name
		}
		return a.active[i].proj.ID < a.active[j].proj.ID
	})
	sort.SliceStable(a.inactive, func(i, j int) bool {
		if !a.inactive[i].inactiveAt.Equal(a.inactive[j].inactiveAt) {
			return a.inactive[i].inactiveAt.After(a.inactive[j].inactiveAt)
		}
		if a.inactive[i].proj.Name != a.inactive[j].proj.Name {
			return a.inactive[i].proj.Name < a.inactive[j].proj.Name
		}
		return a.inactive[i].proj.ID < a.inactive[j].proj.ID
	})
	g := *a.group
	g.LinkedOwners = len(a.owners)
	g.Keys = make([]agentKeyProjection, 0, minInt(len(a.active), maxProjectedKeysPerClass))
	for _, k := range a.active[:minInt(len(a.active), maxProjectedKeysPerClass)] {
		g.Keys = append(g.Keys, k.proj)
	}
	g.KeysOmitted = len(a.active) - len(g.Keys)
	g.InactiveKeysOmitted = len(a.inactive)
	if includeInactive {
		shown := minInt(len(a.inactive), maxProjectedKeysPerClass)
		for _, k := range a.inactive[:shown] {
			g.Keys = append(g.Keys, k.proj)
		}
		g.InactiveKeysOmitted = len(a.inactive) - shown
	}
	return g
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

type agentIdentityProjection struct {
	AgentID        string    `json:"agent_id"`
	AgentType      string    `json:"agent_type"`
	Label          string    `json:"label"`
	LastAssignedAt time.Time `json:"last_assigned_at"`
}

type agentAssignmentsResponse struct {
	Scope             string                    `json:"scope"`
	OrganizationID    int64                     `json:"organization_id"`
	CanViewIdentities bool                      `json:"can_view_identities"`
	Agents            []agentGroupProjection    `json:"agents"`
	Unassigned        agentGroupProjection      `json:"unassigned"`
	Historical        []agentIdentityProjection `json:"historical"`
	Catalog           []string                  `json:"catalog"`
}

func handleListAgentAssignments(c *gin.Context, authz *authorizer) {
	user, ok := currentUser(c, authz)
	if !ok {
		return
	}
	if authz == nil || authz.store == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
		return
	}
	orgID := user.ActiveOrganizationID
	if orgID <= 0 {
		identity, _, err := authz.storeIdentity(c.Request.Context(), c.Request.Header)
		if err == nil {
			identity, err = authz.withDefaultActiveOrg(c.Request.Context(), identity)
		}
		if err != nil {
			writeIdentityFailure(c, err, "authentication required")
			return
		}
		orgID = identity.organizationID()
	}
	if orgID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no active organization", "code": "organization_required"})
		return
	}
	scope := strings.ToLower(strings.TrimSpace(c.DefaultQuery("scope", "me")))
	includeInactive := strings.EqualFold(strings.TrimSpace(c.Query("include_inactive")), "true")
	var (
		keys              []authpostgres.AgentKeyView
		historical        []authpostgres.AgentIdentityView
		canViewIdentities bool
		err               error
	)
	switch scope {
	case "me":
		canViewIdentities = true
		keys, err = authz.store.ListUserAgentKeys(c.Request.Context(), user.ID, orgID)
	case "org":
		snapshot, serr := authz.permissionSnapshot(c.Request.Context(), c.Request.Header)
		if serr != nil {
			status := http.StatusBadGateway
			if credentialRejected(serr) {
				status = http.StatusUnauthorized
			}
			c.JSON(status, gin.H{"error": "permission snapshot unavailable"})
			return
		}
		orgScope := contract.ScopeRef{Kind: contract.ScopeOrg, ID: orgID}
		if !authrbac.Can(snapshot, orgScope, permOrgUsageView) {
			c.JSON(http.StatusForbidden, gin.H{"error": "organization usage access is required", "code": "permission_denied"})
			return
		}
		canViewIdentities = authrbac.Can(snapshot, orgScope, permOrgAdmin)
		keys, err = authz.store.ListOrganizationAgentKeys(c.Request.Context(), orgID)
		if err == nil {
			historical, err = authz.store.ListOrganizationAgentIdentities(c.Request.Context(), orgID)
		}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "scope must be me or org"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list agent assignments"})
		return
	}
	c.JSON(http.StatusOK, projectAgentAssignments(scope, orgID, user.ID, canViewIdentities, includeInactive, keys, historical, time.Now()))
}

func projectAgentAssignments(scope string, orgID, callerID int64, canViewIdentities, includeInactive bool, keys []authpostgres.AgentKeyView, historical []authpostgres.AgentIdentityView, now time.Time) agentAssignmentsResponse {
	groups := map[string]*groupAccumulator{}
	order := []string{}
	unassigned := newGroupAccumulator(&agentGroupProjection{AgentID: "", AgentType: "", Label: "Unassigned"})
	for _, k := range keys {
		acc := unassigned
		if k.AgentKey != "" {
			existing, ok := groups[k.AgentKey]
			if !ok {
				existing = newGroupAccumulator(&agentGroupProjection{
					AgentID:   k.AgentKey,
					AgentType: k.AgentType,
					Label:     agentattr.DisplayName(agentattr.Type(k.AgentType), k.AgentLabel),
				})
				groups[k.AgentKey] = existing
				order = append(order, k.AgentKey)
			}
			acc = existing
		}
		status := apikey.Status(apikey.Key{
			RevokedAt: k.RevokedAt, DisabledAt: k.DisabledAt, ExpiresAt: k.ExpiresAt,
		}, now)
		switch status {
		case apikey.StatusRevoked:
			acc.group.RevokedKeys++
		case apikey.StatusExpired:
			acc.group.ExpiredKeys++
		case apikey.StatusDisabled:
			acc.group.DisabledKeys++
		default:
			acc.group.LinkedKeys++
			if k.OwnerUserID != 0 {
				acc.owners[k.OwnerUserID] = true
			}
		}
		own := k.OwnerUserID != 0 && k.OwnerUserID == callerID
		if !canViewIdentities && !own {
			continue
		}
		pk := projectedKey{
			inactiveAt: inactiveSince(k, status, now),
			proj: agentKeyProjection{
				ID:            k.ID,
				Name:          k.Name,
				Kind:          k.Kind,
				IsSystem:      k.IsSystem,
				Status:        status,
				Own:           own,
				OwnerUserID:   k.OwnerUserID,
				OwnerEmail:    k.OwnerEmail,
				OwnerName:     k.OwnerName,
				DefaultTeamID: k.DefaultTeamID,
				AgentRevision: k.AgentRevision,
			},
		}
		if status == apikey.StatusActive {
			acc.active = append(acc.active, pk)
		} else {
			acc.inactive = append(acc.inactive, pk)
		}
	}
	sort.Strings(order)
	agents := make([]agentGroupProjection, 0, len(order))
	for _, id := range order {
		agents = append(agents, groups[id].finish(includeInactive))
	}
	hist := make([]agentIdentityProjection, 0)
	for _, h := range historical {
		if _, live := groups[h.AgentKey]; live || h.AgentKey == "" {
			continue
		}
		hist = append(hist, agentIdentityProjection{
			AgentID:        h.AgentKey,
			AgentType:      h.AgentType,
			Label:          agentattr.DisplayName(agentattr.Type(h.AgentType), h.AgentLabel),
			LastAssignedAt: h.LastAssignedAt,
		})
	}
	catalog := make([]string, 0, 4)
	for _, t := range agentattr.BuiltinTypes() {
		catalog = append(catalog, string(t))
	}
	catalog = append(catalog, string(agentattr.TypeCustom))
	return agentAssignmentsResponse{
		Scope:             scope,
		OrganizationID:    orgID,
		CanViewIdentities: canViewIdentities,
		Agents:            agents,
		Unassigned:        unassigned.finish(includeInactive),
		Historical:        hist,
		Catalog:           catalog,
	}
}
