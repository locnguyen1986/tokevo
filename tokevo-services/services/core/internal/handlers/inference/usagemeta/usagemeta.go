package usagemeta

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"tokevo/core/internal/domain/catalog/routingcost"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/usage/usagetracking"
	middlewares "tokevo/core/internal/middleware"
)

type Meta struct {
	RunID *string

	RoutingDecision *string

	WorkloadClass   *string
	UserAgent       *string
	ClientName      *string
	RequestID       *string
	APIKeyID        *string
	AgentType       *string
	AgentID         *string
	AgentRevision   *int
	LaunchID        *string
	ClientSessionID *string
	Tags            []string
	TagsRejected    int
}

func Collect(c *gin.Context) Meta {
	m := Meta{RoutingDecision: routingcost.JSON(c.Request.Context()), APIKeyID: middlewares.APIKeyIDFromContext(c)}
	if id, ok := c.Get("validated_workload_run_id"); ok {
		if v, ok := id.(string); ok {
			m.RunID = &v
		}
	}
	if agent := middlewares.AgentAttributionFromContext(c); agent != nil && agent.ID != "" && agent.Type != "" && agent.Revision > 0 && agent.Revision <= math.MaxInt32 {
		id, typ, rev := agent.ID, agent.Type, int(agent.Revision)
		m.AgentID = &id
		m.AgentType = &typ
		m.AgentRevision = &rev
	}
	ua := c.GetHeader("User-Agent")
	if ua != "" {
		m.UserAgent = &ua
	}
	m.ClientName = clientNameOf(c)
	if wc, ok := NormalizeWorkloadClass(c.GetHeader(WorkloadClassHeader)); ok {
		m.WorkloadClass = &wc
	}
	if rid := middlewares.RequestIDFromContext(c); rid != "" {
		m.RequestID = &rid
	}
	if id, ok := Label(c.GetHeader(LaunchHeader), MaxLaunchIDLength); ok {
		m.LaunchID = &id
	}
	if id := clientSessionOf(c); id != "" {
		m.ClientSessionID = &id
	} else if _, derived := ConversationFor(c); derived != "" {
		m.ClientSessionID = &derived
	}
	m.Tags, m.TagsRejected = TagsFromHeaders(c.Request.Header)
	return m
}

func (m Meta) Apply(e *usagetracking.UsageEvent) {
	if e == nil {
		return
	}
	e.RunID = m.RunID
	e.RoutingDecision = m.RoutingDecision
	e.UserAgent = m.UserAgent
	e.ClientName = m.ClientName
	e.WorkloadClass = m.WorkloadClass
	e.APIKeyID = m.APIKeyID
	e.AgentType = m.AgentType
	e.AgentID = m.AgentID
	e.AgentRevision = m.AgentRevision
	e.LaunchID = m.LaunchID
	e.ClientSessionID = m.ClientSessionID
	e.Tags = m.Tags
	if e.RequestID == nil {
		e.RequestID = m.RequestID
	}
}

const WorkloadClassHeader = "X-Tokevo-Workload-Class"

const maxWorkloadClassLen = 64

var workloadClassShape = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,63}$`)

func NormalizeWorkloadClass(raw string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" || len(v) > maxWorkloadClassLen || !workloadClassShape.MatchString(v) {
		return "", false
	}
	return v, true
}

const (
	TagHeader      = "X-Tokevo-Tag"
	TagHeaderAlias = "Tokevo-Tag"
	MaxTags        = 16
	maxTagLen      = 64
)

var tagShape = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/@-]{0,63}$`)

func NormalizeTag(raw string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" || len(v) > maxTagLen || !tagShape.MatchString(v) {
		return "", false
	}
	return v, true
}

func NormalizeTags(values []string) (tags []string, rejected int) {
	seen := map[string]bool{}
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if strings.TrimSpace(part) == "" {
				continue
			}
			tag, ok := NormalizeTag(part)
			if !ok {
				rejected++
				continue
			}
			if !seen[tag] {
				seen[tag] = true
				tags = append(tags, tag)
			}
		}
	}
	sort.Strings(tags)
	if len(tags) > MaxTags {
		rejected += len(tags) - MaxTags
		tags = tags[:MaxTags]
	}
	return tags, rejected
}

func MergeTags(sets ...[]string) []string {
	var tags []string
	seen := map[string]bool{}
	for _, set := range sets {
		for _, value := range set {
			for _, part := range strings.Split(value, ",") {
				if len(tags) == MaxTags {
					sort.Strings(tags)
					return tags
				}
				tag, ok := NormalizeTag(part)
				if !ok || seen[tag] {
					continue
				}
				seen[tag] = true
				tags = append(tags, tag)
			}
		}
	}
	sort.Strings(tags)
	return tags
}

func TagsFromHeaders(h http.Header) ([]string, int) {
	if h == nil {
		return nil, 0
	}
	values := append(append([]string{}, h.Values(TagHeader)...), h.Values(TagHeaderAlias)...)
	if len(values) == 0 {
		return nil, 0
	}
	return NormalizeTags(values)
}

const LaunchHeader = "X-Tokevo-Launch-Id"

const ClientSessionKey = "tokevo.client_session_id"

const (
	MaxLaunchIDLength        = 64
	MaxClientSessionIDLength = 64
	maxUpstreamRequestIDLen  = 128
)

var labelShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+\[\]-]*$`)

func Label(raw string, limit int) (string, bool) {
	v := strings.TrimSpace(raw)
	if v == "" || len(v) > limit || !labelShape.MatchString(v) {
		return "", false
	}
	return v, true
}

func UpstreamRequestID(upstream map[string][]string, gatewayRequestID string) *string {
	for _, name := range []string{"Request-Id", "X-Request-Id"} {
		for _, v := range upstream[name] {
			if id, ok := Label(v, maxUpstreamRequestIDLen); ok {
				return &id
			}
		}
	}
	if id, ok := Label(gatewayRequestID, maxUpstreamRequestIDLen); ok {
		return &id
	}
	return nil
}

var clientSessionHeaders = []string{
	"X-Tokevo-Session-Id", "X-Session-Id", "Session-Id", "Session_id",
	"X-Conversation-Id", "Conversation-Id", "Conversation_id",
	"X-Thread-Id", "Thread-Id", "Thread_id",
}

const ClaudeCodeSessionHeader = "X-Claude-Code-Session-Id"

func ClientSession(c *gin.Context) string { return clientSessionOf(c) }

func clientSessionOf(c *gin.Context) string {
	bodyParsed := false
	if v, ok := c.Get(ClientSessionKey); ok {
		if s, ok := v.(string); ok {
			bodyParsed = true
			if id, ok := Label(s, MaxClientSessionIDLength); ok {
				return id
			}
		}
	}
	for _, name := range clientSessionHeaders {
		if id, ok := Label(c.GetHeader(name), MaxClientSessionIDLength); ok {
			return id
		}
	}
	if !bodyParsed {
		if raw, ok := middlewares.RawBody(c); ok {
			if id := ClientSessionFromBody(raw); id != "" {
				return id
			}
		}
	}
	if id, ok := Label(c.GetHeader(ClaudeCodeSessionHeader), MaxClientSessionIDLength); ok {
		return id
	}
	return ""
}

const bodySessionMemoKey = "tokevo.client_session_id.body_memo"

const shapeSessionKey = "tokevo.client_session_id.from_shape"

func RememberBodySession(c *gin.Context, s string) {
	if c != nil {
		c.Set(shapeSessionKey, s)
	}
}

func BodySession(c *gin.Context, raw []byte) string {
	if c != nil {
		for _, key := range []string{shapeSessionKey, bodySessionMemoKey, ClientSessionKey} {
			if v, ok := c.Get(key); ok {
				if s, ok := v.(string); ok {
					return s
				}
			}
		}
	}
	s := ClientSessionFromBody(raw)
	if c != nil {
		c.Set(bodySessionMemoKey, s)
	}
	return s
}

func HeaderSession(c *gin.Context) string {
	for _, name := range clientSessionHeaders {
		if id, ok := Label(c.GetHeader(name), MaxClientSessionIDLength); ok {
			return id
		}
	}
	if id, ok := Label(c.GetHeader(ClaudeCodeSessionHeader), MaxClientSessionIDLength); ok {
		return id
	}
	return ""
}

var claudeUserIDSession = regexp.MustCompile(`(?:^|_)session_([A-Za-z0-9][A-Za-z0-9._:@+-]{7,63})$`)

func ClientSessionFromBody(raw []byte) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	open, err := dec.Token()
	if err != nil {
		return ""
	}
	if d, ok := open.(json.Delim); !ok || d != '{' {
		return ""
	}
	var fromMetadata, cacheKey string
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			break
		}
		key, _ := keyTok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			break
		}
		switch {
		case strings.EqualFold(key, "prompt_cache_key"):
			var s string
			if json.Unmarshal(value, &s) == nil {
				if id, ok := Label(s, MaxClientSessionIDLength); ok {
					cacheKey = id
				}
			}
		case strings.EqualFold(key, "metadata"):
			fromMetadata = sessionFromMetadata(value)
		}
		if fromMetadata != "" && cacheKey != "" {
			break
		}
	}
	if fromMetadata != "" {
		return fromMetadata
	}
	return cacheKey
}

func SessionFromMetadata(raw json.RawMessage) string { return sessionFromMetadata(raw) }

func sessionFromMetadata(raw json.RawMessage) string {
	var meta map[string]json.RawMessage
	if json.Unmarshal(raw, &meta) != nil {
		return ""
	}
	for _, key := range []string{"session_id", "conversation_id", "thread_id"} {
		var s string
		if v, ok := meta[key]; ok && json.Unmarshal(v, &s) == nil {
			if id, ok := Label(s, MaxClientSessionIDLength); ok {
				return id
			}
		}
	}
	var userID string
	if v, ok := meta["user_id"]; ok && json.Unmarshal(v, &userID) == nil && userID != "" {
		var inner struct {
			SessionID string `json:"session_id"`
		}
		if strings.HasPrefix(strings.TrimSpace(userID), "{") && json.Unmarshal([]byte(userID), &inner) == nil {
			if id, ok := Label(inner.SessionID, MaxClientSessionIDLength); ok {
				return id
			}
		}
		if m := claudeUserIDSession.FindStringSubmatch(userID); m != nil {
			if id, ok := Label(m[1], MaxClientSessionIDLength); ok {
				return id
			}
		}
	}
	return ""
}
