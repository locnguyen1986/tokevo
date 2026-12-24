package image

import (
	"encoding/json"
	"fmt"

	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/handlers/inference/passthrough"
)

func rewriteMultipartModel(raw []byte, boundary, upstream string) ([]byte, error) {
	return passthrough.RewriteMultipartField(raw, boundary, "model", upstream)
}

func multipartScreen(boundary string, req trafficlimit.ImageRequest) func(raw []byte) ([]byte, func([]byte) ([]byte, error)) {
	return func(raw []byte) ([]byte, func([]byte) ([]byte, error)) {
		screenable, err := json.Marshal(struct {
			Model  string `json:"model"`
			Prompt string `json:"prompt"`
		}{Model: req.Model, Prompt: req.Prompt})
		if err != nil {
			screenable = nil
		}
		apply := func(screened []byte) ([]byte, error) {
			var out struct {
				Prompt string `json:"prompt"`
			}
			if err := json.Unmarshal(screened, &out); err != nil {
				return nil, fmt.Errorf("screened prompt is not readable: %w", err)
			}
			if out.Prompt == req.Prompt {
				return raw, nil
			}
			return passthrough.RewriteMultipartField(raw, boundary, "prompt", out.Prompt)
		}
		return screenable, apply
	}
}
