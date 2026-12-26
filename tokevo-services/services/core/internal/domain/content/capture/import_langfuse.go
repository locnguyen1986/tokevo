package capture

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	langfuseGeneration = "GENERATION"
	langfuseRoute      = "import/langfuse"
	dialectUnknown     = "unknown"
	maxLabelBytes      = 200
	maxImportTags      = 16
)

type LangfuseObservation struct {
	ID                  string
	TraceID             string
	ProjectID           string
	Type                string
	Name                string
	TraceName           string
	Level               string
	StatusMessage       string
	Environment         string
	UserID              string
	SessionID           string
	Model               string
	ModelParameters     json.RawMessage
	Tags                []string
	Input               json.RawMessage
	Output              json.RawMessage
	Usage               map[string]json.Number
	TotalCost           json.Number
	StartTime           time.Time
	EndTime             time.Time
	CompletionStartTime time.Time
}

type ImportedFrom struct {
	Source          string         `json:"source"`
	ProjectID       string         `json:"project_id,omitempty"`
	TraceID         string         `json:"trace_id,omitempty"`
	ObservationID   string         `json:"observation_id"`
	Name            string         `json:"name,omitempty"`
	TraceName       string         `json:"trace_name,omitempty"`
	UserLabel       string         `json:"user_label,omitempty"`
	SessionLabel    string         `json:"session_label,omitempty"`
	Environment     string         `json:"environment,omitempty"`
	ReportedCostUSD string         `json:"reported_cost_usd,omitempty"`
	ReportedUsage   map[string]int `json:"reported_usage,omitempty"`
}

func (o LangfuseObservation) recordedAt() time.Time {
	if o.EndTime.After(o.StartTime) {
		return o.EndTime.UTC()
	}
	return o.StartTime.UTC()
}

var (
	importTagShape   = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/@-]{0,63}$`)
	sessionNameShape = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,100}$`)
)

func langfuseEvent(orgID uint, executionID string, o LangfuseObservation, d Decision) Event {
	label := func(s string) string {
		s = clip(cleanText(s), maxLabelBytes)
		if d.Settings.Redact {
			s, _ = RedactString(s)
		}
		return s
	}
	started, ended := o.StartTime.UTC(), o.recordedAt()
	ev := Event{ExecutionID: executionID, OrganizationID: orgID, Decision: d, ClientName: SourceLangfuse,
		ClientSessionID: langfuseSession(o, d.Settings.Redact), TraceID: label(o.TraceID), Route: langfuseRoute, Dialect: dialectUnknown,
		ModelRequested: label(o.Model), Status: 200, StartedAt: started, EndedAt: ended,
		DurationMS: millis(ended.Sub(started)), UsageReported: len(o.Usage) > 0}
	if o.CompletionStartTime.After(started) {
		ev.TTFTMS = millis(o.CompletionStartTime.Sub(started))
	}
	if o.Level == "ERROR" {
		ev.Status, ev.ErrorClass, ev.ErrorBody = 0, "reported_error", cleanText(o.StatusMessage)
	}
	ev.Tags, ev.TagsRejected = importTags(o.Tags, d.Settings.Redact)
	usage := map[string]int{}
	for k, n := range o.Usage {
		if v, ok := count(n); ok && len(usage) < 50 {
			usage[label(k)] = v
		}
	}
	first := func(keys ...string) int {
		for _, k := range keys {
			if v, ok := count(o.Usage[k]); ok {
				return v
			}
		}
		return 0
	}
	ev.PromptTokens = first("input", "prompt_tokens", "input_tokens")
	ev.CompletionTokens = first("output", "completion_tokens", "output_tokens")
	ev.CacheReadTokens = first("cache_read_input_tokens", "input_cached_tokens", "input_cache_read")
	ev.CacheCreationTokens = first("cache_creation_input_tokens", "input_cache_creation")
	ev.Imported = &ImportedFrom{Source: SourceLangfuse, ProjectID: label(o.ProjectID), TraceID: ev.TraceID, ObservationID: label(o.ID),
		Name: label(o.Name), TraceName: label(o.TraceName), UserLabel: label(o.UserID), SessionLabel: label(o.SessionID),
		Environment: label(o.Environment), ReportedCostUSD: reportedCost(o.TotalCost), ReportedUsage: usage}
	if d.Mode == ModeFull {
		ev.Dialect, ev.Request, ev.Response = langfuseContent(o)
	}
	return ev
}

func langfuseSession(o LangfuseObservation, redact bool) string {
	kind, name := "session", o.SessionID
	if name == "" {
		kind, name = "trace", o.TraceID
	}
	if name == "" {
		return ""
	}
	if redact {
		name, _ = RedactString(name)
	}
	if !sessionNameShape.MatchString(name) {
		name = Hash([]byte(name))[:32]
	}
	project := o.ProjectID
	if !sessionNameShape.MatchString(project) {
		project = Hash([]byte(project))[:32]
	}
	return SourceLangfuse + ":" + project + ":" + kind + ":" + name
}

