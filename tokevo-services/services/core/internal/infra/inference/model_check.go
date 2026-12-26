package inference

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/routing/credentialsource"
)

const (
	modelCheckLimit    = 16
	modelCheckParallel = 4
	modelCheckTimeout  = 20 * time.Second
	modelCheckAgain    = 1500 * time.Millisecond
	modelCheckMaxBytes = 64 << 10
	modelCheckMessage  = 300
)

type modelCheckRequest struct {
	path string
	body map[string]any
}

func modelCheckRequests(kind domainmodel.ProviderKind, model string) []modelCheckRequest {
	question := []map[string]string{{"role": "user", "content": "Reply with OK."}}
	messages := modelCheckRequest{"/messages", map[string]any{"model": model, "max_tokens": modelCheckLimit, "messages": question}}
	if kind == domainmodel.ProviderAnthropic {
		return []modelCheckRequest{messages}
	}
	return []modelCheckRequest{
		{"/chat/completions", map[string]any{"model": model, "max_tokens": modelCheckLimit, "messages": question}},
		{"/chat/completions", map[string]any{"model": model, "messages": question}},
		{"/responses", map[string]any{"model": model, "max_output_tokens": modelCheckLimit, "input": "Reply with OK."}},
		messages,
	}
}

func (ip *InferenceProvider) CheckModels(ctx context.Context, provider *domainmodel.Provider, apiKey *string, models []string) []domainmodel.ModelCheck {
	var credential *credentialsource.Credential
	if apiKey != nil {
		credential = credentialsource.ProviderKeyWithHeaders(*apiKey, provider.UpstreamHeaders)
	}
	hide := func(check domainmodel.ModelCheck) domainmodel.ModelCheck {
		key := ""
		if apiKey != nil {
			key = *apiKey
		}
		check.Message = clip(withoutKey(check.Message, key))
		return check
	}
	ctx, cancel := context.WithTimeout(ctx, modelCheckTimeout)
	defer cancel()
	out := make([]domainmodel.ModelCheck, len(models))
	slots := make(chan struct{}, modelCheckParallel)
	var wg sync.WaitGroup
	for i, model := range models {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			out[i] = hide(ip.checkModel(ctx, provider, credential, model))
		})
	}
	wg.Wait()
	return out
}

func (ip *InferenceProvider) checkModel(ctx context.Context, provider *domainmodel.Provider, credential *credentialsource.Credential, model string) domainmodel.ModelCheck {
	var first *domainmodel.ModelCheck
	for _, request := range modelCheckRequests(provider.Kind, model) {
		check := ip.askModel(ctx, provider, credential, model, request)
		for check.Status == http.StatusTooManyRequests && waited(ctx, modelCheckAgain) {
			if again := ip.askModel(ctx, provider, credential, model, request); ctx.Err() == nil {
				check = again
			}
		}
		if check.Result == domainmodel.ModelReady || check.Result == domainmodel.ModelUnknown {
			return check
		}
		if first == nil {
			first = &check
		}
		if check.Status == http.StatusUnauthorized || check.Status == http.StatusForbidden || check.Status == http.StatusPaymentRequired {
			return check
		}
	}
	return *first
}

func waited(ctx context.Context, pause time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(pause):
		return true
	}
}

func (ip *InferenceProvider) askModel(ctx context.Context, provider *domainmodel.Provider, credential *credentialsource.Credential, model string, request modelCheckRequest) domainmodel.ModelCheck {
	check := domainmodel.ModelCheck{ModelID: model, Result: domainmodel.ModelUnknown}
	body, err := json.Marshal(request.body)
	if err != nil {
		check.Message = err.Error()
		return check
	}
	type answer struct {
		status int
		err    error
	}
	w := NewMemoryWriter(modelCheckMaxBytes)
	done := make(chan answer, 1)
	go func() {
		status, _, err := ip.ForwardPassthrough(ctx, w, PassthroughRequest{
			Provider: provider, Credential: credential, Path: request.path, Method: http.MethodPost, Body: body, Model: model,
			Header: http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json"}},
		})
		done <- answer{status, err}
	}()
	select {
	case <-ctx.Done():
		check.Message = "no answer in time"
		return check
	case got := <-done:
		if got.err != nil {
			check.Message = got.err.Error()
			var refusal *trafficlimit.Refusal
			if errors.As(got.err, &refusal) {
				check.Status = http.StatusTooManyRequests
			}
			return check
		}
		check.Status = got.status
	}
	switch {
	case check.Status >= 200 && check.Status < 300:
		check.Result = domainmodel.ModelReady
	case check.Status == http.StatusTooManyRequests || check.Status == http.StatusRequestTimeout || check.Status >= 500:
		check.Message = upstreamMessage(w.Bytes())
	default:
		check.Result, check.Message = domainmodel.ModelRefused, upstreamMessage(w.Bytes())
	}
	return check
}

func upstreamMessage(raw []byte) string {
	var body struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return ""
	}
	var nested struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body.Error, &nested) == nil && nested.Message != "" {
		return nested.Message
	}
	var text string
	if json.Unmarshal(body.Error, &text) == nil && text != "" {
		return text
	}
	return body.Message
}

var keyLike = regexp.MustCompile(`\b(?:sk|gsk|xai|pplx|tgp|key|AIza)[-_A-Za-z0-9*.]{8,}`)

func withoutKey(text, key string) string {
	text = strings.Join(strings.Fields(text), " ")
	if key != "" {
		text = strings.ReplaceAll(text, key, "[key]")
	}
	return keyLike.ReplaceAllString(text, "[key]")
}

func clip(text string) string {
	if runes := []rune(text); len(runes) > modelCheckMessage {
		return string(runes[:modelCheckMessage])
	}
	return text
}
