package realtime

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/billing/billingceiling"
	"tokevo/core/internal/domain/billing/billingroute"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/content/guardrail"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/platform/adminconfig"
	modelhandler "tokevo/core/internal/handlers/catalog/models"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/passthrough"
	"tokevo/core/internal/handlers/inference/unknownmodel"
	"tokevo/core/internal/handlers/inference/usagelimitguard"
	"tokevo/core/internal/infra/inference"
	"tokevo/core/internal/infra/realtimestore"
)

const EphemeralHeader = "X-Tokevo-Realtime-Ephemeral"

const TokenPrefix = "tkrt_"

const (
	tokenKeyPrefix   = "realtime:token:"
	handshakeTimeout = 15 * time.Second
	maxFrameBytes    = 16 << 20
)

type resolver interface {
	SelectProviderModelAtLegacyPrices(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
	CallProviderForModelKey(ctx context.Context, modelPublicID string) (*domainmodel.Provider, error)
	ProviderModelByID(ctx context.Context, id uint) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

type upstreamResolver interface {
	ResolveRealtimeUpstream(ctx context.Context, provider *domainmodel.Provider) (inference.RealtimeUpstream, error)
}

type Handler struct {
	cfg       settings
	live      func() settings
	resolver  resolver
	upstreams upstreamResolver
	gate      *creditgate.Gate
	limits    *usagelimits.Service
	guardrail *guardrail.Service
	store     realtimestore.Store
	http      *http.Client

	mu       sync.Mutex
	perOrg   map[string]int
	sessions map[*session]struct{}
	drain    chan struct{}
	drained  sync.Once
	owner    string
	observe  func(*ticket, settledUsage)
	refuse   func(creditgate.Request) error
}

type settings struct {
	enabled            bool
	maxSession         time.Duration
	idle               time.Duration
	maxOutput          int
	maxPerOrg          int
	transcriptionModel string

	speechEnabled       bool
	speechModel         string
	speechFallbackModel string
	speechVoice         string
	speechFormat        string
	speechRetries       int
	speechMaxInputChars int
}

var (
	unlimitedAtFloor  = map[string]bool{adminconfig.KeyRealtimeMaxSessionsPerOrg: true}
	unlimitedFallback = map[string]int{adminconfig.KeyRealtimeMaxSessionsPerOrg: defaultSettings.maxPerOrg}
)

var clampWarned sync.Map

var defaultSettings = settings{enabled: true, maxSession: 15 * time.Minute, idle: 5 * time.Minute, maxOutput: 4096, maxPerOrg: 20,
	speechEnabled: true, speechModel: "openai/gpt-realtime-2.1-mini", speechVoice: "marin", speechFormat: "wav",
	speechRetries: 2, speechMaxInputChars: 4096}

func settingsFrom(cfg *config.Config) settings {
	clamp := func(key string, v int) int {
		b, ok := adminconfig.AudioIntBounds[key]
		if !ok {
			return v
		}
		held := min(max(v, b.Min), b.Max)
		if v < b.Min && unlimitedAtFloor[key] {
			held = unlimitedFallback[key]
		}
		if held != v {
			if _, seen := clampWarned.LoadOrStore(fmt.Sprintf("%s=%d", key, v), true); !seen {
				log.Warn().Str("key", key).Int("value", v).Int("used", held).Int("min", b.Min).Int("max", b.Max).
					Msg("[realtime] audio setting outside its range; using the nearer bound")
			}
		}
		return held
	}
	s := settings{
		enabled:            cfg.RealtimeEnabled,
		maxSession:         time.Duration(clamp(adminconfig.KeyRealtimeMaxSessionSeconds, cfg.RealtimeMaxSessionSeconds)) * time.Second,
		idle:               time.Duration(clamp(adminconfig.KeyRealtimeIdleTimeoutSeconds, cfg.RealtimeIdleTimeoutSeconds)) * time.Second,
		maxOutput:          clamp(adminconfig.KeyRealtimeOutputCap, cfg.RealtimeMaxOutputTokens),
		maxPerOrg:          clamp(adminconfig.KeyRealtimeMaxSessionsPerOrg, cfg.RealtimeMaxSessionsPerOrg),
		transcriptionModel: strings.TrimSpace(cfg.RealtimeTranscriptionModel),

		speechEnabled:       cfg.SpeechEnabled,
		speechModel:         strings.TrimSpace(cfg.SpeechModel),
		speechFallbackModel: strings.TrimSpace(cfg.SpeechFallbackModel),
		speechVoice:         strings.TrimSpace(cfg.SpeechVoice),
		speechFormat:        strings.TrimSpace(cfg.SpeechFormat),
		speechRetries:       clamp(adminconfig.KeySpeechRetries, cfg.SpeechRetries),
		speechMaxInputChars: clamp(adminconfig.KeySpeechMaxInputChars, cfg.SpeechMaxInputChars),
	}
	if s.speechModel == "" {
		s.speechModel = defaultSettings.speechModel
	}
	if !slices.Contains(adminconfig.SpeechVoices, s.speechVoice) {
		s.speechVoice = defaultSettings.speechVoice
	}
	if !slices.Contains(adminconfig.SpeechFormats, s.speechFormat) {
		s.speechFormat = defaultSettings.speechFormat
	}
	return s
}

func (h *Handler) conf() settings {
	if h.live != nil {
		return h.live()
	}
	return h.cfg
}

func NewHandler(
	cfg *config.Config,
	inferenceProvider *inference.InferenceProvider,
	providerHandler *modelhandler.ProviderHandler,
	usageLimitSvc *usagelimits.Service,
	creditGate *creditgate.Gate,
	guardrailSvc *guardrail.Service,
) *Handler {
	h := &Handler{
		resolver:  providerHandler,
		upstreams: inferenceProvider,
		gate:      creditGate,
		limits:    usageLimitSvc,
		guardrail: guardrailSvc,
		store:     realtimestore.New(cfg),
		http:      &http.Client{Timeout: 30 * time.Second},
		perOrg:    map[string]int{},
		sessions:  map[*session]struct{}{},
		drain:     make(chan struct{}),
		owner:     uuid.NewString(),
	}
	h.cfg = defaultSettings
	if cfg != nil {
		h.cfg = settingsFrom(cfg)
		boot := h.cfg
		h.live = func() settings {
			if rt := config.Runtime(); rt != nil {
				return settingsFrom(rt)
			}
			return boot
		}
	}
	return h
}

func (h *Handler) Drain() {
	h.drained.Do(func() { close(h.drain) })
}

func (h *Handler) resolveModel(ctx context.Context, name string, dialect billingceiling.Dialect) (pricedModel, int, string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return pricedModel{}, http.StatusBadRequest, "model is required"
	}
	pm, p, err := h.resolver.SelectProviderModelAtLegacyPrices(ctx, name)
	if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		log.Error().Err(err).Str("model", name).Msg("[realtime] model resolution failed")
		return pricedModel{}, http.StatusInternalServerError, "could not resolve the model"
	}
	if err != nil || pm == nil || p == nil {
		return pricedModel{}, http.StatusNotFound, fmt.Sprintf("model not found: %s", name)
	}
	switch p.Kind {
	case domainmodel.ProviderOpenAI, domainmodel.ProviderCustom:
	default:
		return pricedModel{}, http.StatusBadRequest, fmt.Sprintf("model %s is not served by an OpenAI Realtime provider", name)
	}
	m := pricedModel{key: passthrough.CanonicalModelKey(name, pm), upstream: domainmodel.UpstreamModelID(pm), providerModel: pm, provider: p}
	if !pricedFor(pm, dialect) {
		return pricedModel{}, http.StatusBadRequest, fmt.Sprintf("model %s is not priced for %s", name, dialect)
	}
	return m, 0, ""
}

