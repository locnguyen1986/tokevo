package capturehook

import (
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/contract/capturecap"
	"tokevo/core/internal/domain/content/capture"
	"tokevo/core/internal/handlers/inference/usagemeta"
)

const serviceKey = "tokevo.capture.service"

func Middleware(svc *capture.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc.Available() {
			c.Set(serviceKey, svc)
		}
		c.Next()
	}
}

func serviceFrom(c *gin.Context) *capture.Service {
	if c == nil {
		return nil
	}
	v, ok := c.Get(serviceKey)
	if !ok {
		return nil
	}
	svc, _ := v.(*capture.Service)
	return svc
}

type Pending struct {
	svc          *capture.Service
	decision     capture.Decision
	captureBytes int
	reserved     int64
	omitted      bool
	started      time.Time
	handed       atomic.Bool
}

func OrgOf(c *gin.Context, admitted *uint) uint {
	if admitted != nil && *admitted > 0 {
		return *admitted
	}
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.Principal.OrgID > 0 {
		return uint(ar.Principal.OrgID)
	}
	return 0
}

func Begin(c *gin.Context, orgID uint, models ...string) *Pending {
	svc := serviceFrom(c)
	if svc == nil || orgID == 0 {
		return nil
	}
	agentCap := agentCaptureCap(c)
	if agentCap == capturecap.Off {
		return nil
	}
	tags, _ := usagemeta.TagsFromHeaders(c.Request.Header)
	d := svc.Decide(c.Request.Context(), orgID, c.GetHeader(capture.MemberChoiceHeader), len(tags) > 0)
	d = capture.ApplyAgentCap(d, agentCap)
	if d.Capture && d.Settings.Rules.Active() {
		d = capture.ApplyRules(d, callOf(c, tags, d.Settings.DefaultTags, models))
	}
	if !d.Capture {
		return nil
	}
	p := &Pending{svc: svc, decision: d, started: time.Now()}
	if d.Mode == capture.ModeFull {
		n, ok := svc.ReserveResponse()
		p.captureBytes = n
		p.omitted = !ok
		if ok {
			p.reserved = int64(n)
		}
	}
	return p
}

func callOf(c *gin.Context, tags, defaults, models []string) capture.Call {
	meta := usagemeta.Collect(c)
	call := capture.Call{Models: models, Tags: usagemeta.MergeTags(tags, defaults), Session: deref(meta.ClientSessionID)}
	if call.Session == "" {
		call.Session = deref(meta.LaunchID)
	}
	if call.Session == "" {
		call.Session = uuid.NewString()
	}
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok {
		call.APIKeyID, call.TeamID = ar.Principal.APIKeyID, ar.Principal.TeamID
		if ar.Principal.ID > 0 {
			call.UserID = itoa(ar.Principal.ID)
		}
	}
	return call
}

func agentCaptureCap(c *gin.Context) capturecap.Cap {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok || ar.Principal.ServiceAccountID == "" {
		return capturecap.Inherit
	}
	return capturecap.FromClaim(ar.Principal.CaptureCap)
}

func (p *Pending) CaptureBytes() int {
	if p == nil {
		return 0
	}
	return p.captureBytes
}

func (p *Pending) Release() {
	if p == nil || !p.handed.CompareAndSwap(false, true) {
		return
	}
	p.svc.ReleaseResponse(p.reserved)
}

type Forward struct {
	Route              string
	Raw                []byte
	ForwardedModel     string
	IncludeUsageForced bool
	Status             int
	Usage              *Usage
	ExecutionID        *uuid.UUID
	Stream             bool
	ModelRequested     string
	Provider           string
	CredentialSource   string
}

type Usage struct {
	Found              bool
	UpstreamStatus     int
	ErrorClass         string
	FinishReason       string
	ErrorBody          string
	Model              string
	PromptTokens       int
	CompletionTokens   int
	CacheReadTokens    int
	CacheWriteTokens   int
	CacheWrite1hTokens int
	DurationMs         int
	FirstByteMs        int
	ResponseHeader     http.Header
	BodyHead           []byte
}

var requestHeaders = []string{"User-Agent", "X-Client-Name", "Anthropic-Version", "Anthropic-Beta", "Openai-Beta", "Content-Type", "Accept"}

var responseHeaders = []string{"Content-Type", "Request-Id", "X-Request-Id", "Openai-Processing-Ms", "X-Tokevo-Execution-Id", "X-Tokevo-Credential-Source"}

