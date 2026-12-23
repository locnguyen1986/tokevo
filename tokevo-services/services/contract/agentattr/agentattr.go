package agentattr

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

type Type string

const (
	TypeClaudeCode Type = "claude_code"
	TypeCodex      Type = "codex"
	TypeOpenCode   Type = "opencode"
	TypeCustom     Type = "custom"
)

const MaxLabelRunes = 60

const Unassigned = "none"

const customIdentityHexLen = 16

var (
	ErrInvalidType     = errors.New("agent_type must be one of claude_code, codex, opencode, custom")
	ErrLabelRequired   = errors.New("agent_label is required for a custom agent")
	ErrLabelNotAllowed = errors.New("agent_label is only accepted with agent_type custom")
	ErrLabelInvalid    = errors.New("agent_label must be 1-60 printable characters")
)

var identityShape = regexp.MustCompile(`^(claude_code|codex|opencode|custom:[0-9a-f]{16})$`)

func BuiltinTypes() []Type {
	return []Type{TypeClaudeCode, TypeCodex, TypeOpenCode}
}

func ParseType(raw string) (Type, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch Type(v) {
	case "":
		return "", true
	case TypeClaudeCode, TypeCodex, TypeOpenCode, TypeCustom:
		return Type(v), true
	}
	return "", false
}

func DisplayName(t Type, label string) string {
	switch t {
	case TypeClaudeCode:
		return "Claude Code"
	case TypeCodex:
		return "Codex"
	case TypeOpenCode:
		return "OpenCode"
	case TypeCustom:
		return label
	}
	return ""
}

func NormalizeLabel(raw string) (string, error) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return "", ErrLabelRequired
	}
	label := strings.Join(fields, " ")
	if utf8.RuneCountInString(label) > MaxLabelRunes {
		return "", ErrLabelInvalid
	}
	for _, r := range label {
		if unicode.IsControl(r) || !utf8.ValidRune(r) {
			return "", ErrLabelInvalid
		}
	}
	return label, nil
}

func Normalize(rawType, rawLabel string) (Type, string, string, error) {
	t, ok := ParseType(rawType)
	if !ok {
		return "", "", "", ErrInvalidType
	}
	if t == "" {
		if strings.TrimSpace(rawLabel) != "" {
			return "", "", "", ErrLabelNotAllowed
		}
		return "", "", "", nil
	}
	if t != TypeCustom {
		if strings.TrimSpace(rawLabel) != "" {
			return "", "", "", ErrLabelNotAllowed
		}
		return t, "", Identity(t, ""), nil
	}
	label, err := NormalizeLabel(rawLabel)
	if err != nil {
		return "", "", "", err
	}
	return t, label, Identity(t, label), nil
}

func Identity(t Type, label string) string {
	switch t {
	case "":
		return ""
	case TypeCustom:
		folded := strings.ToLower(norm.NFKC.String(strings.Join(strings.Fields(label), " ")))
		sum := sha256.Sum256([]byte(folded))
		return "custom:" + hex.EncodeToString(sum[:])[:customIdentityHexLen]
	default:
		return string(t)
	}
}

func ValidIdentity(s string) bool {
	return identityShape.MatchString(s)
}

func TypeOfIdentity(id string) Type {
	if !ValidIdentity(id) {
		return ""
	}
	if strings.HasPrefix(id, "custom:") {
		return TypeCustom
	}
	return Type(id)
}
