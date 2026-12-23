package orgcredential

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/credentialsource"
)

type RouteRequest struct {
	OrgID              uint
	Model              string
	Dialect            Dialect
	PlatformRoutable   bool
	PreferCredentialID int64
}

type Route struct {
	CredentialID       int64
	CredentialPublicID string
	Alias              string
	Kind               string
	OrganizationID     uint
	Endpoint           Endpoint
	UpstreamModel      string
	ModelPublicID      string
	InternalPricing    domainmodel.Pricing
	ListPricing        *domainmodel.Pricing
	PricingVersion     string
	TokenLimits        *domainmodel.TokenLimits
	Fallback           bool
	MayFallBack        bool

	secret      string
	ciphertext  string
	fingerprint string
	headers     map[string]string
}

func (r *Route) Credential() *credentialsource.Credential {
	id := r.CredentialID
	return &credentialsource.Credential{
		Secret:             r.secret,
		Scheme:             credentialsource.SchemeAPIKey,
		Source:             credentialsource.SourceOrgKey,
		OrgCredentialID:    &id,
		AccountFingerprint: "byok:" + r.fingerprint,
		Headers:            credentialsource.CloneUpstreamHeaders(r.headers),
	}
}

func (r *Route) Provider() *domainmodel.Provider {
	kind := domainmodel.ProviderOpenAI
	if r.Kind == KindAnthropic {
		kind = domainmodel.ProviderAnthropic
	}
	return &domainmodel.Provider{
		OrganizationID: r.OrganizationID,
		PublicID:       "byok:" + r.CredentialPublicID,
		DisplayName:    r.Alias,
		Kind:           kind,
		Category:       domainmodel.ProviderCategoryLLM,
		BaseURL:        r.Endpoint.BaseURL,
		Active:         true,
		Metadata:       map[string]string{"capacity_group": "byok-" + r.CredentialPublicID},
	}
}

func (r *Route) ProviderModel() *domainmodel.ProviderModel {
	return &domainmodel.ProviderModel{
		ModelPublicID:           r.ModelPublicID,
		ProviderOriginalModelID: r.UpstreamModel,
		Pricing:                 r.InternalPricing,
		TokenLimits:             r.TokenLimits,
		Active:                  true,
	}
}

const strictRefresh = time.Minute

type strictSet struct {
	mu         sync.RWMutex
	orgs       map[uint]bool
	loadedAt   time.Time
	refreshing atomic.Bool
	again      atomic.Bool
	noted      map[uint]bool
	reads      int
}

func (s *Service) RefreshStrict(ctx context.Context) error {
	s.strict.mu.Lock()
	if s.strict.reads == 0 {
		s.strict.noted = map[uint]bool{}
	}
	s.strict.reads++
	s.strict.mu.Unlock()
	ids, err := s.repo.StrictOrganizations(ctx)
	s.strict.mu.Lock()
	defer s.strict.mu.Unlock()
	s.strict.reads--
	noted := s.strict.noted
	if s.strict.reads == 0 {
		s.strict.noted = nil
	}
	if err != nil {
		return err
	}
	orgs := make(map[uint]bool, len(ids))
	for _, id := range ids {
		orgs[id] = true
	}
	for id, strict := range noted {
		if strict {
			orgs[id] = true
		} else {
			delete(orgs, id)
		}
	}
	s.strict.orgs, s.strict.loadedAt = orgs, s.now()
	return nil
}

func (s *Service) refreshStrictAsync() {
	s.strict.again.Store(true)
	if !s.strict.refreshing.CompareAndSwap(false, true) {
		return
	}
	s.background(s.runStrictRefresh)
}

func (s *Service) runStrictRefresh() {
	for {
		for s.strict.again.Swap(false) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := s.RefreshStrict(ctx)
			cancel()
			if err != nil {
				log.Warn().Err(err).Msg("[byok] cannot re-read the organizations whose keys must not fall back; keeping the last set")
			}
		}
		s.strict.refreshing.Store(false)
		if !s.strict.again.Load() || !s.strict.refreshing.CompareAndSwap(false, true) {
			return
		}
	}
}

func (s *Service) maybeRefreshStrict() {
	s.strict.mu.RLock()
	due := s.now().Sub(s.strict.loadedAt) >= strictRefresh
	s.strict.mu.RUnlock()
	if due {
		s.refreshStrictAsync()
	}
}

func (s *Service) OrgHasNoKeys(ctx context.Context, orgID uint) bool {
	if orgID == 0 || s.cipher == nil {
		return true
	}
	absent, err := s.keysAbsent(ctx, orgID)
	return err == nil && absent
}

