package inference

import (
	"bytes"
	"encoding/json"
	"strings"
)

type legacyUsageProjection struct {
	out                                                    bytes.Buffer
	stack                                                  []legacyProjectionFrame
	token                                                  []byte
	inString, escape, keyToken, keepToken, scalar, invalid bool
	images                                                 int
}
type legacyProjectionFrame struct {
	kind            byte
	role, key       string
	active, keyNext bool
}

func legacyProjectionRole(parent, key string) string {
	switch parent {
	case "envelope":
		switch key {
		case "response", "message":
			return "envelope"
		case "usage":
			return "usage"
		case "delta":
			return "delta"
		case "choices":
			return "choices"
		case "id", "model", "object", "type", "status", "stop_reason", "finish_reason":
			return "scalar"
		}
	case "choices":
		if key == "finish_reason" {
			return "scalar"
		}
	case "delta":
		if key == "stop_reason" {
			return "scalar"
		}
	case "usage":
		switch key {
		case "estimated", "input_tokens", "output_tokens", "prompt_tokens", "completion_tokens", "cache_read_input_tokens", "cache_creation_input_tokens":
			return "scalar"
		case "input_tokens_details", "prompt_tokens_details":
			return "details"
		case "cache_creation":
			return "cache_creation"
		}
	case "cache_creation":
		switch key {
		case "ephemeral_5m_input_tokens", "ephemeral_1h_input_tokens":
			return "scalar"
		}
	case "details":
		if key == "cached_tokens" {
			return "scalar"
		}
	}
	return ""
}

func (p *legacyUsageProjection) valueRole() string {
	if len(p.stack) == 0 {
		return "envelope"
	}
	f := p.stack[len(p.stack)-1]
	if !f.active {
		return ""
	}
	if f.kind == '[' {
		return f.role
	}
	return legacyProjectionRole(f.role, f.key)
}
func (p *legacyUsageProjection) active() bool {
	return len(p.stack) == 0 || p.stack[len(p.stack)-1].active
}
func (p *legacyUsageProjection) emit(b []byte) {
	if p.out.Len()+len(b) > usageTailBytes {
		p.invalid = true
		return
	}
	p.out.Write(b)
}
func (p *legacyUsageProjection) finishToken() {
	if p.keyToken {
		var key string
		if json.Unmarshal(p.token, &key) != nil {
			p.invalid = true
			return
		}
		p.stack[len(p.stack)-1].key = key
	}
	if p.keepToken {
		p.emit(p.token)
	}
	p.token = p.token[:0]
	p.scalar = false
}
func (p *legacyUsageProjection) Write(data []byte) {
	for _, b := range data {
		if p.invalid {
			return
		}
		if p.inString {
			if b < 0x20 {
				p.invalid = true
				return
			}
			if p.keepToken || p.keyToken {
				if len(p.token) >= 512 {
					p.invalid = true
					return
				}
				p.token = append(p.token, b)
			}
			if p.escape {
				p.escape = false
				continue
			}
			if b == '\\' {
				p.escape = true
				continue
			}
			if b == '"' {
				p.inString = false
				p.finishToken()
			}
			continue
		}
		if p.scalar {
			if !strings.ContainsRune(" \r\n\t,}]", rune(b)) {
				if p.keepToken {
					if len(p.token) > 64 {
						p.invalid = true
						return
					}
					p.token = append(p.token, b)
				}
				continue
			}
			p.finishToken()
		}
		switch b {
		case ' ', '\r', '\n', '\t':
			continue
		case '"':
			p.countImage()
			p.keyToken = len(p.stack) > 0 && p.stack[len(p.stack)-1].kind == '{' && p.stack[len(p.stack)-1].keyNext
			p.keepToken = p.active() && (p.keyToken || p.valueRole() != "")
			if p.keyToken && !p.active() {
				p.keyToken = false
			}
			if !p.keyToken && p.active() && !p.keepToken {
				p.emit([]byte("null"))
			}
			p.inString = true
			if p.keepToken || p.keyToken {
				p.token = append(p.token[:0], b)
			}
		case '{', '[':
			p.countImage()
			role := p.valueRole()
			active := p.active() && role != ""
			if role == "" && p.imagesArrayNext(b) {
				role = "data"
			}
			if active {
				p.emit([]byte{b})
			} else if p.active() {
				p.emit([]byte("null"))
			}
			if len(p.stack) >= 128 {
				p.invalid = true
				return
			}
			p.stack = append(p.stack, legacyProjectionFrame{kind: b, role: role, active: active, keyNext: b == '{'})
		case '}', ']':
			if len(p.stack) == 0 {
				p.invalid = true
				return
			}
			if p.active() {
				p.emit([]byte{b})
			}
			p.stack = p.stack[:len(p.stack)-1]
		case ':':
			if len(p.stack) == 0 {
				p.invalid = true
				return
			}
			if p.active() {
				p.emit([]byte{b})
			}
			p.stack[len(p.stack)-1].keyNext = false
		case ',':
			if p.active() {
				p.emit([]byte{b})
			}
			if len(p.stack) > 0 {
				p.stack[len(p.stack)-1].keyNext = p.stack[len(p.stack)-1].kind == '{'
			}
		default:
			p.countImage()
			p.scalar = true
			p.keyToken = false
			p.keepToken = p.active() && p.valueRole() != ""
			if p.keepToken {
				p.token = append(p.token[:0], b)
			} else if p.active() {
				p.emit([]byte("null"))
			}
		}
	}
}

