package passthrough

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// RewriteBody applies the ONLY two edits a forward is permitted to make to the
// caller's JSON body, and leaves every other byte exactly where it was.
//
//  1. `model` is replaced with the provider's own model id. The public id is
//     Tokevo's; the provider needs its own. Every top-level occurrence is
//     rewritten (JSON permits duplicate keys, and the provider must read the
//     same model whichever it keeps), and an occurrence that already carries
//     the target value is left untouched.
//  2. When ensureStreamUsage is set and the body asks for a stream,
//     `stream_options.include_usage` is forced to true. This is metering, not
//     transformation: an OpenAI-dialect stream reports usage only on request,
//     and a generation with no usage frame cannot be settled against evidence
//     (AT-39 then releases it uncharged). The one visible consequence for the
//     caller is a final chunk with empty `choices` carrying `usage`, which is
//     the shape the dialect itself defines.
//
// Keys are matched exactly, after JSON unescaping, because that is how
// providers read them: `Stream` or `Stream_Options` is an unknown key, so it is
// forwarded untouched and never stands in for the real one.
//
// Anything else — whitespace, key order, unknown fields, number formatting,
// duplicate keys — is preserved, which is the whole point of forwarding the raw
// bytes rather than a struct round-trip.
//
// The body must be a single JSON object. Anything else is an error, because a
// model cannot be substituted into a body this layer cannot read, and forwarding
// it unchanged would send the PUBLIC model id to a provider that does not know it.
//
// The time taken is linear in the size of the body, however many keys repeat.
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
	// The values to edit, in body order: every `model`, and every
	// `stream_options` (edited only once the body is known to stream).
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
				// A model that is not a string is the caller's mistake; repairing it
				// would forward a request the caller never sent.
				return nil, errors.New("model must be a JSON string")
			}
			if current != model {
				spans = append(spans, span{start: start, end: end, isModel: true})
			}
		case ensureStreamUsage && key == "stream":
			// Any occurrence saying true counts: a first-key-wins decoder would
			// otherwise stream a body whose last `stream` said false.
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

	// One forward pass: the untouched bytes between edits are copied once.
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
		// Every occurrence is forced, so none can carry an unmetered copy past
		// the guarantee.
		merged, changed, optErr := forceIncludeUsage(raw[sp.start:sp.end])
		if optErr != nil {
			return nil, optErr
		}
		if changed {
			replace(sp.start, sp.end, merged)
		}
	}
	if streaming && !hasStreamOptions {
		// A leading comma is always right: streaming is true only when a
		// `stream` key was seen, so the object is never empty here.
		replace(closeAt, closeAt, []byte(`,"stream_options":{"include_usage":true}`))
	}
	if copied == 0 {
		return raw, nil
	}
	return append(out, raw[copied:]...), nil
}

// forceIncludeUsage returns the stream_options object with include_usage set to
// true. Members are re-emitted from their ORIGINAL bytes in their original
// order — keys, values, duplicates, unknown fields all survive — with every
// member whose key folds to include_usage removed (so `Include_Usage` or a
// Unicode look-alike cannot shadow the injected one in a decoder that folds
// case). Only whitespace inside the object is normalized. `null` counts
// as an absent object. Any other non-object is the caller's mistake and is
// refused rather than repaired.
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
	alreadyTrue := false // the last member dropped is exactly `"include_usage": true`
	dropped := 0
	for dec.More() {
		// The key starts at the first byte after the separator; Token() only hands
		// back the decoded string, so its raw bytes are cut from the input.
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
		// Exactly one include_usage and it is already true: nothing to change.
		return nil, false, nil
	}
	return append(out, '}'), true, nil
}

// IsJSONObject reports whether raw is exactly one well-formed JSON object — the
// only body shape a forward can substitute a model into.
func IsJSONObject(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}