func (s *Service) keysAbsent(ctx context.Context, orgID uint) (bool, error) {
	if v, ok := s.hasKeys.Load(orgID); ok {
		e := v.(hasKeysEntry)
		if s.now().Before(e.expires) && !e.has {
			return true, nil
		}
	}
	if err := s.requireEnabled(ctx, orgID); err != nil {
		if !errors.Is(err, ErrFeatureDisabled) {
			return false, err
		}
		s.hasKeys.Store(orgID, hasKeysEntry{has: false, expires: s.now().Add(15 * time.Second)})
		s.noteStrict(orgID, false)
		return true, nil
	}
	n, err := s.repo.CountCredentials(ctx, orgID)
	if err != nil {
		return false, err
	}
	s.hasKeys.Store(orgID, hasKeysEntry{has: n > 0, expires: s.now().Add(15 * time.Second)})
	if n == 0 {
		s.noteStrict(orgID, false)
		return true, nil
	}
	return false, nil
}

func (s *Service) Route(ctx context.Context, req RouteRequest) (route *Route, err error) {
	defer func() {
		if err != nil && !errors.Is(err, ErrNoServableKey) && s.rememberedStrict(req.OrgID) {
			log.Warn().Err(err).Uint("org_id", req.OrgID).Str("model", req.Model).
				Msg("[byok] org route lookup failed for an organization that does not fall back; refusing rather than serving on Tokevo")
			route, err = nil, ErrNoServableKey
		}
	}()
	if req.OrgID == 0 || req.Model == "" || s.cipher == nil {
		return nil, nil
	}
	s.maybeRefreshStrict()
	absent, err := s.keysAbsent(ctx, req.OrgID)
	if err != nil {
		return nil, err
	}
	if absent {
		return nil, nil
	}
	st, err := s.settings(ctx, req.OrgID)
	if err != nil {
		return nil, err
	}
	if st.ForbidsFallback() {
		s.noteStrict(req.OrgID, true)
	}
	if st.Precedence == PrecedencePlatformFirst && req.PlatformRoutable {
		return nil, nil
	}
	cands, err := s.repo.RouteCandidates(ctx, req.OrgID, req.Model)
	if err != nil {
		return nil, err
	}
	for _, cand := range cands {
		if cand.Credential.Pinned {
			s.noteStrict(req.OrgID, true)
		}
	}
	if req.PreferCredentialID != 0 {
		sort.SliceStable(cands, func(i, j int) bool {
			return cands[i].Credential.ID == req.PreferCredentialID && cands[j].Credential.ID != req.PreferCredentialID
		})
	}
	held := ""
	for _, cand := range cands {
		c := cand.Credential
		t, ok := TemplateFor(c.Kind)
		if !ok || !t.Speaks(req.Dialect) || !st.KindAllowed(c.Kind) {
			continue
		}
		ep, ok := s.cfg.Endpoints.EndpointFor(c.Kind)
		if !ok {
			continue
		}
		if c.Status != StatusActive {
			held = c.Kind
			continue
		}
		secret, err := s.decryptForRoute(ctx, &c)
		if err != nil {
			held = c.Kind
			continue
		}
		r := &Route{
			CredentialID:       c.ID,
			CredentialPublicID: c.PublicID,
			Alias:              c.Alias,
			Kind:               c.Kind,
			OrganizationID:     c.OrganizationID,
			Endpoint:           ep,
			UpstreamModel:      cand.Model.UpstreamModelID,
			ModelPublicID:      req.Model,
			Fallback:           st.AllowFallback && st.Precedence != PrecedenceOrgOnly && !c.Pinned,
			secret:             secret,
			ciphertext:         c.Ciphertext,
			fingerprint:        c.AccountFingerprint,
			headers:            c.UpstreamHeaders,
		}
		if err := s.priceRoute(ctx, r); err != nil {
			return nil, err
		}
		return r, nil
	}
	if held != "" && (!req.PlatformRoutable || !st.AllowFallback || st.Precedence == PrecedenceOrgOnly || s.PinnedForKind(ctx, req.OrgID, held)) {
		return nil, ErrNoServableKey
	}
	return nil, nil
}

func (s *Service) noteStrict(orgID uint, strict bool) {
	s.strict.mu.Lock()
	defer s.strict.mu.Unlock()
	if s.strict.orgs == nil {
		s.strict.orgs = map[uint]bool{}
	}
	if strict {
		s.strict.orgs[orgID] = true
	} else {
		delete(s.strict.orgs, orgID)
	}
	if s.strict.noted != nil {
		s.strict.noted[orgID] = strict
	}
}

