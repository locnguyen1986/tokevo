package adminconfig

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/platform/adminconfig"
)

const trafficPolicyKey = "INFERENCE_TRAFFIC_POLICY"

const cooldownMaxKey = "INFERENCE_COOLDOWN_MAX"

const (
	minCooldownSeconds        = int64(adminconfig.MinInferenceCooldown / time.Second)
	maxCooldownSeconds        = int64(adminconfig.MaxInferenceCooldown / time.Second)
	defaultCooldownMaxSeconds = int64(adminconfig.DefaultInferenceCooldown / time.Second)
)

type limitDTO struct {
	Concurrent *int64 `json:"concurrent"`
	RPM        *int64 `json:"rpm"`
	TPM        *int64 `json:"tpm"`
}

type policyDTO struct {
	Organization       limitDTO                 `json:"organization"`
	User               limitDTO                 `json:"user"`
	Team               limitDTO                 `json:"team"`
	Key                limitDTO                 `json:"key"`
	Provider           limitDTO                 `json:"provider"`
	Account            limitDTO                 `json:"account"`
	Overrides          map[string]limitDTO      `json:"overrides,omitempty"`
	Enforce            trafficlimit.Enforcement `json:"enforce"`
	CooldownMaxSeconds *int64                   `json:"cooldown_max_seconds,omitempty"`
}

type trafficPolicyResponse struct {
	Policy                    trafficlimit.Policy `json:"policy"`
	Default                   trafficlimit.Policy `json:"default"`
	Source                    string              `json:"source"`
	Bounds                    trafficPolicyBounds `json:"bounds"`
	Hot                       bool                `json:"hot"`
	CooldownMaxSeconds        int64               `json:"cooldown_max_seconds"`
	DefaultCooldownMaxSeconds int64               `json:"default_cooldown_max_seconds"`
}

type trafficPolicyBounds struct {
	MaxConcurrent      int64 `json:"max_concurrent"`
	MaxRPM             int64 `json:"max_rpm"`
	MaxTPM             int64 `json:"max_tpm"`
	MaxOverrides       int   `json:"max_overrides"`
	MinCooldownSeconds int64 `json:"min_cooldown_seconds"`
	MaxCooldownSeconds int64 `json:"max_cooldown_seconds"`
}

func isHot() bool {
	for _, key := range []string{trafficPolicyKey, cooldownMaxKey} {
		if adminconfig.RegistryMap[key].Reload != adminconfig.ReloadHot {
			return false
		}
	}
	return true
}

func bounds() trafficPolicyBounds {
	return trafficPolicyBounds{
		MaxConcurrent:      trafficlimit.MaxConcurrent,
		MaxRPM:             trafficlimit.MaxRPM,
		MaxTPM:             trafficlimit.MaxTPM,
		MaxOverrides:       trafficlimit.MaxOverrides,
		MinCooldownSeconds: minCooldownSeconds,
		MaxCooldownSeconds: maxCooldownSeconds,
	}
}

func parseCooldownSeconds(raw string) (int64, error) {
	if strings.TrimSpace(raw) == "" {
		return defaultCooldownMaxSeconds, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("cooldown_max is not a duration: %w", err)
	}
	return int64(d / time.Second), nil
}

func validateCooldownSeconds(seconds int64) error {
	if seconds < minCooldownSeconds {
		return fmt.Errorf("cooldown_max_seconds must be at least %d", minCooldownSeconds)
	}
	if seconds > maxCooldownSeconds {
		return fmt.Errorf("cooldown_max_seconds %d exceeds the maximum of %d, the longest cooldown the router will apply", seconds, maxCooldownSeconds)
	}
	return nil
}

func (d limitDTO) toLimit(scope string) (trafficlimit.Limit, error) {
	if d.Concurrent == nil {
		return trafficlimit.Limit{}, fmt.Errorf("%s.concurrent is required (use 0 for unlimited)", scope)
	}
	if d.RPM == nil {
		return trafficlimit.Limit{}, fmt.Errorf("%s.rpm is required (use 0 for unlimited)", scope)
	}
	if d.TPM == nil {
		return trafficlimit.Limit{}, fmt.Errorf("%s.tpm is required (use 0 for unlimited)", scope)
	}
	return trafficlimit.Limit{Concurrent: *d.Concurrent, RPM: *d.RPM, TPM: *d.TPM}, nil
}

func (p policyDTO) toPolicy() (trafficlimit.Policy, error) {
	var out trafficlimit.Policy
	for _, scope := range []struct {
		name string
		dto  limitDTO
		into *trafficlimit.Limit
	}{
		{"organization", p.Organization, &out.Organization},
		{"user", p.User, &out.User},
		{"team", p.Team, &out.Team},
		{"key", p.Key, &out.Key},
		{"provider", p.Provider, &out.Provider},
		{"account", p.Account, &out.Account},
	} {
		limit, err := scope.dto.toLimit(scope.name)
		if err != nil {
			return trafficlimit.Policy{}, err
		}
		*scope.into = limit
	}
	out.Enforce = p.Enforce
	if len(p.Overrides) > 0 {
		out.Overrides = make(map[string]trafficlimit.Limit, len(p.Overrides))
		for k, v := range p.Overrides {
			limit, err := v.toLimit("overrides." + k)
			if err != nil {
				return trafficlimit.Policy{}, err
			}
			out.Overrides[k] = limit
		}
	}
	return out, nil
}