func importTags(in []string, redact bool) (tags []string, rejected int) {
	for _, raw := range in {
		if redact {
			raw, _ = RedactString(raw)
		}
		tag := strings.Join(strings.Fields(strings.ToLower(raw)), "-")
		switch {
		case tag == "" || slices.Contains(tags, tag):
		case !importTagShape.MatchString(tag) || len(tags) >= maxImportTags:
			rejected++
		default:
			tags = append(tags, tag)
		}
	}
	slices.Sort(tags)
	return tags, min(rejected, math.MaxInt16)
}

func cleanText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
}

func millis(d time.Duration) int { return int(min(d.Milliseconds(), math.MaxInt32)) }

func count(n json.Number) (int, bool) {
	f, err := strconv.ParseFloat(string(n), 64)
	if err != nil || math.IsNaN(f) || f < 0 {
		return 0, false
	}
	return int(min(f, math.MaxInt32)), true
}

func reportedCost(n json.Number) string {
	f, err := strconv.ParseFloat(string(n), 64)
	if err != nil || math.IsNaN(f) || f < 0 || f > 1e9 {
		return ""
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func langfuseValue(raw json.RawMessage) any {
	decode := func(b []byte) (any, bool) {
		var v any
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		if dec.Decode(&v) != nil || dec.More() {
			return nil, false
		}
		return v, true
	}
	v, ok := decode(raw)
	if !ok {
		return nil
	}
	if s, isText := v.(string); isText {
		s = cleanText(s)
		if inner, ok := decode([]byte(s)); ok {
			switch inner.(type) {
			case map[string]any, []any, string:
				return withoutNUL(inner)
			}
		}
		if strings.TrimSpace(s) == "" {
			return nil
		}
		return s
	}
	return withoutNUL(v)
}

func withoutNUL(v any) any {
	switch t := v.(type) {
	case string:
		return cleanText(t)
	case []any:
		for i := range t {
			t[i] = withoutNUL(t[i])
		}
	case map[string]any:
		for k, e := range t {
			t[k] = withoutNUL(e)
		}
	}
	return v
}

func langfuseContent(o LangfuseObservation) (dialect string, request, response []byte) {
	in, out := langfuseValue(o.Input), langfuseValue(o.Output)
	body, inDialect := importedRequest(in)
	final, outDialect := importedResponse(out)
	dialect = inDialect
	switch {
	case dialect == "":
		dialect = outDialect
	case dialect == DialectOpenAIChat && outDialect == DialectAnthropicMessages:
		dialect = DialectAnthropicMessages
	case dialect == DialectOpenAIChat && outDialect == DialectOpenAIResponses:
		dialect = DialectOpenAIResponses
	}
	if dialect == "" {
		dialect = dialectUnknown
	}
	if body != nil {
		matchRequest(dialect, body)
		addParameters(body, langfuseValue(o.ModelParameters))
		if o.Model != "" && body["model"] == nil {
			body["model"] = cleanText(o.Model)
		}
		request = Canonical(body)
	}
	if final != nil {
		response = Canonical(matchResponse(dialect, final))
	}
	return dialect, request, response
}

func importedRequest(v any) (body map[string]any, dialect string) {
	switch in := v.(type) {
	case nil:
		return nil, ""
	case string:
		return map[string]any{"messages": []any{map[string]any{"role": "user", "content": in}}}, DialectOpenAIChat
	case []any:
		switch {
		case isResponsesItems(in):
			return map[string]any{"input": in}, DialectOpenAIResponses
		case isMessages(in):
			return map[string]any{"messages": in}, messagesDialect(in)
		}
	case map[string]any:
		if msgs, ok := in["messages"].([]any); ok && isMessages(msgs) {
			if _, system := in["system"]; system {
				return in, DialectAnthropicMessages
			}
			return in, messagesDialect(msgs)
		}
		switch items := in["input"].(type) {
		case string:
			if in["instructions"] != nil || in["model"] != nil || len(in) == 1 {
				return in, DialectOpenAIResponses
			}
		case []any:
			if isMessages(items) || isResponsesItems(items) {
				return in, DialectOpenAIResponses
			}
		}
		if isMessages([]any{in}) {
			return map[string]any{"messages": []any{in}}, messagesDialect([]any{in})
		}
	}
	return map[string]any{"raw": string(Canonical(v))}, ""
}

func importedResponse(v any) (final map[string]any, dialect string) {
	switch out := v.(type) {
	case nil:
		return nil, ""
	case string:
		return chatFinal(map[string]any{"role": "assistant", "content": out}), DialectOpenAIChat
	case []any:
		switch {
		case isAnthropicBlocks(out):
			return map[string]any{"type": "message", "role": "assistant", "content": out}, DialectAnthropicMessages
		case isResponsesItems(out):
			return map[string]any{"output": out}, DialectOpenAIResponses
		case len(out) == 1 && isMessages(out):
			return importedResponse(out[0])
		}
	case map[string]any:
		if choices, ok := out["choices"].([]any); ok && len(choices) > 0 {
			return out, DialectOpenAIChat
		}
		if content, ok := out["content"].([]any); ok && isAnthropicBlocks(content) {
			return out, DialectAnthropicMessages
		}
		if items, ok := out["output"].([]any); ok && isResponsesItems(items) {
			return out, DialectOpenAIResponses
		}
		if isMessages([]any{out}) {
			return chatFinal(out), DialectOpenAIChat
		}
	}
	return map[string]any{"raw": string(Canonical(v))}, ""
}

func chatFinal(message any) map[string]any {
	return map[string]any{"choices": []any{map[string]any{"index": 0, "message": message}}}
}

func everyObject(items []any, good func(map[string]any) bool) bool {
	for _, it := range items {
		if m, ok := it.(map[string]any); !ok || !good(m) {
			return false
		}
	}
	return len(items) > 0
}

func isMessages(items []any) bool {
	return everyObject(items, func(m map[string]any) bool {
		if str(m["role"]) == "" {
			return false
		}
		switch m["content"].(type) {
		case string, []any:
			return true
		case nil:
			return m["tool_calls"] != nil || m["function_call"] != nil || m["refusal"] != nil
		}
		return false
	})
}

var anthropicBlockTypes = []string{"text", "thinking", "redacted_thinking", "tool_use", "tool_result", "server_tool_use", "image", "document"}

func isAnthropicBlocks(items []any) bool {
	return everyObject(items, func(m map[string]any) bool { return slices.Contains(anthropicBlockTypes, str(m["type"])) })
}

func isResponsesItems(items []any) bool {
	typed := false
	ok := everyObject(items, func(m map[string]any) bool {
		switch str(m["type"]) {
		case "message", "function_call", "function_call_output", "reasoning", "custom_tool_call", "custom_tool_call_output", "web_search_call":
			typed = true
			return true
		case "":
			return str(m["role"]) != ""
		}
		return false
	})
	return ok && typed
}

func messagesDialect(msgs []any) string {
	for _, it := range msgs {
		m, _ := it.(map[string]any)
		blocks, _ := m["content"].([]any)
		for _, b := range blocks {
			bm, _ := b.(map[string]any)
			switch str(bm["type"]) {
			case "tool_use", "tool_result", "thinking", "redacted_thinking", "image", "document":
				return DialectAnthropicMessages
			}
		}
	}
	return DialectOpenAIChat
}

func matchRequest(dialect string, body map[string]any) {
	msgs, ok := body["messages"].([]any)
	if !ok {
		return
	}
	switch dialect {
	case DialectOpenAIResponses:
		if body["input"] == nil {
			body["input"] = msgs
			delete(body, "messages")
		}
	case DialectAnthropicMessages:
		if body["system"] != nil {
			return
		}
		var system, rest []any
		for _, it := range msgs {
			m, _ := it.(map[string]any)
			if str(m["role"]) != "system" {
				rest = append(rest, it)
				continue
			}
			system = append(system, map[string]any{"type": "text", "text": textOf(m["content"])})
		}
		if len(system) > 0 {
			body["system"], body["messages"] = system, rest
		}
	}
}

func matchResponse(dialect string, final map[string]any) map[string]any {
	choices, ok := final["choices"].([]any)
	if !ok || dialect == DialectOpenAIChat {
		return final
	}
	choice, _ := choices[0].(map[string]any)
	message, _ := choice["message"].(map[string]any)
	text, ok := message["content"].(string)
	if !ok || message["tool_calls"] != nil {
		return final
	}
	switch dialect {
	case DialectAnthropicMessages:
		return map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}}
	case DialectOpenAIResponses:
		return map[string]any{"output": []any{map[string]any{"type": "message", "role": "assistant",
			"content": []any{map[string]any{"type": "output_text", "text": text}}}}}
	}
	return final
}

func addParameters(body map[string]any, v any) {
	params, _ := v.(map[string]any)
	for k, p := range params {
		if _, taken := body[k]; taken || p == nil {
			continue
		}
		switch k {
		case "messages", "input", "system", "instructions", "tools", "raw":
			continue
		}
		switch p.(type) {
		case string, bool, json.Number:
			body[k] = p
		}
	}
}
