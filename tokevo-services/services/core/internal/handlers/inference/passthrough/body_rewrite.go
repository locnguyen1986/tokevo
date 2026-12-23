package passthrough

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

func RewriteBody(raw []byte, model string, ensureStreamUsage bool) ([]byte, error) {
	if model == "" && !ensureStreamUsage {
		return raw, nil
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	open, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("body is not JSON: %w", err)
	}
	if d, ok := open.(json.Delim); !ok || d != '{' {
		return nil, errors.New("body is not a JSON object")
	}

	type span struct {
		start, end int64
		isModel    bool
	}
	var spans []span
	streaming := false
	hasStreamOptions := false

	for dec.More() {
		keyTok, keyErr := dec.Token()
		if keyErr != nil {
			return nil, fmt.Errorf("malformed body: %w", keyErr)
		}
		key, _ := keyTok.(string)
		var value json.RawMessage
		if valErr := dec.Decode(&value); valErr != nil {
			return nil, fmt.Errorf("malformed body: %w", valErr)
		}
		end := dec.InputOffset()
		start := end - int64(len(value))

		switch {
		case model != "" && key == "model":
			var current string
			if bytes.Equal(value, []byte("null")) || json.Unmarshal(value, &current) != nil {
				return nil, errors.New("model must be a JSON string")
			}
			if current != model {
				spans = append(spans, span{start: start, end: end, isModel: true})
			}
		case ensureStreamUsage && key == "stream":
			streaming = streaming || bytes.Equal(value, []byte("true"))
		case ensureStreamUsage && key == "stream_options":
			hasStreamOptions = true
			spans = append(spans, span{start: start, end: end})
		}
	}

	closing, closeErr := dec.Token()
	if closeErr != nil {
		return nil, fmt.Errorf("malformed body: %w", closeErr)
	}
	if d, ok := closing.(json.Delim); !ok || d != '}' {
		return nil, errors.New("malformed body: object not closed")
	}
	closeAt := dec.InputOffset() - 1
	if _, tailErr := dec.Token(); tailErr != io.EOF {
		return nil, errors.New("malformed body: trailing content after the object")
	}

	out := make([]byte, 0, len(raw)+64)
	copied := int64(0)
	replace := func(start, end int64, with []byte) {
		out = append(append(out, raw[copied:start]...), with...)
		copied = end
	}
	quoted, _ := json.Marshal(model)
	for _, sp := range spans {
		if sp.isModel {
			replace(sp.start, sp.end, quoted)
			continue
		}
		if !streaming {
			continue
		}
		merged, changed, optErr := forceIncludeUsage(raw[sp.start:sp.end])
		if optErr != nil {
			return nil, optErr
		}
		if changed {
			replace(sp.start, sp.end, merged)
		}
	}
	if streaming && !hasStreamOptions {
		replace(closeAt, closeAt, []byte(`,"stream_options":{"include_usage":true}`))
	}
	if copied == 0 {
		return raw, nil
	}
	return append(out, raw[copied:]...), nil
}

func forceIncludeUsage(value json.RawMessage) ([]byte, bool, error) {
	trimmed := bytes.TrimSpace(value)
	if bytes.Equal(trimmed, []byte("null")) {
		return []byte(`{"include_usage":true}`), true, nil
	}
	dec := json.NewDecoder(bytes.NewReader(value))
	dec.UseNumber()
	open, err := dec.Token()
	if err != nil {
		return nil, false, fmt.Errorf("malformed stream_options: %w", err)
	}
	if d, ok := open.(json.Delim); !ok || d != '{' {
		return nil, false, errors.New("stream_options must be a JSON object")
	}
	out := []byte(`{"include_usage":true`)
	alreadyTrue := false
	dropped := 0
	for dec.More() {
		keyStart := dec.InputOffset()
		for keyStart < int64(len(value)) && (value[keyStart] == ',' || value[keyStart] == ' ' || value[keyStart] == '\t' || value[keyStart] == '\n' || value[keyStart] == '\r') {
			keyStart++
		}
		keyTok, keyErr := dec.Token()
		if keyErr != nil {
			return nil, false, fmt.Errorf("malformed stream_options: %w", keyErr)
		}
		keyEnd := dec.InputOffset()
		key, _ := keyTok.(string)
		var member json.RawMessage
		if valErr := dec.Decode(&member); valErr != nil {
			return nil, false, fmt.Errorf("malformed stream_options: %w", valErr)
		}
		if strings.EqualFold(key, "include_usage") {
			dropped++
			alreadyTrue = key == "include_usage" && bytes.Equal(bytes.TrimSpace(member), []byte("true"))
			continue
		}
		out = append(out, ',')
		out = append(out, value[keyStart:keyEnd]...)
		out = append(out, ':')
		out = append(out, member...)
	}
	if _, err := dec.Token(); err != nil {
		return nil, false, fmt.Errorf("malformed stream_options: %w", err)
	}
	if dropped == 1 && alreadyTrue {
		return nil, false, nil
	}
	return append(out, '}'), true, nil
}

func IsJSONObject(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}