func (s *Service) markStrict(orgID uint) {
	s.noteStrict(orgID, true)
}

func (s *Service) rememberedStrict(orgID uint) bool {
	s.strict.mu.RLock()
	defer s.strict.mu.RUnlock()
	return s.strict.orgs[orgID]
}

func (s *Service) decryptForRoute(ctx context.Context, c *Credential) (string, error) {
	key := fmt.Sprintf("%s@%d", c.PublicID, c.UpdatedAt.UnixNano())
	if v, ok := s.undecryptable.Load(key); ok {
		if s.now().Before(v.(time.Time)) {
			return "", errUndecryptable
		}
		s.undecryptable.Delete(key)
	}
	secret, err := s.decrypt(c)
	if err != nil {
		s.undecryptable.Store(key, s.now().Add(time.Minute))
		log.Error().Err(err).Str("credential", c.PublicID).Str("key_id", c.KeyID).
			Msg("[byok] cannot decrypt an organization key on this server; check TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY")
		_ = s.repo.RecordError(ctx, c.ID, "decrypt_failed")
		return "", err
	}
	return secret, nil
}

var errUndecryptable = errors.New("orgcredential: this server cannot decrypt the key (cached)")

func (s *Service) priceRoute(ctx context.Context, r *Route) error {
	list, err := s.repo.ListPrices(ctx, []string{r.ModelPublicID})
	if err != nil {
		return err
	}
	if lp, ok := list[r.ModelPublicID]; ok {
		p := lp.Pricing
		r.ListPricing = &p
		r.InternalPricing = p
		r.PricingVersion = PricingVersion("list", p)
		r.TokenLimits = lp.TokenLimits
	}
	o, err := s.repo.CurrentPrice(ctx, r.OrganizationID, r.ModelPublicID)
	if err != nil {
		return err
	}
	if o != nil {
		r.InternalPricing = o.Lines
		r.PricingVersion = o.Version
	}
	return nil
}

func (s *Service) PinnedForKind(ctx context.Context, orgID uint, kind string) bool {
	creds, err := s.repo.ListCredentials(ctx, orgID)
	if err != nil {
		log.Warn().Err(err).Uint("org_id", orgID).Msg("[byok] cannot read the pinned keys; not falling back")
		return true
	}
	for _, c := range creds {
		if c.Kind == kind && c.Pinned {
			return true
		}
	}
	return false
}

func (s *Service) Observe(ctx context.Context, r *Route, status int, errorBody string) {
	if r == nil || status == 0 {
		return
	}
	switch {
	case status >= 200 && status < 300:
		s.touch(ctx, r.CredentialID)
	case status == http.StatusUnauthorized:
		c := &Credential{ID: r.CredentialID, PublicID: r.CredentialPublicID, OrganizationID: r.OrganizationID, Ciphertext: r.ciphertext}
		s.autoDisable(ctx, c, "401 "+upstreamErrorType(errorBody, "authentication_error"),
			fmt.Sprintf("%s answered 401 %s on %s", providerName(r.Kind), upstreamErrorType(errorBody, "authentication_error"), r.UpstreamModel))
	case status == http.StatusForbidden:
		detail := "403 " + upstreamErrorType(errorBody, "permission_error")
		_ = s.repo.RecordError(ctx, r.CredentialID, detail)
		if !s.refusedRepeatedly(r.CredentialID, r.ModelPublicID) {
			return
		}
		if err := s.repo.SetModelAccess(ctx, r.CredentialID, r.ModelPublicID, AccessDenied, detail); err != nil {
			log.Warn().Err(err).Msg("[byok] could not record model access")
		}
		c := &Credential{ID: r.CredentialID, PublicID: r.CredentialPublicID, OrganizationID: r.OrganizationID}
		s.event(ctx, c, EventModelDenied, fmt.Sprintf("%s: %s, %d times in %s", r.ModelPublicID, detail, deniedAfter, deniedWindow), nil)
		s.invalidate(r.OrganizationID, r.CredentialPublicID)
	case status == http.StatusNotFound && modelMissing(errorBody):
		detail := "404 " + upstreamErrorType(errorBody, "not_found")
		_ = s.repo.RecordError(ctx, r.CredentialID, detail)
		if err := s.repo.SetModelAccess(ctx, r.CredentialID, r.ModelPublicID, AccessUnlisted, detail); err != nil {
			log.Warn().Err(err).Msg("[byok] could not record model access")
		}
		c := &Credential{ID: r.CredentialID, PublicID: r.CredentialPublicID, OrganizationID: r.OrganizationID}
		s.event(ctx, c, EventModelDenied, fmt.Sprintf("%s: the provider no longer has %s (%s)", r.ModelPublicID, r.UpstreamModel, detail), nil)
		s.invalidate(r.OrganizationID, r.CredentialPublicID)
	case status == http.StatusTooManyRequests, status >= 500:
		_ = s.repo.RecordError(ctx, r.CredentialID, fmt.Sprintf("%d %s", status, upstreamErrorType(errorBody, "upstream_error")))
	}
}