func (p *legacyUsageProjection) imagesArrayNext(b byte) bool {
	if b != '[' || len(p.stack) != 1 {
		return false
	}
	f := p.stack[0]
	return f.kind == '{' && f.role == "envelope" && f.key == "data"
}

func (p *legacyUsageProjection) countImage() {
	if len(p.stack) != 2 {
		return
	}
	f := p.stack[1]
	if f.kind == '[' && f.role == "data" && !f.active {
		p.images++
	}
}

func (p *legacyUsageProjection) envelope() *wireEnvelope {
	if p.invalid || p.inString || len(p.stack) > 0 {
		return nil
	}
	var env wireEnvelope
	if json.Unmarshal(p.out.Bytes(), &env) != nil {
		return nil
	}
	return &env
}

func (p *legacyUsageProjection) continuable() bool {
	if p.invalid || p.inString || len(p.stack) == 0 {
		return false
	}
	candidate := append(append([]byte(nil), p.out.Bytes()...), p.token...)
	var value json.RawMessage
	err := json.Unmarshal(candidate, &value)
	return err != nil && err.Error() == "unexpected end of JSON input"
}

type legacyUsageScanner struct {
	sse        bool
	projection legacyUsageProjection
	dataLine   bool
	ledger     *sseUsageLedger
	line       bytes.Buffer
}

func newLegacyUsageScanner(contentType string) *legacyUsageScanner {
	return &legacyUsageScanner{
		sse:    strings.Contains(strings.ToLower(contentType), "text/event-stream"),
		ledger: newSSEUsageLedger(),
	}
}

func (u *legacyUsageScanner) Write(p []byte) (int, error) {
	if u.sse {
		u.feedSSE(p)
	} else {
		u.projection.Write(p)
	}
	return len(p), nil
}

func (u *legacyUsageScanner) feedSSE(p []byte) {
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

func (u *legacyUsageScanner) bufferLineFragment(frag []byte) {
	for _, ch := range frag {
		if u.line.Len() < 5 {
			u.line.WriteByte(ch)
			if u.line.Len() == 5 {
				u.dataLine = u.line.String() == "data:"
			}
			continue
		}
		if u.dataLine {
			u.projection.Write([]byte{ch})
		}
	}
}
func (u *legacyUsageScanner) flushSSELine() {
	if u.dataLine {
		u.projection.Write([]byte("\n"))
		if env := u.projection.envelope(); env != nil {
			if u.ledger == nil {
				u.ledger = newSSEUsageLedger()
			}
			u.ledger.add(env)
		}
		if !u.projection.continuable() {
			u.projection = legacyUsageProjection{}
		}
	}
	if strings.TrimSpace(u.line.String()) == "" {
		u.projection = legacyUsageProjection{}
	}
	u.line.Reset()
	u.dataLine = false
}

func (u *legacyUsageScanner) Usage() *PassthroughUsage {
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
