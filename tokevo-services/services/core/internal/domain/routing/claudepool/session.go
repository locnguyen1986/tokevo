package claudepool

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/core/internal/domain/routing/credentialsource"
	"tokevo/core/internal/domain/routing/sessionrouting"
)

type BeginRequest struct {
	OrgID             *uint
	UserID            uint
	ProviderKind      string
	ProviderEndpoints []string
	Shape             RequestShape
	AffinityKey       sessionrouting.Key
}

type Session struct {
	svc                 *Service
	orgID               uint
	userID              uint
	model               string
	affinityKey         string
	steps               []*Credential
	idx                 int
	current             *credentialsource.Credential
	poolStep            *Credential
	retries             int
	blockedFingerprints map[string]struct{}
	prev                *sessionCursor
	servedSource        credentialsource.Source
	servedID            *int64
	observed            bool
}

type sessionCursor struct {
	idx      int
	current  *credentialsource.Credential
	poolStep *Credential
	retries  int
	observed bool
}

func (s *Service) Begin(ctx context.Context, req BeginRequest) *Session {
	if s == nil || !s.PlatformEnabled() || req.OrgID == nil || *req.OrgID == 0 {
		return nil
	}
	if !strings.EqualFold(req.ProviderKind, "anthropic") {
		return nil
	}
	if !IsClaudeModel(req.Shape.modelID()) {
		return nil
	}
	if !s.endpointsAllowed(req.ProviderEndpoints) {
		log.Warn().Uint("org_id", *req.OrgID).Strs("endpoints", req.ProviderEndpoints).
			Msg("[claudepool] provider endpoint is not on the pool allowlist; using provider key")
		return nil
	}
	st, err := s.repo.GetOrgSettings(ctx, *req.OrgID)
	if err != nil {
		log.Warn().Err(err).Uint("org_id", *req.OrgID).Msg("[claudepool] settings read failed; using provider key")
		return nil
	}
	if st == nil || !st.Enabled {
		return nil
	}

	if !req.Shape.HasIdentityBlock() && !IsHaikuModel(req.Shape.haikuModel()) {
		return nil
	}

	rows, err := s.repo.ListSelectable(ctx, *req.OrgID, req.UserID)
	if err != nil {
		log.Warn().Err(err).Uint("org_id", *req.OrgID).Msg("[claudepool] credential list failed; using provider key")
		return nil
	}
	now := s.now()
	candidates := make([]*Credential, 0, len(rows))
	for i := range rows {
		c := &rows[i]
		if c.Selectable(now, s.cfg.UtilizationCeiling) {
			candidates = append(candidates, c)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	key := legacyAffinityKey(req.UserID, req.Shape.Model)
	if !req.AffinityKey.IsZero() {
		key = req.AffinityKey.Hex()
	}
	if id, ok := s.affinity.Get(ctx, key); ok {
		candidates = reorderByAffinity(candidates, id)
	}

	var steps []*Credential
	if st.CredentialOrder == OrderProviderFirst {
		steps = append(steps, nil)
		steps = append(steps, candidates...)
	} else {
		steps = append(steps, candidates...)
		steps = append(steps, nil)
	}
	sess := &Session{
		svc:                 s,
		orgID:               *req.OrgID,
		userID:              req.UserID,
		model:               req.Shape.Model,
		affinityKey:         key,
		steps:               steps,
		idx:                 -1,
		blockedFingerprints: map[string]struct{}{},
	}
	sess.advance(ctx)
	return sess
}

func (s *Service) endpointsAllowed(endpoints []string) bool {
	if len(endpoints) == 0 {
		return false
	}
	for _, raw := range endpoints {
		if !HostAllowed(raw, s.cfg.AllowedHosts) {
			return false
		}
	}
	return true
}

func HostAllowed(rawURL string, allowed []string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, a := range allowed {
		if host == strings.ToLower(strings.TrimSpace(a)) {
			return true
		}
	}
	return false
}

func (s *Session) advance(ctx context.Context) bool {
	for {
		s.idx++
		if s.idx >= len(s.steps) {
			s.current = nil
			s.poolStep = nil
			return false
		}
		step := s.steps[s.idx]
		if step == nil {
			s.current = nil
			s.poolStep = nil
			return true
		}
		if step.AccountFingerprint != "" {
			if _, blocked := s.blockedFingerprints[step.AccountFingerprint]; blocked {
				continue
			}
		}
		scheme := schemeFor(step.TokenType)
		if !s.svc.canOpen(step.KeyID) {
			log.Warn().Int64("credential_id", step.ID).Str("key_id", step.KeyID).
				Msg("[claudepool] skipping credential under a key id this process cannot open")
			continue
		}
		plain, err := s.svc.cipher.Decrypt(step.KeyID, step.Ciphertext, AAD(s.orgID))
		if err != nil {
			log.Warn().Err(err).Int64("credential_id", step.ID).Str("key_id", step.KeyID).
				Msg("[claudepool] cannot decrypt credential; marking invalid and skipping")
			if merr := s.svc.repo.MarkInvalid(ctx, step.ID); merr != nil {
				log.Debug().Err(merr).Int64("credential_id", step.ID).Msg("[claudepool] mark invalid failed")
			}
			continue
		}
		id := step.ID
		s.poolStep = step
		s.current = &credentialsource.Credential{
			Secret:             plain,
			Scheme:             scheme,
			Source:             credentialsource.SourcePool,
			PoolCredentialID:   &id,
			AccountFingerprint: step.AccountFingerprint,
		}
		return true
	}
}

func schemeFor(tokenType string) credentialsource.Scheme {
	if tokenType == TokenTypeAPIKey {
		return credentialsource.SchemeAPIKey
	}
	return credentialsource.SchemeBearer
}

func (s *Session) Credential() *credentialsource.Credential {
	if s == nil {
		return nil
	}
	return s.current
}

func (s *Session) Observe(ctx context.Context, obs Observation) {
	if s == nil {
		return
	}
	s.observed = true
	s.servedSource = credentialsource.SourceOf(s.current)
	if s.current != nil {
		s.servedID = s.current.PoolCredentialID
	} else {
		s.servedID = nil
	}
	if s.poolStep == nil {
		return
	}
	id := s.poolStep.ID
	now := s.svc.now()
	switch {
	case obs.Status >= 200 && obs.Status < 300:
		if err := s.svc.repo.RecordUse(ctx, id, obs, now); err != nil {
			log.Debug().Err(err).Int64("credential_id", id).Msg("[claudepool] record use failed")
		}
		s.svc.affinity.Set(ctx, s.affinityKey, id, s.svc.cfg.AffinityTTL)
	case obs.Status == 401 || obs.Status == 403:
		log.Warn().Int64("credential_id", id).Int("status", obs.Status).
			Msg("[claudepool] upstream rejected the credential; marking invalid")
		if err := s.svc.repo.MarkInvalid(ctx, id); err != nil {
			log.Debug().Err(err).Int64("credential_id", id).Msg("[claudepool] mark invalid failed")
		}
	case obs.Status == 429 && obs.IsShapeRejection():
		log.Warn().Int64("credential_id", id).Uint("org_id", s.orgID).Str("model", s.model).
			Msg("[claudepool] shape rejection on a pooled call (identity block missing) — policy detection missed a case")
	case obs.Status == 429:
		backoff := s.svc.cfg.DefaultRateLimitBackoff
		if obs.HasRetryAfter && obs.RetryAfter > 0 {
			backoff = obs.RetryAfter
		}
		if err := s.svc.repo.MarkRateLimited(ctx, id, now.Add(backoff)); err != nil {
			log.Debug().Err(err).Int64("credential_id", id).Msg("[claudepool] mark rate-limited failed")
		}
		if s.poolStep.AccountFingerprint != "" {
			s.blockedFingerprints[s.poolStep.AccountFingerprint] = struct{}{}
		}
	}
}

func (s *Session) Next(ctx context.Context, obs Observation) (*credentialsource.Credential, bool) {
	if s == nil || !obs.IsCredentialRejection() {
		return nil, false
	}
	if s.retries >= s.svc.cfg.MaxRetries {
		log.Info().Uint("org_id", s.orgID).Int("retries", s.retries).
			Msg("[claudepool] retry cap reached; surfacing the upstream answer")
		return nil, false
	}
	saved := &sessionCursor{idx: s.idx, current: s.current, poolStep: s.poolStep, retries: s.retries, observed: s.observed}
	if !s.advance(ctx) {
		s.idx, s.current, s.poolStep = saved.idx, saved.current, saved.poolStep
		return nil, false
	}
	s.prev = saved
	s.retries++
	s.observed = false
	return s.current, true
}

func (s *Session) Undo() {
	if s == nil || s.prev == nil {
		return
	}
	s.idx, s.current, s.poolStep = s.prev.idx, s.prev.current, s.prev.poolStep
	s.retries, s.observed = s.prev.retries, s.prev.observed
	s.prev = nil
}

func (s *Session) Served() (credentialsource.Source, *int64) {
	if s == nil {
		return credentialsource.SourceProviderKey, nil
	}
	if !s.observed {
		return credentialsource.SourceOf(s.current), poolID(s.current)
	}
	return s.servedSource, s.servedID
}

func poolID(c *credentialsource.Credential) *int64 {
	if c == nil {
		return nil
	}
	return c.PoolCredentialID
}

func ObservationFromResponse(status int, header map[string][]string, body string) Observation {
	obs := Observation{Status: status, Body: body}
	get := func(k string) string {
		if header == nil {
			return ""
		}
		for hk, v := range header {
			if strings.EqualFold(hk, k) && len(v) > 0 {
				return strings.TrimSpace(v[0])
			}
		}
		return ""
	}
	if ra := get("Retry-After"); ra != "" {
		obs.HasRetryAfter = true
		if secs, err := strconv.ParseInt(ra, 10, 64); err == nil {
			obs.RetryAfter = time.Duration(secs) * time.Second
		} else if t, err := time.Parse(time.RFC1123, ra); err == nil {
			obs.RetryAfter = time.Until(t)
		}
	}
	if v := get("anthropic-ratelimit-unified-5h-utilization"); v != "" {
		if f, ok := parseFloat(v); ok {
			obs.Util5h = &f
		}
	}
	if v := get("anthropic-ratelimit-unified-7d-utilization"); v != "" {
		if f, ok := parseFloat(v); ok {
			obs.Util7d = &f
		}
	}
	if v := get("anthropic-ratelimit-unified-reset"); v != "" {
		if secs, ok := parseInt(v); ok {
			t := time.Unix(secs, 0).UTC()
			obs.UtilResetAt = &t
		}
	}
	return obs
}

func parseFloat(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f, err == nil
}

func parseInt(s string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n, err == nil
}
