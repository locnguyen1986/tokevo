package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
	"tokevo/gateway/internal/delegation"
)

const runtimeConfigServiceName = "gateway"

const runtimeConfigMaxBody = 64 << 10

type runtimeConfigResponse struct {
	Service     string            `json:"service"`
	Fingerprint string            `json:"fingerprint"`
	Settings    map[string]string `json:"settings"`
}

type runtimeConfigPoller struct {
	url    string
	client *http.Client
	minter *delegation.Minter
	plane  *trafficPlane

	applied     string
	unsupported bool
}

func startRuntimeConfigPoller(ctx context.Context, cfg Config, minter *delegation.Minter, plane *trafficPlane) {
	if plane == nil {
		return
	}
	if !cfg.RuntimeConfigEnabled {
		log.Info().Msg("runtime traffic config: disabled; running the deployed settings")
		return
	}
	coreURL := strings.TrimRight(strings.TrimSpace(cfg.CoreURL), "/")
	if coreURL == "" {
		log.Warn().Msg("runtime traffic config: TOKEVO_CORE_URL not set; running the deployed settings")
		return
	}
	if minter == nil {
		log.Warn().Msg("runtime traffic config: minter unavailable; running the deployed settings")
		return
	}
	p := &runtimeConfigPoller{
		url:    coreURL + "/v1/internal/runtime-config/" + runtimeConfigServiceName,
		client: &http.Client{Timeout: 10 * time.Second},
		minter: minter,
		plane:  plane,
	}
	interval := cfg.RuntimeConfigPollInterval
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			p.pollOnce(ctx)
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
}

func (p *runtimeConfigPoller) pollOnce(ctx context.Context) {
	payload, err := p.fetch(ctx)
	if err != nil {
		return
	}
	if payload.Fingerprint == p.applied {
		return
	}
	p.plane.apply(payload.Settings)
	setEnvironmentOverrides(payload.Settings)
	p.applied = payload.Fingerprint
}

func (p *runtimeConfigPoller) fetch(ctx context.Context) (*runtimeConfigResponse, error) {
	requestID := uuid.NewString()
	token, err := p.minter.Mint(delegation.MintRequest{
		Subject:     "0",
		Type:        pkgdelegation.PrincipalService,
		Email:       "gateway@tokevo.internal",
		Audience:    contract.AudienceCore,
		Purpose:     contract.PurposeCoreAccess,
		Permissions: []string{contract.PurposeCoreAccess},
		RequestID:   requestID,
		TTL:         60 * time.Second,
	})
	if err != nil {
		log.Warn().Err(err).Msg("runtime traffic config: mint token failed")
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.url, nil)
	if err != nil {
		log.Warn().Err(err).Msg("runtime traffic config: build request failed")
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Request-ID", requestID)
	resp, err := p.client.Do(req)
	if err != nil {
		log.Warn().Err(err).Msg("runtime traffic config: GET failed; keeping the current settings")
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		if !p.unsupported {
			p.unsupported = true
			log.Warn().Str("url", p.url).
				Msg("runtime traffic config: core serves no settings for this service; keeping the current settings")
		}
		return nil, fmt.Errorf("runtime config unsupported")
	}
	p.unsupported = false
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		log.Warn().
			Int("status", resp.StatusCode).
			Str("url", p.url).
			Str("body", strings.TrimSpace(string(body))).
			Msg("runtime traffic config: non-200 from core; keeping the current settings")
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, runtimeConfigMaxBody+1))
	if err != nil {
		log.Warn().Err(err).Msg("runtime traffic config: read body failed")
		return nil, err
	}
	if len(raw) > runtimeConfigMaxBody {
		log.Warn().Int("limit", runtimeConfigMaxBody).
			Msg("runtime traffic config: response too large; keeping the current settings")
		return nil, fmt.Errorf("response too large")
	}
	var payload runtimeConfigResponse
	if err := json.Unmarshal(raw, &payload); err != nil {
		log.Warn().Err(err).Msg("runtime traffic config: malformed response; keeping the current settings")
		return nil, err
	}
	if payload.Service != runtimeConfigServiceName {
		log.Warn().Str("service", payload.Service).
			Msg("runtime traffic config: response addressed to another service; ignoring")
		return nil, fmt.Errorf("wrong service %q", payload.Service)
	}
	if payload.Fingerprint == "" {
		log.Warn().Msg("runtime traffic config: response carries no fingerprint; ignoring")
		return nil, fmt.Errorf("missing fingerprint")
	}
	return &payload, nil
}
