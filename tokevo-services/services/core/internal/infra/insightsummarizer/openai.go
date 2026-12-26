package insightsummarizer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	http    *http.Client
	baseURL string
	apiKey  string
	model   string
}

func New(baseURL, apiKey, model string, timeout time.Duration) *Client {
	baseURL, apiKey, model = strings.TrimRight(strings.TrimSpace(baseURL), "/"), strings.TrimSpace(apiKey), strings.TrimSpace(model)
	if baseURL == "" || apiKey == "" || model == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	return &Client{http: &http.Client{Timeout: timeout}, baseURL: baseURL, apiKey: apiKey, model: model}
}

func (c *Client) Model() string { return c.model }

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature *float64      `json:"temperature,omitempty"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Limit       int           `json:"max_completion_tokens,omitempty"`
	Stream      bool          `json:"stream"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) Complete(ctx context.Context, system, user string) (string, error) {
	body, err := json.Marshal(newChatRequest(c.model, system, user))
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("X-Tokevo-Workload-Class", "insights-summary")
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", err
	}
	return parseChatResponse(raw, res.StatusCode)
}

func newChatRequest(model, system, user string) chatRequest {
	temperature := summaryTemperature
	return chatRequest{Model: model, Temperature: &temperature, MaxTokens: summaryMaxTokens, Messages: []chatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}}}
}

func newPlainChatRequest(model, system, user string) chatRequest {
	req := newChatRequest(model, system, user)
	req.Temperature, req.MaxTokens, req.Limit = nil, 0, summaryMaxTokens
	return req
}

func parseChatResponse(raw []byte, status int) (string, error) {
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		if status >= 300 {
			return "", fmt.Errorf("summary model answered HTTP %d", status)
		}
		return "", fmt.Errorf("summary model answered non-JSON: %w", err)
	}
	if status >= 300 {
		msg := ""
		if out.Error != nil {
			msg = ": " + out.Error.Message
		}
		return "", fmt.Errorf("summary model answered HTTP %d%s", status, msg)
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", errors.New("summary model returned no content")
	}
	return out.Choices[0].Message.Content, nil
}
