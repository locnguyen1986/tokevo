package inference

import (
	"bytes"
	"fmt"
	"math"
	"strings"
)

const maxUsageScanBytes = 1 << 20
const usageTailBytes = 64 << 10

type usageScanner struct {
	sse          bool
	projection   usageProjection
	dataLine     bool
	ledger       *sseUsageLedger
	line         bytes.Buffer
	captureError bool
	errBuf       bytes.Buffer
	headCap      int
	headBuf      bytes.Buffer
	progress     *usageProgress
	lastOut      []byte
	lastEnv      *wireEnvelope
	lastCached   bool
}

func (s *usageScanner) Head() []byte {
	if s == nil || s.headCap <= 0 || s.headBuf.Len() == 0 {
		return nil
	}
	return append([]byte(nil), s.headBuf.Bytes()...)
}

const errorBodyCap = 4096

func (s *usageScanner) ErrorBody() string {
	if !s.captureError {
		return ""
	}
	return s.errBuf.String()
}

func newUsageScanner(contentType string) *usageScanner {
	return &usageScanner{
		sse:    strings.Contains(strings.ToLower(contentType), "text/event-stream"),
		ledger: newSSEUsageLedger(),
	}
}

func (u *usageScanner) Write(p []byte) (int, error) {
	if u.headCap > 0 && u.headBuf.Len() < u.headCap {
		if room := u.headCap - u.headBuf.Len(); room < len(p) {
			u.headBuf.Write(p[:room])
		} else {
			u.headBuf.Write(p)
		}
	}
	if u.captureError && u.errBuf.Len() < errorBodyCap {
		if room := errorBodyCap - u.errBuf.Len(); room < len(p) {
			u.errBuf.Write(p[:room])
		} else {
			u.errBuf.Write(p)
		}
	}
	if u.sse {
		u.feedSSE(p)
	} else {
		u.captureJSON(p)
	}
	return len(p), nil
}

func (u *usageScanner) feedSSE(p []byte) {
	for len(p) > 0 {
		nl := bytes.IndexByte(p, '\n')
		if nl < 0 {
			u.bufferLineFragment(p)
			return
		}
		u.bufferLineFragment(p[:nl])
		u.flushSSELine()
		p = p[nl+1:]
	}
}

func (u *usageScanner) bufferLineFragment(frag []byte) {
	for len(frag) > 0 && u.line.Len() < 5 {
		u.line.WriteByte(frag[0])
		frag = frag[1:]
		if u.line.Len() == 5 {
			u.dataLine = u.line.String() == "data:"
		}
	}
	if u.dataLine && len(frag) > 0 {
		u.projection.Write(frag)
	}
}
func (u *usageScanner) flushSSELine() {
	if u.dataLine {
		u.projection.Write([]byte("\n"))
		if env := u.eventEnvelope(); env != nil {
			if u.ledger == nil {
				u.ledger = newSSEUsageLedger()
			}
			u.ledger.add(env)
			u.progress.observe(u.ledger, env)
		}
		if !u.projection.continuable() {
			u.projection.reset()
		}
	}
	if len(bytes.TrimSpace(u.line.Bytes())) == 0 {
		u.projection.reset()
	}
	u.line.Reset()
	u.dataLine = false
}

func (u *usageScanner) eventEnvelope() *wireEnvelope {
	p := &u.projection
	if p.invalid || p.inString || len(p.stack) > 0 {
		return nil
	}
	if u.lastCached && bytes.Equal(p.out.Bytes(), u.lastOut) {
		return u.lastEnv
	}
	env := p.envelope()
	u.lastOut = append(u.lastOut[:0], p.out.Bytes()...)
	u.lastEnv, u.lastCached = env, true
	return env
}

func (u *usageScanner) captureJSON(p []byte) { u.projection.Write(p) }