func (h *Handler) GetTrafficPolicy(c *gin.Context) {
	ctx := c.Request.Context()
	raw, err := h.service.GetValue(ctx, trafficPolicyKey)
	if err != nil {
		h.respondError(c, err, "failed to read the traffic policy")
		return
	}
	policy, err := trafficlimit.ParsePolicy(raw)
	if err != nil {
		h.respondError(c, err, "the stored traffic policy is not valid")
		return
	}

	rawCooldown, err := h.service.GetValue(ctx, cooldownMaxKey)
	if err != nil {
		h.respondError(c, err, "failed to read the cooldown ceiling")
		return
	}
	cooldown, err := parseCooldownSeconds(rawCooldown)
	if err != nil {
		h.respondError(c, err, "the stored cooldown ceiling is not valid")
		return
	}

	source := "env"
	for _, key := range []string{trafficPolicyKey, cooldownMaxKey} {
		if entry, err := h.service.GetEntry(ctx, key); err == nil && entry != nil &&
			entry.Source == adminconfig.SourceAdmin {
			source = "admin"
			break
		}
	}

	c.JSON(http.StatusOK, trafficPolicyResponse{
		Policy:                    policy,
		Default:                   trafficlimit.DefaultPolicy(),
		Source:                    source,
		Bounds:                    bounds(),
		Hot:                       isHot(),
		CooldownMaxSeconds:        cooldown,
		DefaultCooldownMaxSeconds: defaultCooldownMaxSeconds,
	})
}

func (h *Handler) UpdateTrafficPolicy(c *gin.Context) {
	var req policyDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body: expected a traffic policy object"})
		return
	}

	policy, err := req.toPolicy()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	encoded, err := json.Marshal(policy)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "traffic policy could not be encoded"})
		return
	}
	if _, err := trafficlimit.ParsePolicy(string(encoded)); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.CooldownMaxSeconds != nil {
		if err := validateCooldownSeconds(*req.CooldownMaxSeconds); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	entry, err := h.service.UpdateEntry(c.Request.Context(), trafficPolicyKey, string(encoded), h.updatedBy(c))
	h.logAudit(c, "update_traffic_policy", trafficPolicyKey, entry, err, errorStatus(err))
	if err != nil {
		h.respondError(c, err, "failed to update the traffic policy")
		return
	}

	stored, err := trafficlimit.ParsePolicy(entry.ConfigValue)
	if err != nil {
		h.respondError(c, err, "stored traffic policy could not be read back")
		return
	}

	cooldown := defaultCooldownMaxSeconds
	if req.CooldownMaxSeconds != nil {
		cdEntry, cdErr := h.service.UpdateEntry(c.Request.Context(), cooldownMaxKey,
			fmt.Sprintf("%ds", *req.CooldownMaxSeconds), h.updatedBy(c))
		h.logAudit(c, "update_inference_cooldown_max", cooldownMaxKey, cdEntry, cdErr, errorStatus(cdErr))
		if cdErr != nil {
			h.respondError(c, cdErr, "failed to update the cooldown ceiling")
			return
		}
		cooldown, err = parseCooldownSeconds(cdEntry.ConfigValue)
		if err != nil {
			h.respondError(c, err, "stored cooldown ceiling could not be read back")
			return
		}
	} else if raw, rErr := h.service.GetValue(c.Request.Context(), cooldownMaxKey); rErr == nil {
		if parsed, pErr := parseCooldownSeconds(raw); pErr == nil {
			cooldown = parsed
		}
	}

	c.JSON(http.StatusOK, trafficPolicyResponse{
		Policy:                    stored,
		Default:                   trafficlimit.DefaultPolicy(),
		Source:                    "admin",
		Bounds:                    bounds(),
		Hot:                       isHot(),
		CooldownMaxSeconds:        cooldown,
		DefaultCooldownMaxSeconds: defaultCooldownMaxSeconds,
	})
}

func (h *Handler) ResetTrafficPolicy(c *gin.Context) {
	ctx := c.Request.Context()
	entry, err := h.service.ResetEntry(ctx, trafficPolicyKey)
	h.logAudit(c, "reset_traffic_policy", trafficPolicyKey, entry, err, errorStatus(err))
	if err != nil {
		h.respondError(c, err, "failed to reset the traffic policy")
		return
	}
	policy, parseErr := trafficlimit.ParsePolicy(entry.ConfigValue)
	if parseErr != nil {
		policy = trafficlimit.DefaultPolicy()
	}

	cdEntry, cdErr := h.service.ResetEntry(ctx, cooldownMaxKey)
	h.logAudit(c, "reset_inference_cooldown_max", cooldownMaxKey, cdEntry, cdErr, errorStatus(cdErr))
	if cdErr != nil {
		h.respondError(c, cdErr, "failed to reset the cooldown ceiling")
		return
	}
	cooldown, cdParseErr := parseCooldownSeconds(cdEntry.ConfigValue)
	if cdParseErr != nil {
		cooldown = defaultCooldownMaxSeconds
	}

	c.JSON(http.StatusOK, trafficPolicyResponse{
		Policy:                    policy,
		Default:                   trafficlimit.DefaultPolicy(),
		Source:                    "env",
		Bounds:                    bounds(),
		Hot:                       isHot(),
		CooldownMaxSeconds:        cooldown,
		DefaultCooldownMaxSeconds: defaultCooldownMaxSeconds,
	})
}