func pricedFor(pm *domainmodel.ProviderModel, dialect billingceiling.Dialect) bool {
	has := map[domainmodel.PriceUnit]bool{}
	for _, l := range pm.Pricing.Lines {
		has[l.Unit] = true
	}
	switch dialect {
	case billingceiling.DialectTranscription:
		return has[domainmodel.Per1KAudioInputSeconds]
	default:
		return has[domainmodel.Per1KAudioInputTokens] && has[domainmodel.Per1KAudioOutputTokens]
	}
}

func (h *Handler) sameModel(ctx context.Context, name, key string) bool {
	if name == key {
		return true
	}
	pm, _, err := h.resolver.SelectProviderModelAtLegacyPrices(ctx, name)
	return err == nil && pm != nil && passthrough.CanonicalModelKey(name, pm) == key
}

func (h *Handler) resolveTranscriptionModel(ctx context.Context, name string) (pricedModel, string) {
	m, _, problem := h.resolveModel(ctx, name, billingceiling.DialectTranscription)
	return m, problem
}

func (h *Handler) guardrailRefusal(c *gin.Context, orgID uint) bool {
	if h.guardrail == nil || orgID == 0 {
		return false
	}
	ar, _ := contract.AuthorizedRequestFromContext(c)
	rt, err := h.guardrail.Resolve(c.Request.Context(), orgID, ar.Principal.APIKeyID)
	if err != nil {
		writeError(c, http.StatusServiceUnavailable, "guardrail policy could not be resolved; realtime is refused rather than served unscreened", "guardrail_unavailable")
		return true
	}
	if !rt.AllowsUnscreenedVoice() {
		writeError(c, http.StatusForbidden, "this organization's guardrail policy cannot screen realtime audio, so realtime is not available to it; an organization admin can allow unscreened voice on the policy", "guardrail_policy_unsupported")
		return true
	}
	return false
}

