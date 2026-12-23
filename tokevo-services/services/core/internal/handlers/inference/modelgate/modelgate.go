package modelgate

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/routing/orgcredential"
	modelhandler "tokevo/core/internal/handlers/catalog/models"
	"tokevo/core/internal/handlers/inference/messages"
	"tokevo/core/internal/handlers/inference/passthrough"
	"tokevo/core/internal/handlers/inference/systemone"
	"tokevo/core/internal/handlers/inference/trafficguard"
	"tokevo/core/internal/handlers/inference/unknownmodel"
	"tokevo/core/internal/handlers/inference/usagelimitguard"
	middlewares "tokevo/core/internal/middleware"
)

type Resolver interface {
	ModelResolvable(ctx context.Context, modelPublicID string, includeInactive bool) (bool, error)
}

type OrgKeys interface {
	OrgHasNoKeys(ctx context.Context, orgID uint) bool
}

type Dialect struct {
	Path        string
	Lookups     func(model string) []string
	UsesOrgKeys bool
	MayDiscover func(model string) bool
}

func DefaultDialects() []Dialect {
	return []Dialect{
		{Path: "/v1/chat/completions", UsesOrgKeys: true},
		{Path: "/v1/messages", Lookups: messages.ModelLookups, UsesOrgKeys: true, MayDiscover: messages.MayDiscoverModel},
		{Path: "/v1/responses", UsesOrgKeys: true},
		{Path: "/v1/systemone", Lookups: systemone.ModelLookups},
		{Path: "/v1/images/generations"},
		{Path: "/v1/images/edits"},
	}
}

type Gate struct {
	resolver Resolver
	keys     OrgKeys
	dialects map[string]Dialect
	rejects  *rejectCache
	virtual  VirtualModels
}

type VirtualModels interface {
	Lookup(ctx context.Context, requested string) (*domainmodel.VirtualModel, bool)
}

func (g *Gate) WithVirtualModels(v VirtualModels) *Gate {
	if g == nil {
		return nil
	}
	g.virtual = v
	return g
}

func New(resolver Resolver, keys OrgKeys, dialects ...Dialect) *Gate {
	if resolver == nil {
		return nil
	}
	g := &Gate{resolver: resolver, keys: keys, dialects: make(map[string]Dialect, len(dialects)),
		rejects: newRejectCache(DefaultRejectTTL, nil)}
	for _, d := range dialects {
		g.dialects[d.Path] = d
	}
	return g
}

func (g *Gate) WithRejectTTL(ttl time.Duration) *Gate {
	if g == nil {
		return nil
	}
	g.rejects = newRejectCache(ttl, nil)
	return g
}

func NewGate(providerHandler *modelhandler.ProviderHandler, byok *orgcredential.Service, virtualModels *domainmodel.VirtualModelService) *Gate {
	if providerHandler == nil {
		return nil
	}
	var keys OrgKeys
	if byok != nil {
		keys = byok
	}
	g := New(providerHandler, keys, DefaultDialects()...)
	if virtualModels != nil {
		g = g.WithVirtualModels(virtualModels)
	}
	return g
}

func (g *Gate) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if g == nil || c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		d, ok := g.dialects[c.FullPath()]
		if !ok {
			c.Next()
			return
		}
		start := time.Now()
		if model, replayed := g.replay(c, d); replayed {
			middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionModelGate, inferencemetrics.OutcomeRejected, start)
			unknownmodel.NoteReplayed(c, model)
			c.Abort()
			return
		}
		version := domainmodel.CatalogVersion()
		model := g.check(c, d)
		outcome := inferencemetrics.OutcomeOK
		if trafficguard.ExemptedAsUnknownModel(c) {
			outcome = inferencemetrics.OutcomeRejected
		}
		middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionModelGate, outcome, start)
		if outcome == inferencemetrics.OutcomeRejected && g.rejects != nil {
			g.nextAndRecord(c, d, model, version)
			return
		}
		c.Next()
	}
}

