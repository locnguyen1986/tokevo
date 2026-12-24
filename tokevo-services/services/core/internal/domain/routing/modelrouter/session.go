package modelrouter

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	sessionMemorySize   = 16384
	sessionMemoryPerOrg = 1024
	sessionMemoryTTL    = 2 * time.Hour
	correctionThreshold = 0.5
	minFirstTurnRunes   = 24
)

type sessionTurn struct {
	turn          string
	model         string
	tier          string
	rank          int
	policyScope   string
	policyVersion int
	escalated     bool
}

type sessionEntry struct {
	last   sessionTurn
	before *sessionTurn
}

type sessionRef struct {
	key   string
	turn  string
	group string
}

type sessionKey struct {
	group string
	key   string
}

type sessionMemory struct {
	entries *ttlCache[sessionKey, sessionEntry]
}

func newSessionMemory(now func() time.Time) *sessionMemory {
	return &sessionMemory{entries: newGroupedTTLCache[sessionKey, sessionEntry](sessionMemorySize, sessionMemoryPerOrg, sessionMemoryTTL, now, func(key sessionKey) string { return key.group })}
}

func refOf(s Subject, session string, turns []string) sessionRef {
	if session == "" && (len(turns) == 0 || utf8.RuneCountInString(strings.TrimSpace(turns[0])) < minFirstTurnRunes) {
		return sessionRef{}
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d|%d|%s|", s.OrganizationID, s.UserID, s.APIKeyID)
	if session != "" {
		fmt.Fprintf(h, "session|%s", session)
	} else {
		fmt.Fprintf(h, "first|%s", turns[0])
	}
	group := fmt.Sprintf("org:%d", s.OrganizationID)
	if s.OrganizationID == 0 {
		group = fmt.Sprintf("caller:%d:%s", s.UserID, s.APIKeyID)
	}
	ref := sessionRef{key: hex.EncodeToString(h.Sum(nil)), group: group}
	if len(turns) > 0 {
		last := sha256.Sum256([]byte(turns[len(turns)-1]))
		ref.turn = fmt.Sprintf("%d|%s", len(turns), hex.EncodeToString(last[:8]))
	}
	return ref
}

func (m *sessionMemory) previous(ref sessionRef) *sessionTurn {
	if m == nil || ref.key == "" {
		return nil
	}
	e, ok := m.entries.get(sessionKey{group: ref.group, key: ref.key})
	if !ok {
		return nil
	}
	if e.last.turn == ref.turn {
		return e.before
	}
	last := e.last
	return &last
}

func (m *sessionMemory) record(ref sessionRef, t sessionTurn) {
	if m == nil || ref.key == "" {
		return
	}
	t.turn = ref.turn
	key := sessionKey{group: ref.group, key: ref.key}
	e, ok := m.entries.get(key)
	switch {
	case !ok:
		e = sessionEntry{last: t}
	case e.last.turn == ref.turn:
		e.last = t
	default:
		prev := e.last
		e = sessionEntry{last: t, before: &prev}
	}
	m.entries.put(key, e)
}
