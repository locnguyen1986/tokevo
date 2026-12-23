package messagesrequests

import (
	"encoding/json"
	"fmt"
)

type AnthropicMessagesRequest struct {
	Model  string                `json:"model"`
	System AnthropicSystemPrompt `json:"system"`
}

func (r *AnthropicMessagesRequest) UnmarshalJSON(data []byte) error {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		return err
	}
	*r = AnthropicMessagesRequest{}
	if raw, ok := members["model"]; ok {
		if err := json.Unmarshal(raw, &r.Model); err != nil {
			return fmt.Errorf("model: %w", err)
		}
	}
	if raw, ok := members["system"]; ok {
		return json.Unmarshal(raw, &r.System)
	}
	return nil
}

type AnthropicSystemPrompt struct {
	Text   string
	Blocks []AnthropicSystemContentBlock
}

type AnthropicSystemContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

func (s *AnthropicSystemPrompt) UnmarshalJSON(data []byte) error {
	s.Text, s.Blocks = "", nil
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		s.Text = str
		return nil
	}
	var blocks []AnthropicSystemContentBlock
	if err := json.Unmarshal(data, &blocks); err == nil {
		s.Blocks = blocks
	}
	return nil
}