func (g *Gate) replay(c *gin.Context, d Dialect) (string, bool) {
	if g.rejects == nil {
		return "", false
	}
	if _, ok := contract.AuthorizedRequestFromContext(c); !ok {
		return "", false
	}
	orgID := usagelimitguard.PrincipalOrgID(c)
	if orgID == nil || !g.rejects.hasScope(d.Path, *orgID) {
		return "", false
	}
	middlewares.CaptureRawBody(c)
	raw, ok := middlewares.RawBody(c)
	if !ok {
		return "", false
	}
	peeked, ok := peekModel(raw)
	if !ok {
		return "", false
	}
	model := strings.TrimSpace(peeked)
	entry, ok := g.rejects.get(d.Path, *orgID, model)
	if !ok {
		return "", false
	}
	ctx := c.Request.Context()
	lookups := []string{model}
	if d.Lookups != nil {
		lookups = d.Lookups(model)
	}
	for _, lookup := range lookups {
		found, err := g.resolver.ModelResolvable(ctx, lookup, false)
		if err != nil {
			return "", false
		}
		if found {
			g.rejects.drop(d.Path, *orgID, model)
			return "", false
		}
	}
	if d.UsesOrgKeys && g.keys != nil && !g.keys.OrgHasNoKeys(ctx, *orgID) {
		g.rejects.drop(d.Path, *orgID, model)
		return "", false
	}
	trafficguard.ExemptUnknownModel(c)
	if entry.contentType != "" {
		c.Writer.Header().Set("Content-Type", entry.contentType)
	}
	c.Writer.WriteHeader(entry.status)
	_, _ = c.Writer.Write(entry.body)
	return model, true
}

func (g *Gate) nextAndRecord(c *gin.Context, d Dialect, model string, version uint64) {
	orgID := usagelimitguard.PrincipalOrgID(c)
	if orgID == nil || model == "" {
		c.Next()
		return
	}
	original := c.Writer
	before := original.Header().Clone()
	recorder := &recordingWriter{ResponseWriter: original}
	c.Writer = recorder
	defer func() { c.Writer = original }()
	c.Next()

	if recorder.Status() != http.StatusNotFound || !recorder.Written() || recorder.overflow || !unknownmodel.Noted(c) {
		return
	}
	contentType, ok := recordableContentType(before, original.Header())
	if !ok {
		return
	}
	g.rejects.put(d.Path, *orgID, model, &rejectEntry{
		status:      http.StatusNotFound,
		contentType: contentType,
		body:        bytes.Clone(recorder.body.Bytes()),
		version:     version,
	})
}

func (g *Gate) check(c *gin.Context, d Dialect) string {
	if _, ok := contract.AuthorizedRequestFromContext(c); !ok {
		return ""
	}
	middlewares.CaptureRawBody(c)
	raw, ok := middlewares.RawBody(c)
	if !ok || !passthrough.IsJSONObjectRequest(c, raw) {
		return ""
	}
	model := strings.TrimSpace(passthrough.ModelOfRequest(c, raw))
	if model == "" || modelrouter.IsVirtualModel(model) {
		return ""
	}
	if g.virtual != nil {
		if _, ok := g.virtual.Lookup(c.Request.Context(), model); ok {
			return ""
		}
	}
	if d.MayDiscover != nil && d.MayDiscover(model) {
		return ""
	}

	ctx := domainmodel.WithResolutionMemo(c.Request.Context())
	c.Request = c.Request.WithContext(ctx)

	lookups := []string{model}
	if d.Lookups != nil {
		lookups = d.Lookups(model)
	}
	for _, lookup := range lookups {
		found, err := g.resolver.ModelResolvable(ctx, lookup, false)
		if err != nil || found {
			return ""
		}
	}
	if d.UsesOrgKeys && g.keys != nil {
		orgID := usagelimitguard.PrincipalOrgID(c)
		if orgID == nil || !g.keys.OrgHasNoKeys(ctx, *orgID) {
			return ""
		}
	}
	trafficguard.ExemptUnknownModel(c)
	return model
}