const (
	deniedAfter  = 3
	deniedWindow = 10 * time.Minute
)

func (s *Service) refusedRepeatedly(credentialID int64, modelPublicID string) bool {
	key := fmt.Sprintf("%d:%s", credentialID, modelPublicID)
	now := s.now()
	s.refusalsMu.Lock()
	defer s.refusalsMu.Unlock()
	if s.refusals == nil {
		s.refusals = map[string][]time.Time{}
	}
	recent := s.refusals[key][:0]
	for _, at := range s.refusals[key] {
		if now.Sub(at) < deniedWindow {
			recent = append(recent, at)
		}
	}
	recent = append(recent, now)
	if len(recent) >= deniedAfter {
		delete(s.refusals, key)
		return true
	}
	s.refusals[key] = recent
	return false
}

func providerName(kind string) string {
	if t, ok := TemplateFor(kind); ok && t.DisplayName != "" {
		return t.DisplayName
	}
	return kind
}

func (s *Service) touch(ctx context.Context, id int64) {
	now := s.now()
	if v, ok := s.touched.Load(id); ok && now.Sub(v.(time.Time)) < 30*time.Second {
		return
	}
	s.touched.Store(id, now)
	if err := s.repo.TouchUsed(ctx, id, now); err != nil {
		log.Warn().Err(err).Msg("[byok] could not record last use")
	}
}

func (s *Service) autoDisable(ctx context.Context, c *Credential, code, reason string) {
	changed, err := s.repo.MarkInvalid(ctx, c.ID, c.Ciphertext, code, reason)
	if err != nil {
		log.Warn().Err(err).Msg("[byok] could not disable an org credential")
		return
	}
	s.invalidate(c.OrganizationID, c.PublicID)
	if changed {
		log.Warn().Str("credential", c.PublicID).Uint("org_id", c.OrganizationID).Str("code", code).
			Msg("[byok] org credential auto-disabled")
		s.event(ctx, c, EventAutoDisabled, reason, nil)
	}
}

func modelMissing(body string) bool {
	return strings.Contains(body, `"model_not_found"`) || strings.Contains(body, `"not_found_error"`)
}

func upstreamErrorType(body, fallback string) string {
	for _, key := range []string{`"type":"`, `"code":"`} {
		rest := body
		for {
			i := strings.Index(rest, key)
			if i < 0 {
				break
			}
			rest = rest[i+len(key):]
			if j := strings.Index(rest, `"`); j > 0 && j < 64 && rest[:j] != "error" {
				return rest[:j]
			}
		}
	}
	return fallback
}

func (s *Service) RouteForResponse(ctx context.Context, orgID uint, credentialID int64) (*Route, error) {
	if orgID == 0 || credentialID == 0 || s.cipher == nil {
		return nil, nil
	}
	if err := s.requireEnabled(ctx, orgID); err != nil {
		if errors.Is(err, ErrFeatureDisabled) {
			return nil, ErrNoServableKey
		}
		return nil, err
	}
	creds, err := s.repo.ListCredentials(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for i := range creds {
		c := creds[i]
		if c.ID != credentialID {
			continue
		}
		st, err := s.settings(ctx, orgID)
		if err != nil {
			return nil, err
		}
		ep, ok := s.cfg.Endpoints.EndpointFor(c.Kind)
		if !ok || !st.KindAllowed(c.Kind) || c.Status != StatusActive {
			return nil, ErrNoServableKey
		}
		secret, err := s.decryptForRoute(ctx, &c)
		if err != nil {
			return nil, ErrNoServableKey
		}
		return &Route{CredentialID: c.ID, CredentialPublicID: c.PublicID, Alias: c.Alias, Kind: c.Kind,
			OrganizationID: c.OrganizationID, Endpoint: ep, secret: secret, ciphertext: c.Ciphertext, fingerprint: c.AccountFingerprint,
			headers: c.UpstreamHeaders}, nil
	}
	return nil, nil
}