func (h *Handler) newMeter(c *gin.Context, userID uint, kind billingroute.Producer, sessionID string) *meter {
	subject := usagelimitguard.ResolveSubject(c.Request.Context(), c, h.limits, userID)
	return &meter{c: c, gate: h.gate, limits: h.limits, userID: userID, orgID: subject.OrganizationID,
		sessionID: sessionID, turnKind: kind, observe: h.observe, refuse: h.refuse}
}

func (h *Handler) probe(c *gin.Context, m *meter, model pricedModel) bool {
	tk, err := m.openTurn(c.Request.Context(), model, model.outputCap(h.conf().maxOutput))
	if err != nil {
		if !creditgate.WriteAdmissionRefusal(c, err) {
			writeError(c, http.StatusServiceUnavailable, "billing could not admit the session; retry shortly", "billing_unavailable")
		}
		return false
	}
	tk.abandon(c.Request.Context(), "connect-time affordability probe")
	return true
}

const probeSeconds = 30

func (h *Handler) probeTranscription(c *gin.Context, m *meter, model pricedModel) bool {
	tk, err := m.openTranscription(c.Request.Context(), model, probeSeconds)
	if err != nil {
		if !creditgate.WriteAdmissionRefusal(c, err) {
			writeError(c, http.StatusServiceUnavailable, "billing could not admit the session; retry shortly", "billing_unavailable")
		}
		return false
	}
	tk.abandon(c.Request.Context(), "connect-time affordability probe")
	return true
}

func (h *Handler) enter(org string) (func(), bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conf().maxPerOrg > 0 && h.perOrg[org] >= h.conf().maxPerOrg {
		return nil, false
	}
	h.perOrg[org]++
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.perOrg[org]--; h.perOrg[org] <= 0 {
			delete(h.perOrg, org)
		}
	}, true
}

type tokenBinding struct {
	UserID  uint            `json:"user_id"`
	Model   string          `json:"model"`
	Session json.RawMessage `json:"session,omitempty"`
}

func tokenKey(delegated string) string {
	sum := sha256.Sum256([]byte(delegated))
	return tokenKeyPrefix + hex.EncodeToString(sum[:])
}

func (h *Handler) consumeEphemeral(c *gin.Context, userID uint) (*tokenBinding, bool) {
	if c.GetHeader(EphemeralHeader) == "" {
		if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.DelegatedToken != "" {
			if _, found, err := h.store.GetDel(c.Request.Context(), tokenKey(ar.DelegatedToken)); err == nil && found {
				writeError(c, http.StatusUnauthorized, "a realtime client secret is accepted only as a tkrt_ token through the gateway", "invalid_api_key")
				return nil, false
			}
		}
		return nil, true
	}
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok || ar.DelegatedToken == "" {
		writeError(c, http.StatusUnauthorized, "ephemeral token is not valid", "invalid_api_key")
		return nil, false
	}
	raw, found, err := h.store.GetDel(c.Request.Context(), tokenKey(ar.DelegatedToken))
	if err != nil {
		writeError(c, http.StatusServiceUnavailable, "ephemeral tokens are unavailable; retry shortly", "service_unavailable")
		return nil, false
	}
	if !found {
		writeError(c, http.StatusUnauthorized, "Ephemeral token already used or expired. Create a new realtime client secret and retry.", "ephemeral_token_already_used")
		return nil, false
	}
	var b tokenBinding
	if err := json.Unmarshal([]byte(raw), &b); err != nil || b.UserID != userID {
		writeError(c, http.StatusUnauthorized, "ephemeral token is not valid", "invalid_api_key")
		return nil, false
	}
	return &b, true
}