func (p *Pending) Finish(c *gin.Context, f Forward) {
	if p == nil || !p.handed.CompareAndSwap(false, true) {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			p.svc.ReleaseResponse(p.reserved)
			log.Error().Interface("panic", r).Msg("[capture] hook panicked; the forward is unaffected")
		}
	}()
	ev := p.event(c, f)
	ev.ReservedBytes = p.reserved
	p.svc.Enqueue(ev)
}

func (p *Pending) event(c *gin.Context, f Forward) capture.Event {
	meta := usagemeta.Collect(c)
	orgID := uint(0)
	ev := capture.Event{Decision: p.decision, Route: f.Route, Stream: f.Stream, Request: f.Raw,
		ForwardedModel: f.ForwardedModel, IncludeUsageForced: f.IncludeUsageForced, Status: f.Status,
		ModelRequested: f.ModelRequested, Provider: f.Provider, CredentialSource: f.CredentialSource,
		StartedAt: p.started, EndedAt: time.Now(), ResponseOmitted: p.omitted}
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok {
		if ar.Principal.ID > 0 {
			ev.UserID = itoa(ar.Principal.ID)
		}
		if ar.Principal.TeamID > 0 {
			t := ar.Principal.TeamID
			ev.TeamID = &t
		}
		ev.APIKeyID = ar.Principal.APIKeyID
		ev.TraceID = ar.TraceID
		orgID = uint(ar.Principal.OrgID) //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
	}
	ev.OrganizationID = p.decision.Settings.OrganizationID
	if ev.OrganizationID == 0 {
		ev.OrganizationID = orgID
	}
	ev.ClientName, ev.UserAgent = deref(meta.ClientName), deref(meta.UserAgent)
	ev.LaunchID, ev.ClientSessionID = deref(meta.LaunchID), deref(meta.ClientSessionID)
	ev.RunID, ev.WorkloadClass, ev.RequestID = deref(meta.RunID), deref(meta.WorkloadClass), deref(meta.RequestID)
	ev.Tags = usagemeta.MergeTags(meta.Tags, p.decision.Settings.DefaultTags)
	ev.TagsRejected = meta.TagsRejected
	if f.ExecutionID != nil {
		ev.ExecutionID = f.ExecutionID.String()
	} else {
		ev.ExecutionID = uuid.NewString()
	}
	if p.decision.Mode == capture.ModeFull {
		ev.RequestHeaders = pick(c.Request.Header.Get, requestHeaders)
	}
	if u := f.Usage; u != nil {
		ev.UpstreamStatus = u.UpstreamStatus
		ev.ErrorClass, ev.FinishReason = u.ErrorClass, u.FinishReason
		ev.ErrorBody = u.ErrorBody
		ev.ModelEchoed = u.Model
		ev.PromptTokens, ev.CompletionTokens = u.PromptTokens, u.CompletionTokens
		ev.CacheReadTokens, ev.CacheCreationTokens, ev.CacheCreation1h = u.CacheReadTokens, u.CacheWriteTokens, u.CacheWrite1hTokens
		ev.UsageReported = u.Found
		ev.DurationMS, ev.TTFTMS = u.DurationMs, u.FirstByteMs
		if u.ResponseHeader != nil {
			ev.ResponseHeaders = pick(u.ResponseHeader.Get, responseHeaders)
			ev.ResponseSSE = strings.Contains(strings.ToLower(u.ResponseHeader.Get("Content-Type")), "text/event-stream")
		}
		if p.decision.Mode == capture.ModeFull {
			ev.Response = u.BodyHead
			ev.ResponseTruncated = p.captureBytes > 0 && len(u.BodyHead) >= p.captureBytes
		}
	}
	if ev.Status == 0 && ev.ErrorClass == "" {
		ev.ErrorClass = "transport_error"
	}
	return ev
}

func Image(c *gin.Context, orgID uint, route string, request, response []byte, status int, model, provider string, executionID *uuid.UUID) {
	p := Begin(c, orgID, model)
	if p == nil {
		return
	}
	u := &Usage{UpstreamStatus: status, Found: true}
	if p.decision.Mode == capture.ModeFull {
		max := p.captureBytes
		if len(response) > max && max > 0 {
			response = response[:max]
		}
		u.BodyHead = response
	}
	p.Finish(c, Forward{Route: route, Raw: request, Status: status, Usage: u, ExecutionID: executionID,
		ModelRequested: model, Provider: provider})
}

func pick(get func(string) string, names []string) map[string]string {
	out := map[string]string{}
	for _, n := range names {
		if v := get(n); v != "" {
			out[strings.ToLower(n)] = v
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
