package clienttelemetry

import (
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"

	common "go.opentelemetry.io/proto/otlp/common/v1"
)

type rule struct {
	Kind       Kind
	TypeAttr   string
	TokenAttrs map[string]string
	TokenWhen  [2]string
	ErrorAttr  string
	Scale      float64
}

type Adapter struct {
	Client                 string
	Prefixes               []string
	Names                  map[string]rule
	Short                  map[string]string
	SessionKeys            []string
	TokenTypes             map[string]string
	PromptAttrs            []string
	InputIncludesCacheRead bool
	IgnoreSpanOps          bool
}

var DefaultSessionKeys = []string{"session.id", "conversation.id", "gen_ai.conversation.id", "thread.id", "session_id", "conversation_id"}

var DefaultPromptAttrs = []string{"prompt", "gen_ai.input.messages", "gen_ai.prompt"}

const LaunchSessionPrefix = "launch:"

var launchAttrs = []string{"tokevo.launch.id", "tokevo.launch_id"}

var (
	requestRefAttrs = []string{"request_id", "request.id", "api_request.request_id", "gen_ai.response.id", "response.id", "response_id", "http.response.header.request-id", "x-request-id"}
	promptIDAttrs   = []string{"prompt.id", "prompt_id", "turn.id", "codex.turn.id", "gen_ai.turn.id"}
)

var genericTokenTypes = map[string]string{
	"input": TypeInput, "prompt": TypeInput, "input_tokens": TypeInput,
	"output": TypeOutput, "completion": TypeOutput, "output_tokens": TypeOutput,
	"cacheRead": TypeCacheRead, "cache_read": TypeCacheRead, "cached_input": TypeCacheRead, "cached": TypeCacheRead, "input_cache_read": TypeCacheRead,
	"cacheCreation": TypeCacheCreation, "cache_creation": TypeCacheCreation, "cache_write": TypeCacheCreation, "input_cache_creation": TypeCacheCreation,
	"reasoning": TypeReasoning, "total": TypeTotal,
	"added": TypeAdded, "removed": TypeRemoved,
}

var (
	registry = map[string]*Adapter{}
	generic  = &Adapter{Client: "unknown", Names: map[string]rule{}, Short: map[string]string{}, TokenTypes: map[string]string{}}
)

func Register(a *Adapter) {
	registry[a.Client] = a
	for _, p := range a.Prefixes {
		if !hasString(generic.Prefixes, p) {
			generic.Prefixes = append(generic.Prefixes, p)
		}
	}
	for name, r := range a.Names {
		if _, seen := generic.Names[name]; !seen {
			generic.Names[name] = r
		}
	}
	for short, full := range a.Short {
		if _, seen := generic.Short[short]; !seen {
			generic.Short[short] = full
		}
	}
	for raw, canonical := range a.TokenTypes {
		if _, seen := generic.TokenTypes[raw]; !seen {
			generic.TokenTypes[raw] = canonical
		}
	}
}

func AdapterFor(client string) *Adapter {
	if a := registry[client]; a != nil {
		return a
	}
	return generic
}

func Registered() []*Adapter {
	out := make([]*Adapter, 0, len(registry))
	for _, a := range registry {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Client < out[j].Client })
	return out
}

func (a *Adapter) lookup(name string) (rule, bool) {
	if r, ok := a.Names[name]; ok {
		return r, true
	}
	if r, ok := generic.Names[name]; ok {
		return r, true
	}
	return rule{}, false
}

func (a *Adapter) known(name string) bool {
	if label(name, 96) == "" {
		return false
	}
	for _, p := range a.Prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	for _, p := range generic.Prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func (a *Adapter) Classify(candidates ...string) (string, Kind) {
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if r, ok := a.lookup(c); ok {
			return c, r.Kind
		}
		if full, ok := a.Short[c]; ok {
			if r, ok := a.lookup(full); ok {
				return full, r.Kind
			}
			return full, KindUnknown
		}
		if full, ok := generic.Short[c]; ok {
			if r, ok := generic.lookup(full); ok {
				return full, r.Kind
			}
			return full, KindUnknown
		}
		if a.known(c) {
			return c, KindUnknown
		}
	}
	return "other", KindUnknown
}

func SpanKind(operation string) Kind {
	switch operation {
	case "chat", "generate_content", "text_completion", "embeddings":
		return KindAPIRequest
	case "execute_tool":
		return KindToolResult
	case "invoke_agent", "invoke_workflow", "plan":
		return KindTurn
	}
	return KindSpan
}

func (a *Adapter) Rule(name string) (rule, bool) {
	return a.lookup(name)
}

