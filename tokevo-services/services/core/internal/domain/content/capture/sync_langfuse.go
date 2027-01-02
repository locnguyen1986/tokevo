package capture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"
)

type LangfuseSpan struct {
	ExecutionID string
	TraceID     string
	SpanID      string
	Name        string
	Start, End  time.Time
	Error       string
	Text        map[string]string
	Lists       map[string][]string
}

const (
	lfInput  = "langfuse.observation.input"
	lfOutput = "langfuse.observation.output"
	lfMeta   = "langfuse.observation.metadata."
)

func (s LangfuseSpan) size() int {
	n := 400
	for k, v := range s.Text {
		n += len(k) + len(v) + 60
	}
	return n
}

func (s LangfuseSpan) smaller() (LangfuseSpan, bool) {
	if s.Text[lfInput] == "" && s.Text[lfOutput] == "" {
		return s, false
	}
	text := make(map[string]string, len(s.Text))
	for k, v := range s.Text {
		text[k] = v
	}
	if text[lfInput] != "" {
		delete(text, lfInput)
		text[lfMeta+"input_omitted"] = "too large for Langfuse"
	} else {
		delete(text, lfOutput)
		text[lfMeta+"output_omitted"] = "too large for Langfuse"
	}
	s.Text = text
	return s, true
}

func langfuseSpan(y Sync, row Row, env map[string]any) LangfuseSpan {
	part := func(name string) map[string]any { m, _ := env[name].(map[string]any); return m }
	client, routing, request, response, timing := part("client"), part("routing"), part("request"), part("response"), part("timing")

	start, end := moment(timing["started_at"]), row.CreatedAt.UTC()
	if start.IsZero() || start.After(end) {
		start = end.Add(-time.Duration(row.DurationMS) * time.Millisecond)
	}
	run := str(client["run_id"])
	traceKey, traceName := "call:"+row.ExecutionID, row.ClientName
	if run != "" {
		traceKey = "run:" + run
		traceName = "run"
		if w := str(client["workload_class"]); w != "" {
			traceName = w
		}
	}
	if traceName == "" {
		traceName = "tokevo"
	}
	model := row.ModelUpstream
	if model == "" {
		model = row.ModelRequested
	}
	text := map[string]string{
		"langfuse.observation.type":          "generation",
		"langfuse.trace.name":                traceName,
		"langfuse.observation.model.name":    model,
		"langfuse.observation.usage_details": compact(syncUsage(row)),
	}
	set := func(k, v string) {
		if v != "" {
			text[k] = v
		}
	}
	set("langfuse.session.id", clip(row.SessionKey, maxLabelBytes))
	if row.UserID != "" {
		if y.People == SyncCodes {
			set("langfuse.user.id", "user-"+Hash([]byte(fmt.Sprintf("%d:%s", y.OrganizationID, row.UserID)))[:12])
		} else {
			who := row.UserEmail
			if who == "" {
				who = row.UserID
			}
			set("langfuse.user.id", who)
			set(lfMeta+"user_name", row.UserName)
			set(lfMeta+"user_id", row.UserID)
		}
	}
	if row.CostUSD != nil {
		if f, err := strconv.ParseFloat(*row.CostUSD, 64); err == nil {
			text["langfuse.observation.cost_details"] = compact(map[string]float64{"total": f})
		}
	}
	if row.TTFTMS > 0 {
		set("langfuse.observation.completion_start_time", start.Add(time.Duration(row.TTFTMS)*time.Millisecond).Format(time.RFC3339Nano))
	}
	for k, v := range map[string]string{
		"execution_id": row.ExecutionID, "provider": row.Provider, "client": row.ClientName, "model_requested": row.ModelRequested,
		"route": str(routing["route"]), "dialect": row.Dialect, "credential_source": str(routing["credential_source"]), "run_id": run,
		"launch_id": row.LaunchID, "client_session_id": row.ClientSessionID, "workload": str(client["workload_class"]),
		"user_agent": str(client["user_agent"]), "request_id": str(client["request_id"]), "client_trace_id": str(client["trace_id"]),
		"finish_reason": row.FinishReason, "error_class": row.ErrorClass,
	} {
		set(lfMeta+k, v)
	}
	if row.TeamID != nil {
		text[lfMeta+"team_id"] = strconv.FormatInt(*row.TeamID, 10)
	}
	text[lfMeta+"status"] = strconv.Itoa(row.Status)
	text[lfMeta+"stream"] = strconv.FormatBool(row.Stream)
	text[lfMeta+"duration_ms"] = strconv.Itoa(row.DurationMS)
	if row.Redactions > 0 {
		text[lfMeta+"redactions"] = strconv.Itoa(row.Redactions)
	}
	if row.Truncated || row.Partial {
		text[lfMeta+"incomplete"] = "true"
	}
	body, _ := request["body"].(map[string]any)
	if params := syncParameters(body, y.Content == SyncFull); len(params) > 0 {
		text["langfuse.observation.model.parameters"] = compact(params)
	}
	span := LangfuseSpan{ExecutionID: row.ExecutionID, TraceID: Hash([]byte(fmt.Sprintf("tokevo:%d:%s", y.OrganizationID, traceKey)))[:32],
		SpanID: Hash([]byte("tokevo:" + row.ExecutionID))[:16], Name: traceName, Start: start, End: end, Text: text,
		Lists: map[string][]string{}}
	if len(row.Tags) > 0 {
		span.Lists["langfuse.trace.tags"] = slices.Clone(row.Tags)
	}
	failed := row.ErrorClass != "" || row.Status >= 400
	if failed {
		span.Error = row.ErrorClass
		if span.Error == "" {
			span.Error = "status " + strconv.Itoa(row.Status)
		}
		text["langfuse.observation.level"] = "ERROR"
	}
	if y.Content == SyncFull && !row.ContentOmitted {
		if len(body) > 0 {
			set(lfInput, compact(syncInput(body)))
		}
		if final := response["final"]; final != nil {
			set(lfOutput, compact(syncOutput(row.Dialect, final)))
		} else {
			set(lfOutput, str(response["preview"]))
		}
		if failed {
			set("langfuse.observation.status_message", str(response["error_body"]))
		}
	}
	if text["langfuse.observation.status_message"] == "" {
		set("langfuse.observation.status_message", span.Error)
	}
	return span
}