func jwtExpiry(token string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, false
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(payload, &claims) != nil || claims.Exp == 0 {
		return time.Time{}, false
	}
	return time.Unix(claims.Exp, 0), true
}

func wsURL(base string, query url.Values, path string) (string, error) {
	u, err := url.Parse(strings.TrimRight(base, "/") + path)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}
	u.RawQuery = query.Encode()
	return u.String(), nil
}

type upstreamRefusal struct {
	Code    string
	Message string
}

func (e *upstreamRefusal) Error() string {
	return "realtime upstream refused: " + e.Code + ": " + e.Message
}

func (h *Handler) dial(ctx context.Context, provider *domainmodel.Provider, query url.Values) (*websocket.Conn, []byte, error) {
	conn, err := h.open(ctx, provider, query)
	if err != nil {
		return nil, nil, err
	}
	dctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	_, first, err := conn.Read(dctx)
	if err != nil {
		_ = conn.CloseNow()
		return nil, nil, err
	}
	ev, _ := eventType(first)
	if ev.Type == "error" {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(first, &e)
		_ = conn.CloseNow()
		return nil, nil, &upstreamRefusal{Code: e.Error.Code, Message: e.Error.Message}
	}
	return conn, first, nil
}

func (h *Handler) open(ctx context.Context, provider *domainmodel.Provider, query url.Values) (*websocket.Conn, error) {
	up, err := h.upstreams.ResolveRealtimeUpstream(ctx, provider)
	if err != nil {
		return nil, err
	}
	target, err := wsURL(up.BaseURL, query, "/realtime")
	if err != nil {
		return nil, err
	}
	dctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	conn, resp, err := websocket.Dial(dctx, target, &websocket.DialOptions{ //nolint:bodyclose // websocket.Dial owns the handshake response body
		HTTPHeader: up.Header, CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return nil, &upstreamRefusal{Code: "call_id_not_found", Message: "the upstream has no such session"}
		}
		return nil, err
	}
	conn.SetReadLimit(maxFrameBytes)
	return conn, nil
}

func (s *session) handshake(ctx context.Context) ([]byte, error) {
	if err := s.writeUpstream(ctx, s.initialUpdate()); err != nil {
		return nil, err
	}
	hctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	for {
		_, raw, err := s.upstream.Read(hctx)
		if err != nil {
			return nil, err
		}
		ev, _ := eventType(raw)
		switch ev.Type {
		case "session.updated":
			s.observeSession(ctx, raw)
			return raw, nil
		case "error":
			var e struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.Unmarshal(raw, &e)
			return nil, &upstreamRefusal{Code: e.Error.Code, Message: e.Error.Message}
		}
	}
}

func writeUpstreamRefusal(c *gin.Context, err error) {
	var refusal *upstreamRefusal
	if errors.As(err, &refusal) {
		status := http.StatusBadGateway
		switch refusal.Code {
		case "invalid_model", "model_not_found", "invalid_request_error", "invalid_value":
			status = http.StatusBadRequest
		case "insufficient_quota", "rate_limit_exceeded":
			status = http.StatusTooManyRequests
		}
		writeError(c, status, "the realtime provider refused the session: "+refusal.Message, refusal.Code)
		return
	}
	log.Warn().Err(err).Msg("[realtime] upstream session could not be opened")
	writeError(c, http.StatusBadGateway, "the realtime provider could not be reached", "upstream_error")
}

// ErrorResponse is the OpenAI error envelope this handler writes for its own
// errors. Upstream errors inside a session are relayed as upstream sent them.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody is the OpenAI error object.
type ErrorBody struct {
	Message string  `json:"message"`
	Type    string  `json:"type"`
	Code    *string `json:"code"`
	Param   *string `json:"param"`
}

func writeError(c *gin.Context, status int, message, code string) {
	typ := "invalid_request_error"
	switch {
	case status == http.StatusUnauthorized:
		typ = "authentication_error"
	case status == http.StatusForbidden:
		typ = "permission_error"
	case status == http.StatusNotFound:
		typ = "not_found_error"
	case status == http.StatusTooManyRequests:
		typ = "rate_limit_error"
	case status >= 500:
		typ = "server_error"
	}
	var codePtr *string
	if code != "" {
		codePtr = &code
	}
	c.JSON(status, ErrorResponse{Error: ErrorBody{Message: message, Type: typ, Code: codePtr}})
}

func noteUnknown(c *gin.Context, status int, model string) {
	if status == http.StatusNotFound {
		unknownmodel.Note(c, model)
	}
}