func (a *Adapter) Tokens(r rule, attrs []*common.KeyValue) map[string]int64 {
	if len(r.TokenAttrs) == 0 || attribute(attrs, r.TokenWhen[0]) != r.TokenWhen[1] {
		return nil
	}
	var out map[string]int64
	for key, class := range r.TokenAttrs {
		n, ok := intAttribute(attrs, key)
		if !ok || n <= 0 {
			continue
		}
		if out == nil {
			out = map[string]int64{}
		}
		out[class] += n
	}
	if a.InputIncludesCacheRead && out != nil {
		if input, ok := out[TypeInput]; ok {
			out[TypeInput] = max(input-out[TypeCacheRead], 0)
		}
	}
	return out
}

func (a *Adapter) TypeOf(r rule, attrs []*common.KeyValue) string {
	if r.TypeAttr == "" {
		return ""
	}
	raw := label(attribute(attrs, r.TypeAttr), 32)
	if raw == "" {
		return ""
	}
	if c, ok := a.TokenTypes[raw]; ok {
		return c
	}
	if c, ok := genericTokenTypes[raw]; ok {
		return c
	}
	return raw
}

func (a *Adapter) SessionID(attrs, resource []*common.KeyValue, launchID string) string {
	keys := a.SessionKeys
	if keys == nil {
		keys = DefaultSessionKeys
	}
	for _, set := range [][]*common.KeyValue{attrs, resource} {
		for _, k := range keys {
			if id := label(attribute(set, k), MaxSessionIDLength); id != "" {
				return id
			}
		}
	}
	if launchID != "" {
		if id := label(LaunchSessionPrefix+launchID, MaxSessionIDLength); id != "" {
			return id
		}
	}
	return label(attribute(resource, "service.instance.id"), MaxSessionIDLength)
}

func (a *Adapter) PromptText(attrs []*common.KeyValue) string {
	keys := a.PromptAttrs
	if keys == nil {
		keys = DefaultPromptAttrs
	}
	for _, k := range keys {
		raw := strings.TrimSpace(attribute(attrs, k))
		if raw == "" || redactionPlaceholder(raw) {
			continue
		}
		if k == "gen_ai.input.messages" {
			raw = lastUserMessage(raw)
			if raw == "" {
				continue
			}
		}
		return boundPrompt(raw)
	}
	return ""
}

func redactionPlaceholder(raw string) bool {
	switch strings.ToUpper(raw) {
	case "[REDACTED]", "<REDACTED>", "REDACTED":
		return true
	}
	return false
}

func boundPrompt(raw string) string {
	if len(raw) > MaxPromptLength {
		cut := MaxPromptLength
		for cut > 0 && !utf8.RuneStart(raw[cut]) {
			cut--
		}
		raw = raw[:cut]
	}
	return raw
}

func lastUserMessage(raw string) string {
	var messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
		Parts   []struct {
			Type    string `json:"type"`
			Content string `json:"content"`
			Text    string `json:"text"`
		} `json:"parts"`
	}
	if json.Unmarshal([]byte(raw), &messages) != nil {
		return ""
	}
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role != "user" {
			continue
		}
		var texts []string
		for _, p := range m.Parts {
			if p.Type == "" || p.Type == "text" {
				if t := strings.TrimSpace(firstNonEmpty(p.Content, p.Text)); t != "" {
					texts = append(texts, t)
				}
			}
		}
		if len(texts) == 0 && len(m.Content) > 0 {
			var s string
			if json.Unmarshal(m.Content, &s) == nil && strings.TrimSpace(s) != "" {
				texts = append(texts, strings.TrimSpace(s))
			}
		}
		if len(texts) > 0 {
			return strings.Join(texts, "\n")
		}
	}
	return ""
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func launchIDOf(declared string, attrs, resource []*common.KeyValue) string {
	if id := label(declared, MaxLaunchIDLength); id != "" {
		return id
	}
	for _, set := range [][]*common.KeyValue{attrs, resource} {
		for _, k := range launchAttrs {
			if id := label(attribute(set, k), MaxLaunchIDLength); id != "" {
				return id
			}
		}
	}
	return ""
}

func firstLabel(attrs []*common.KeyValue, keys []string, limit int) string {
	for _, k := range keys {
		if v := label(attribute(attrs, k), limit); v != "" {
			return v
		}
	}
	return ""
}

func hasString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func namespaced(prefix string, short map[string]rule) (map[string]rule, map[string]string) {
	names := make(map[string]rule, len(short))
	shorts := make(map[string]string, len(short))
	for s, r := range short {
		names[prefix+s] = r
		shorts[s] = prefix + s
	}
	return names, shorts
}

func merge(tables ...map[string]rule) map[string]rule {
	out := map[string]rule{}
	for _, t := range tables {
		for k, v := range t {
			if _, seen := out[k]; !seen {
				out[k] = v
			}
		}
	}
	return out
}

func CanonicalType(raw string) string {
	if c, ok := generic.TokenTypes[raw]; ok {
		return c
	}
	if c, ok := genericTokenTypes[raw]; ok {
		return c
	}
	return raw
}

func KindOf(client, name string) Kind {
	_, kind := AdapterFor(client).Classify(name)
	return kind
}
