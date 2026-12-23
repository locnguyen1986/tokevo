package capture

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
)

type BlockRef = string

type SplitRequest struct {
	Fields       map[string]any `json:"fields"`
	ToolsRef     BlockRef       `json:"tools_ref,omitempty"`
	SystemRefs   []BlockRef     `json:"system_refs,omitempty"`
	SystemString bool           `json:"system_string,omitempty"`
	MessagesKey  string         `json:"messages_key,omitempty"`
	MessageRefs  []BlockRef     `json:"message_refs,omitempty"`
	InputString  *string        `json:"input_string,omitempty"`
}

type Blob struct {
	SHA256    string
	MediaType string
	Data      []byte
}

func Canonical(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

func Hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func Split(req map[string]any, blocks map[string][]byte) SplitRequest {
	out := SplitRequest{Fields: map[string]any{}}
	put := func(v any) BlockRef {
		b := Canonical(v)
		h := Hash(b)
		blocks[h] = b
		return h
	}
	for k, v := range req {
		switch k {
		case "tools":
			if arr, ok := v.([]any); ok && len(arr) > 0 {
				out.ToolsRef = put(v)
				continue
			}
		case "system", "instructions":
			switch sv := v.(type) {
			case string:
				out.SystemRefs = []BlockRef{put(sv)}
				out.SystemString = true
				if k == "instructions" {
					out.Fields["$system_key"] = "instructions"
				}
				continue
			case []any:
				for _, b := range sv {
					out.SystemRefs = append(out.SystemRefs, put(b))
				}
				continue
			}
		case "messages", "input":
			switch mv := v.(type) {
			case []any:
				out.MessagesKey = k
				for _, m := range mv {
					out.MessageRefs = append(out.MessageRefs, put(m))
				}
				continue
			case string:
				if k == "input" {
					s := mv
					out.InputString = &s
					out.MessagesKey = k
					continue
				}
			}
		}
		out.Fields[k] = v
	}
	return out
}

func (s SplitRequest) refs() []BlockRef {
	out := append([]BlockRef{}, s.SystemRefs...)
	out = append(out, s.MessageRefs...)
	if s.ToolsRef != "" {
		out = append(out, s.ToolsRef)
	}
	return out
}

func storedSplit(envelope any) (SplitRequest, bool) {
	env, _ := envelope.(map[string]any)
	req, _ := env["request"].(map[string]any)
	body, _ := req["body"].(map[string]any)
	fields, ok := body["fields"].(map[string]any)
	if !ok {
		return SplitRequest{}, false
	}
	var split SplitRequest
	b, _ := json.Marshal(body)
	if json.Unmarshal(b, &split) != nil {
		return SplitRequest{}, false
	}
	split.Fields = fields
	return split, true
}

func Join(s SplitRequest, blocks map[string][]byte) map[string]any {
	out := map[string]any{}
	systemKey := "system"
	for k, v := range s.Fields {
		if k == "$system_key" {
			if sk, _ := v.(string); sk != "" {
				systemKey = sk
			}
			continue
		}
		out[k] = v
	}
	get := func(ref BlockRef) any {
		b, ok := blocks[ref]
		if !ok {
			return map[string]any{"$tokevo_missing_block": ref}
		}
		var v any
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		if dec.Decode(&v) != nil {
			return map[string]any{"$tokevo_missing_block": ref}
		}
		return v
	}
	if s.ToolsRef != "" {
		out["tools"] = get(s.ToolsRef)
	}
	if len(s.SystemRefs) > 0 {
		if s.SystemString {
			out[systemKey] = get(s.SystemRefs[0])
		} else {
			arr := make([]any, 0, len(s.SystemRefs))
			for _, r := range s.SystemRefs {
				arr = append(arr, get(r))
			}
			out[systemKey] = arr
		}
	}
	if s.MessagesKey != "" {
		if s.InputString != nil {
			out[s.MessagesKey] = *s.InputString
		} else {
			arr := make([]any, 0, len(s.MessageRefs))
			for _, r := range s.MessageRefs {
				arr = append(arr, get(r))
			}
			out[s.MessagesKey] = arr
		}
	}
	return out
}

func HoistMedia(v any, mode Images) (any, []Blob) {
	if mode == ImagesInline {
		return v, nil
	}
	var blobs []Blob
	var walk func(any) any
	walk = func(v any) any {
		switch t := v.(type) {
		case []any:
			for i := range t {
				t[i] = walk(t[i])
			}
			return t
		case map[string]any:
			if t["type"] == "base64" {
				if data, ok := t["data"].(string); ok && len(data) > 256 {
					mt, _ := t["media_type"].(string)
					return blobRef(data, mt, mode, &blobs)
				}
			}
			for k, val := range t {
				if s, ok := val.(string); ok && strings.HasPrefix(s, "data:") && strings.Contains(s[:min(len(s), 80)], ";base64,") && len(s) > 256 {
					i := strings.Index(s, ";base64,")
					t[k] = blobRef(s[i+8:], s[5:i], mode, &blobs)
					continue
				}
				t[k] = walk(val)
			}
			return t
		}
		return v
	}
	return walk(v), blobs
}

func blobRef(b64, mediaType string, mode Images, blobs *[]Blob) map[string]any {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		raw = []byte(b64)
	}
	if mode == ImagesDrop {
		return map[string]any{"$tokevo_blob": nil, "media_type": mediaType, "bytes": len(raw), "omitted": true}
	}
	h := Hash(raw)
	*blobs = append(*blobs, Blob{SHA256: h, MediaType: mediaType, Data: raw})
	return map[string]any{"$tokevo_blob": h, "media_type": mediaType, "bytes": len(raw)}
}