func moment(v any) time.Time {
	t, err := time.Parse(time.RFC3339Nano, str(v))
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func compact(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return ""
	}
	return string(bytes.TrimSpace(buf.Bytes()))
}

func syncUsage(row Row) map[string]int {
	u := map[string]int{"input": row.PromptTokens, "output": row.CompletionTokens,
		"total": row.PromptTokens + row.CompletionTokens + row.CacheReadTokens + row.CacheCreationTokens}
	if row.CacheReadTokens > 0 {
		u["cache_read_input_tokens"] = row.CacheReadTokens
	}
	if row.CacheCreationTokens > 0 {
		u["cache_creation_input_tokens"] = row.CacheCreationTokens
	}
	return u
}

var syncText = []string{"model", "messages", "input", "system", "instructions", "tools", "prompt", "stream", "stream_options", "metadata", "user"}

func syncParameters(body map[string]any, all bool) map[string]any {
	out := map[string]any{}
	for k, v := range body {
		if slices.Contains(syncText, k) {
			continue
		}
		switch v.(type) {
		case json.Number, bool:
			out[k] = v
		default:
			if all {
				out[k] = v
			}
		}
	}
	delete(out, "raw")
	return out
}

func syncInput(body map[string]any) any {
	if raw, ok := body["raw"].(string); ok {
		return raw
	}
	out := map[string]any{}
	for k, v := range body {
		switch k {
		case "model", "stream", "stream_options":
		default:
			out[k] = v
		}
	}
	messages, ok := out["messages"].([]any)
	if !ok {
		if input, isList := out["input"].([]any); isList {
			messages, ok = input, true
			delete(out, "input")
		}
	}
	if !ok {
		return out
	}
	for _, k := range []string{"system", "instructions"} {
		if sys := out[k]; sys != nil {
			messages = append([]any{map[string]any{"role": "system", "content": sys}}, messages...)
			delete(out, k)
		}
	}
	tools := out["tools"]
	if tools == nil {
		return messages
	}
	return map[string]any{"tools": tools, "messages": messages}
}

func syncOutput(dialect string, final any) any {
	m, ok := final.(map[string]any)
	if !ok {
		return final
	}
	switch dialect {
	case DialectAnthropicMessages:
		if content := m["content"]; content != nil {
			return map[string]any{"role": "assistant", "content": content}
		}
	case DialectOpenAIChat:
		if choices, _ := m["choices"].([]any); len(choices) == 1 {
			if c, _ := choices[0].(map[string]any); c["message"] != nil {
				return c["message"]
			}
		}
	case DialectOpenAIResponses:
		if output := m["output"]; output != nil {
			return output
		}
	}
	return final
}
