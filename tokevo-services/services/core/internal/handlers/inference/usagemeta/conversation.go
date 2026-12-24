package usagemeta

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/insights/clientidentity"
	"tokevo/core/internal/domain/insights/clientsessions"
	"tokevo/core/internal/domain/routing/sessionrouting"
	middlewares "tokevo/core/internal/middleware"
)

const ConversationSessionPrefix = clientsessions.ConversationSessionPrefix

const conversationKeyHexLength = 32

const MaxPromptLength = 16384

type Turn struct {
	Index int
	Text  string
}

type Conversation struct {
	Digest    []byte
	MultiTurn bool
	First     *Turn
	Latest    *Turn
}

type conversationItem struct {
	Role    string          `json:"role"`
	Type    string          `json:"type"`
	Content json.RawMessage `json:"content"`
}

func ConversationFromBody(raw []byte) Conversation {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if open, err := dec.Token(); err != nil {
		return Conversation{}
	} else if d, ok := open.(json.Delim); !ok || d != '{' {
		return Conversation{}
	}
	var system string
	var items []conversationItem
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return Conversation{}
		}
		key, _ := keyTok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return Conversation{}
		}
		switch key {
		case "system", "instructions":
			system = textOf(value)
		case "messages", "input":
			items = conversationItems(value)
		}
	}
	return conversationOf(system, items)
}

func conversationItems(value json.RawMessage) []conversationItem {
	var s string
	if json.Unmarshal(value, &s) == nil {
		return []conversationItem{{Role: "user", Content: value}}
	}
	var items []conversationItem
	if json.Unmarshal(value, &items) != nil {
		return nil
	}
	return items
}

func conversationOf(system string, items []conversationItem) Conversation {
	var out Conversation
	first := -1
	instructions := []string{}
	if system != "" {
		instructions = append(instructions, system)
	}
	for i, it := range items {
		if it.Role == "system" || it.Role == "developer" {
			if text := textOf(it.Content); text != "" {
				instructions = append(instructions, text)
			}
			continue
		}
		if it.Role == "user" && !hasToolResult(it.Content) {
			if text := textOf(it.Content); text != "" {
				first = i
				out.First = &Turn{Index: i, Text: clipPrompt(text)}
				break
			}
		}
	}
	if first < 0 {
		return Conversation{}
	}
	h := sha256.New()
	for _, field := range []string{strings.Join(instructions, "\n"), textOf(items[first].Content)} {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(field)))
		h.Write(n[:])
		h.Write([]byte(field))
	}
	out.Digest = h.Sum(nil)
	out.MultiTurn = first < len(items)-1
	last := len(items) - 1
	if it := items[last]; it.Role == "user" && (it.Type == "" || it.Type == "message") && !hasToolResult(it.Content) {
		if text := textOf(it.Content); text != "" {
			out.Latest = &Turn{Index: last, Text: clipPrompt(text)}
		}
	}
	return out
}

func textOf(value json.RawMessage) string {
	var s string
	if json.Unmarshal(value, &s) == nil {
		return strings.TrimSpace(s)
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(value, &parts) != nil {
		return ""
	}
	texts := make([]string, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case "", "text", "input_text", "output_text":
			if t := strings.TrimSpace(p.Text); t != "" {
				texts = append(texts, t)
			}
		}
	}
	return strings.Join(texts, "\n")
}

func hasToolResult(value json.RawMessage) bool {
	var parts []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(value, &parts) != nil {
		return false
	}
	for _, p := range parts {
		if p.Type == "tool_result" || p.Type == "function_call_output" {
			return true
		}
	}
	return false
}

func clipPrompt(s string) string {
	s = strings.ReplaceAll(s, "\x00", "")
	if len(s) <= MaxPromptLength {
		return s
	}
	s = s[:MaxPromptLength]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

const conversationMemoKey = "tokevo.conversation"

type conversationMemo struct {
	conv      Conversation
	sessionID string
}

func ConversationFor(c *gin.Context) (conv Conversation, sessionID string) {
	if c == nil {
		return Conversation{}, ""
	}
	if v, ok := c.Get(conversationMemoKey); ok {
		if m, ok := v.(conversationMemo); ok {
			return m.conv, m.sessionID
		}
	}
	memo := conversationMemo{}
	defer func() { c.Set(conversationMemoKey, memo) }()
	if clientSessionOf(c) != "" {
		return Conversation{}, ""
	}
	if _, ok := Label(c.GetHeader(LaunchHeader), MaxLaunchIDLength); ok {
		return Conversation{}, ""
	}
	if name := clientNameOf(c); name == nil || *name == "unknown" {
		return Conversation{}, ""
	}
	raw, ok := middlewares.RawBody(c)
	if !ok {
		return Conversation{}, ""
	}
	memo.conv = ConversationFromBody(raw)
	if memo.conv.MultiTurn {
		if key := sessionrouting.Default().Conversation(memo.conv.Digest); !key.IsZero() {
			memo.sessionID = ConversationSessionPrefix + key.Hex()[:conversationKeyHexLength]
		}
	}
	return memo.conv, memo.sessionID
}

func clientNameOf(c *gin.Context) *string {
	ua := c.GetHeader("User-Agent")
	var name *string
	if cn := c.GetHeader("X-Client-Name"); cn != "" {
		normalized := clientidentity.Normalize(cn)
		name = &normalized
	}
	if name == nil || *name == "unknown" {
		if derived := clientidentity.FromUserAgent(ua); derived != "unknown" {
			name = &derived
		}
	} else if reconciled := clientidentity.Reconcile(*name, ua); reconciled != *name {
		name = &reconciled
	}
	return name
}