type wireUsage struct {
	InputTokens              *int `json:"input_tokens"`
	OutputTokens             *int `json:"output_tokens"`
	CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
	CacheCreation            *struct {
		Ephemeral5mInputTokens *int `json:"ephemeral_5m_input_tokens"`
		Ephemeral1hInputTokens *int `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
	PromptTokens        *int `json:"prompt_tokens"`
	CompletionTokens    *int `json:"completion_tokens"`
	PromptTokensDetails *struct {
		CachedTokens *int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	InputTokensDetails *struct {
		CachedTokens *int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	Type      string   `json:"type"`
	Seconds   *float64 `json:"seconds"`
	Estimated bool     `json:"estimated"`
}

type wireCounts struct {
	prompt        *int
	completion    *int
	cacheRead     *int
	cacheWrite    *int
	cacheWrite1h  *int
	inconsistent  bool
	contradiction string
}

func (c wireCounts) any() bool {
	return c.prompt != nil || c.completion != nil || c.cacheRead != nil || c.cacheWrite != nil
}

func (u *wireUsage) counts() wireCounts {
	out := wireCounts{
		prompt:     firstNonNil(u.InputTokens, u.PromptTokens),
		completion: firstNonNil(u.OutputTokens, u.CompletionTokens),
		cacheWrite: u.CacheCreationInputTokens,
	}
	if cc := u.CacheCreation; cc != nil {
		out.cacheWrite1h = cc.Ephemeral1hInputTokens
		if out.cacheWrite == nil && (cc.Ephemeral5mInputTokens != nil || cc.Ephemeral1hInputTokens != nil) {
			sum := 0
			if cc.Ephemeral5mInputTokens != nil {
				sum += *cc.Ephemeral5mInputTokens
			}
			if cc.Ephemeral1hInputTokens != nil {
				sum += *cc.Ephemeral1hInputTokens
			}
			out.cacheWrite = &sum
		}
	}

	var cachedTokens *int
	if u.InputTokensDetails != nil {
		cachedTokens = u.InputTokensDetails.CachedTokens
	}
	if cachedTokens == nil && u.PromptTokensDetails != nil {
		cachedTokens = u.PromptTokensDetails.CachedTokens
	}
	if u.CacheReadInputTokens != nil {
		out.cacheRead = u.CacheReadInputTokens
	} else if cachedTokens != nil {
		cached := *cachedTokens
		out.cacheRead = &cached
		if out.prompt != nil {
			if cached > *out.prompt {
				out.inconsistent = true
				out.contradiction = fmt.Sprintf(
					"cached_tokens (%d) exceeds the prompt_tokens (%d) it is a subset of",
					cached, *out.prompt)
			} else {
				disjoint := *out.prompt - cached
				out.prompt = &disjoint
			}
		}
	}

	for _, c := range []struct {
		name string
		v    *int
	}{
		{"prompt", out.prompt}, {"completion", out.completion},
		{"cache_read", out.cacheRead}, {"cache_write", out.cacheWrite},
		{"cache_write_1h", out.cacheWrite1h},
	} {
		if c.v != nil && *c.v < 0 {
			out.inconsistent = true
			if out.contradiction == "" {
				out.contradiction = fmt.Sprintf("a negative %s token count (%d)", c.name, *c.v)
			}
		}
	}
	if out.cacheWrite1h != nil && out.cacheWrite != nil && *out.cacheWrite1h > *out.cacheWrite {
		out.inconsistent = true
		if out.contradiction == "" {
			out.contradiction = fmt.Sprintf(
				"ephemeral_1h_input_tokens (%d) exceeds the cache_creation_input_tokens (%d) it is part of",
				*out.cacheWrite1h, *out.cacheWrite)
		}
	}
	return out
}

type wireEnvelope struct {
	Type       string `json:"type"`
	Status     string `json:"status"`
	StopReason string `json:"stop_reason"`
	Delta      *struct {
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	ID      string     `json:"id"`
	Object  string     `json:"object"`
	Model   string     `json:"model"`
	Usage   *wireUsage `json:"usage"`
	Message *struct {
		ID    string     `json:"id"`
		Model string     `json:"model"`
		Usage *wireUsage `json:"usage"`
	} `json:"message"`
	Response *struct {
		Status string     `json:"status"`
		ID     string     `json:"id"`
		Model  string     `json:"model"`
		Usage  *wireUsage `json:"usage"`
	} `json:"response"`
	failed bool
}

func (e *wireEnvelope) responseID() string {
	switch {
	case e.Response != nil && e.Response.ID != "":
		return e.Response.ID
	case e.Message != nil && e.Message.ID != "":
		return e.Message.ID
	case e.Object != "chat.completion.chunk" && e.ID != "":
		return e.ID
	}
	return ""
}

func (e *wireEnvelope) isOpenAIChunk() bool {
	return e.Object == "chat.completion.chunk" || e.Object == "chat.completion"
}

func (u *usageScanner) Usage() *PassthroughUsage {
	out := &PassthroughUsage{}
	if u == nil {
		return out
	}

	if u.sse {
		u.flushSSELine()
		if u.ledger == nil {
			return out
		}
		return u.ledger.total()
	}

	env := u.projection.envelope()
	if env == nil {
		return out
	}
	mergeWireUsage(out, env.Usage)
	if u.projection.images > 0 {
		out.Images = u.projection.images
		out.Found = true
	}
	out.Model = env.Model
	out.ResponseID = env.responseID()
	out.FinishReason = env.finishReason()
	if env.Status == "failed" {
		out.ErrorClass = "upstream_error"
	}
	return out
}

type sseUsageLedger struct {
	merged     PassthroughUsage
	openAI     map[string]*openAIUsageFrame
	order      []string
	model      string
	responseID string
}

type openAIUsageFrame struct {
	prompt        int
	completion    int
	cacheRead     int
	cacheWrite    int
	cacheWrite1h  int
	inconsistent  bool
	contradiction string
	authoritative bool
	found         bool
}

func newSSEUsageLedger() *sseUsageLedger {
	return &sseUsageLedger{openAI: make(map[string]*openAIUsageFrame)}
}

func (l *sseUsageLedger) add(env *wireEnvelope) {
	if reason := env.finishReason(); reason != "" {
		l.merged.FinishReason = reason
	}
	if env.Type == "error" || env.Type == "response.failed" || env.failed {
		l.merged.ErrorClass = "upstream_error"
	}
	if env.Model != "" {
		l.model = env.Model
	}
	if l.responseID == "" {
		l.responseID = env.responseID()
	}
	if env.Message != nil && env.Message.Model != "" && l.model == "" {
		l.model = env.Message.Model
	}
	if env.Response != nil {
		if env.Response.Model != "" {
			l.model = env.Response.Model
		}
		l.addOpenAI(&wireEnvelope{ID: env.Response.ID, Usage: env.Response.Usage})
		return
	}

	if env.isOpenAIChunk() {
		l.addOpenAI(env)
		return
	}

	mergeWireUsage(&l.merged, env.Usage)
	if env.Message != nil {
		mergeWireUsage(&l.merged, env.Message.Usage)
	}
}

func (l *sseUsageLedger) addOpenAI(env *wireEnvelope) {
	if env.Usage == nil {
		return
	}
	c := env.Usage.counts()
	if !c.any() {
		return
	}

	frame, ok := l.openAI[env.ID]
	if !ok {
		frame = &openAIUsageFrame{}
		l.openAI[env.ID] = frame
		l.order = append(l.order, env.ID)
	}

	authoritative := !env.Usage.Estimated
	if frame.found && frame.authoritative && !authoritative {
		return
	}
	if authoritative && !frame.authoritative {
		frame.prompt, frame.completion, frame.cacheRead, frame.cacheWrite, frame.cacheWrite1h = 0, 0, 0, 0, 0
		frame.inconsistent, frame.contradiction = false, ""
	}
	if c.prompt != nil {
		frame.prompt = *c.prompt
	}
	if c.completion != nil {
		frame.completion = *c.completion
	}
	if c.cacheRead != nil {
		frame.cacheRead = *c.cacheRead
	}
	if c.cacheWrite != nil {
		frame.cacheWrite = *c.cacheWrite
		frame.cacheWrite1h = 0
		if c.cacheWrite1h != nil {
			frame.cacheWrite1h = *c.cacheWrite1h
		}
	}
	if c.inconsistent {
		frame.inconsistent = true
		if frame.contradiction == "" {
			frame.contradiction = c.contradiction
		}
	}
	frame.authoritative = frame.authoritative || authoritative
	frame.found = true
}

func (l *sseUsageLedger) total() *PassthroughUsage {
	out := &PassthroughUsage{
		Found:              l.merged.Found,
		ErrorClass:         l.merged.ErrorClass,
		FinishReason:       l.merged.FinishReason,
		PromptTokens:       l.merged.PromptTokens,
		CompletionTokens:   l.merged.CompletionTokens,
		CacheReadTokens:    l.merged.CacheReadTokens,
		CacheWriteTokens:   l.merged.CacheWriteTokens,
		CacheWrite1hTokens: l.merged.CacheWrite1hTokens,
		AudioSeconds:       l.merged.AudioSeconds,
		Inconsistent:       l.merged.Inconsistent,
		Contradiction:      l.merged.Contradiction,
		Model:              l.model,
		ResponseID:         l.responseID,
	}
	for _, id := range l.order {
		frame := l.openAI[id]
		if frame == nil || !frame.found {
			continue
		}
		out.PromptTokens += frame.prompt
		out.CompletionTokens += frame.completion
		out.CacheReadTokens += frame.cacheRead
		out.CacheWriteTokens += frame.cacheWrite
		out.CacheWrite1hTokens += frame.cacheWrite1h
		out.Found = true
		if frame.inconsistent {
			out.Inconsistent = true
			if out.Contradiction == "" {
				out.Contradiction = frame.contradiction
			}
		}
	}
	return out
}

func mergeWireUsage(out *PassthroughUsage, u *wireUsage) {
	if u == nil {
		return
	}
	c := u.counts()
	if c.any() {
		out.Found = true
	}
	if c.inconsistent {
		out.Inconsistent = true
		if out.Contradiction == "" {
			out.Contradiction = c.contradiction
		}
	}
	takeLarger(&out.PromptTokens, c.prompt)
	takeLarger(&out.CompletionTokens, c.completion)
	takeLarger(&out.CacheReadTokens, c.cacheRead)
	takeLarger(&out.CacheWriteTokens, c.cacheWrite)
	takeLarger(&out.CacheWrite1hTokens, c.cacheWrite1h)
	if u.Type == "duration" && u.Seconds != nil {
		out.Found = true
		if s := *u.Seconds; s > 0 {
			secs := int(math.Ceil(s))
			takeLarger(&out.AudioSeconds, &secs)
		}
	}
}

func takeLarger(dst *int, v *int) {
	if v != nil && *v > *dst {
		*dst = *v
	}
}

func firstNonNil(values ...*int) *int {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

func (e *wireEnvelope) finishReason() string {
	if e.Delta != nil && e.Delta.StopReason != "" {
		return e.Delta.StopReason
	}
	if e.StopReason != "" {
		return e.StopReason
	}
	for _, c := range e.Choices {
		if c.FinishReason != "" {
			return c.FinishReason
		}
	}
	if e.Response != nil && e.Response.Status != "" {
		return e.Response.Status
	}
	return e.Status
}
