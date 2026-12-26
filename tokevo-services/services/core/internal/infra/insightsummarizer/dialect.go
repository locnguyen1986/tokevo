package insightsummarizer

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type dialect struct {
	kind    string
	path    string
	request func(model, system, user string) ([]byte, error)
	plain   func(model, system, user string) ([]byte, error)
	parse   func(raw []byte, status int) (string, error)
}

var (
	dialectOpenAI = dialect{
		kind: "openai",
		path: "/chat/completions",
		request: func(model, system, user string) ([]byte, error) {
			return json.Marshal(newChatRequest(model, system, user))
		},
		plain: func(model, system, user string) ([]byte, error) {
			return json.Marshal(newPlainChatRequest(model, system, user))
		},
		parse: parseChatResponse,
	}
	dialectAnthropic = dialect{
		kind: "anthropic",
		path: "/messages",
		request: func(model, system, user string) ([]byte, error) {
			temperature := summaryTemperature
			return json.Marshal(newAnthropicRequest(model, system, user, &temperature))
		},
		plain: func(model, system, user string) ([]byte, error) {
			return json.Marshal(newAnthropicRequest(model, system, user, nil))
		},
		parse: parseAnthropicResponse,
	}
)

var rejectedParameter = regexp.MustCompile(`(?i)temperature|max_tokens`)

func newAnthropicRequest(model, system, user string, temperature *float64) anthropicRequest {
	return anthropicRequest{Model: model, MaxTokens: summaryMaxTokens, Temperature: temperature, System: system, Messages: []anthropicMessage{{Role: "user", Content: user}}}
}

func dialectFor(provider *domainmodel.Provider) dialect {
	if provider != nil && provider.Kind == domainmodel.ProviderAnthropic {
		return dialectAnthropic
	}
	return dialectOpenAI
}

type anthropicRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int                `json:"max_tokens"`
	Temperature *float64           `json:"temperature,omitempty"`
	System      string             `json:"system,omitempty"`
	Messages    []anthropicMessage `json:"messages"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicResponse struct {
	Type    string `json:"type"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

func parseAnthropicResponse(raw []byte, status int) (string, error) {
	var out anthropicResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		if status >= 300 {
			return "", fmt.Errorf("summary model answered HTTP %d", status)
		}
		return "", fmt.Errorf("summary model answered non-JSON: %w", err)
	}
	if status >= 300 || out.Type == "error" {
		msg := ""
		if out.Error != nil {
			msg = ": " + strings.TrimSpace(out.Error.Type+" "+out.Error.Message)
		}
		return "", fmt.Errorf("summary model answered HTTP %d%s", status, msg)
	}
	var b strings.Builder
	for _, block := range out.Content {
		if block.Type == "text" {
			b.WriteString(block.Text)
		}
	}
	if strings.TrimSpace(b.String()) == "" {
		return "", errors.New("summary model returned no content")
	}
	return b.String(), nil
}
