package modelrouter

import (
	"encoding/json"
	"regexp"
	"strings"
)

type Dialect string

const (
	DialectChat      Dialect = "chat"
	DialectMessages  Dialect = "messages"
	DialectResponses Dialect = "responses"
)

const (
	maxRequestRunes    = 4000
	requestTailRunes   = 1000
	earlierRequests    = 2
	maxEarlierRunes    = 600
	truncationEllipsis = "\n…\n"
)

type State struct {
	Request         string   `json:"request"`
	EarlierRequests []string `json:"earlier_requests,omitempty"`
}

func (s State) Empty() bool { return strings.TrimSpace(s.Request) == "" }

var clientWrapper = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>` +
	`|<environment_context>.*?</environment_context>` +
	`|<user_instructions>.*?</user_instructions>` +
	`|<local-command-stdout>.*?</local-command-stdout>` +
	`|<local-command-stderr>.*?</local-command-stderr>` +
	`|<local-command-caveat>.*?</local-command-caveat>`)

func ExtractState(dialect Dialect, body []byte) State {
	return stateOf(humanTurnsOf(dialect, body))
}

func humanTurnsOf(dialect Dialect, body []byte) []string {
	if dialect == DialectResponses {
		return responsesUserTurns(body)
	}
	return messageUserTurns(body)
}

func stateOf(turns []string) State {
	if len(turns) == 0 {
		return State{}
	}
	state := State{Request: truncateMiddle(turns[len(turns)-1], maxRequestRunes, requestTailRunes)}
	start := len(turns) - 1 - earlierRequests
	if start < 0 {
		start = 0
	}
	for _, t := range turns[start : len(turns)-1] {
		state.EarlierRequests = append(state.EarlierRequests, truncateHead(t, maxEarlierRunes))
	}
	return state
}

type rawMessage struct {
	Role    string          `json:"role"`
	Type    string          `json:"type"`
	Content json.RawMessage `json:"content"`
}

func messageUserTurns(body []byte) []string {
	var req struct {
		Messages []rawMessage `json:"messages"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil
	}
	return humanTurns(req.Messages)
}

func responsesUserTurns(body []byte) []string {
	var req struct {
		Input json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(body, &req); err != nil || len(req.Input) == 0 {
		return nil
	}
	var text string
	if err := json.Unmarshal(req.Input, &text); err == nil {
		if t := humanText(text); t != "" {
			return []string{t}
		}
		return nil
	}
	var items []rawMessage
	if err := json.Unmarshal(req.Input, &items); err != nil {
		return nil
	}
	messages := items[:0]
	for _, it := range items {
		if it.Type == "" || it.Type == "message" {
			messages = append(messages, it)
		}
	}
	return humanTurns(messages)
}

func humanTurns(messages []rawMessage) []string {
	var turns []string
	for _, m := range messages {
		if !strings.EqualFold(m.Role, "user") {
			continue
		}
		if t := humanText(contentText(m.Content)); t != "" {
			turns = append(turns, t)
		}
	}
	return turns
}

func contentText(content json.RawMessage) string {
	if len(content) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(content, &s); err == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &parts); err != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Type != "text" && p.Type != "input_text" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(p.Text)
	}
	return b.String()
}

func humanText(s string) string {
	return strings.TrimSpace(clientWrapper.ReplaceAllString(s, ""))
}

func truncateMiddle(s string, max, tailRunes int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	head := max - tailRunes - len([]rune(truncationEllipsis))
	return string(r[:head]) + truncationEllipsis + string(r[len(r)-tailRunes:])
}

func truncateHead(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}
