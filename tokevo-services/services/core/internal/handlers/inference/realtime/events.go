package realtime

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
)

type envelope struct {
	Type    string `json:"type"`
	EventID string `json:"event_id,omitempty"`
}

func eventType(raw []byte) (envelope, error) {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return envelope{}, fmt.Errorf("realtime: an event must be a JSON object with a type: %w", err)
	}
	var e envelope
	for key, into := range map[string]*string{"type": &e.Type, "event_id": &e.EventID} {
		if v, ok := members[key]; ok {
			if err := json.Unmarshal(v, into); err != nil {
				return envelope{}, fmt.Errorf("realtime: an event's %s must be a string: %w", key, err)
			}
		}
	}
	return e, nil
}

func errorEvent(errType, code, message, param, eventID string) []byte {
	type body struct {
		Type    string  `json:"type"`
		Code    *string `json:"code"`
		Message string  `json:"message"`
		Param   *string `json:"param"`
		EventID *string `json:"event_id"`
	}
	opt := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	raw, _ := json.Marshal(struct {
		Type  string `json:"type"`
		Error body   `json:"error"`
	}{Type: "error", Error: body{Type: errType, Code: opt(code), Message: message, Param: opt(param), EventID: opt(eventID)}})
	return raw
}

type object map[string]any

func decodeObject(raw []byte) (object, error) {
	var o object
	if err := json.Unmarshal(raw, &o); err != nil {
		return nil, err
	}
	return o, nil
}

func (o object) child(key string) object {
	if o == nil {
		return nil
	}
	if v, ok := o[key].(map[string]any); ok {
		return object(v)
	}
	return nil
}

func (o object) ensureChild(key string) object {
	if c := o.child(key); c != nil {
		return c
	}
	c := map[string]any{}
	o[key] = c
	return object(c)
}

func (o object) str(key string) string {
	if o == nil {
		return ""
	}
	s, _ := o[key].(string)
	return s
}

func capTokens(v any, cap int) int {
	switch n := v.(type) {
	case float64:
		if n >= 1 && n < float64(cap) {
			return int(n)
		}
	}
	return cap
}

func audioBytes(b64 string) int64 {
	if b64 == "" {
		return 0
	}
	return int64(base64.StdEncoding.DecodedLen(len(b64)))
}

func bytesPerSecond(format object) int64 {
	switch format.str("type") {
	case "audio/pcmu", "audio/pcma":
		return 8000
	}
	rate := int64(24000)
	if r, ok := format["rate"].(float64); ok && r > 0 && r < 24000 {
		rate = int64(r)
	}
	return rate * 2
}
