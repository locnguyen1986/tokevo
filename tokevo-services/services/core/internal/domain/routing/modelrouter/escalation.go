package modelrouter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

const (
	DefaultToolFailures       = 3
	DefaultEscalatedTurns     = 5
	DefaultEscalatedShare     = 0.25
	MinToolFailures           = 2
	MaxToolFailures           = 20
	MaxEscalatedTurns         = 100
	escalationSpendWindow     = 24 * time.Hour
	escalationSpendMinSample  = 20
	escalationSpendCacheTTL   = time.Minute
	escalationSpendTimeout    = 2 * time.Second
	failureTextRunes          = 400
	EscalationHeldTurns       = "max_turns"
	EscalationHeldSpend       = "max_spend_share"
	EscalationHeldSpendFailed = "spend_unknown"
)

// ToolFailureEscalation moves a turn one tier up each time Failures tool steps
// in a row have failed in it.
type ToolFailureEscalation struct {
	Failures int `json:"failures" example:"3"`
	// MaxTurns caps the turns of one conversation that move up; 0 is no cap.
	MaxTurns int `json:"max_turns" example:"5"`
	// MaxSpendShare caps the share of the organization's tokevo/auto spend of
	// the last 24 hours that moved-up requests may take; 0 is no cap.
	MaxSpendShare float64 `json:"max_spend_share" example:"0.25"`
}

func (e *ToolFailureEscalation) validate() error {
	switch {
	case e == nil:
		return nil
	case e.Failures < MinToolFailures || e.Failures > MaxToolFailures:
		return invalid("escalate_on_tool_failures.failures must be between %d and %d", MinToolFailures, MaxToolFailures)
	case e.MaxTurns < 0 || e.MaxTurns > MaxEscalatedTurns:
		return invalid("escalate_on_tool_failures.max_turns must be between 0 (no cap) and %d", MaxEscalatedTurns)
	case e.MaxSpendShare < 0 || e.MaxSpendShare > 1:
		return invalid("escalate_on_tool_failures.max_spend_share must be between 0 (no cap) and 1")
	}
	return nil
}

type EscalationSpend struct {
	Requests  int64
	Total     decimal.Decimal
	Escalated decimal.Decimal
}

type EscalationSpendReader interface {
	EscalationSpend(ctx context.Context, organizationID, userID uint, since time.Time) (EscalationSpend, error)
}

func (r *Router) CapEscalationSpend(reader EscalationSpendReader) *Router {
	r.spend = reader
	return r
}

func (r *Router) escalateToolFailures(ctx context.Context, policy *Policy, req Request, start int, d *Decision) int {
	rule := policy.EscalateOnToolFailures
	if rule == nil {
		return start
	}
	if req.ToolFailures == 0 && !mayHaveFailures(req.Dialect, req.Body) {
		return start
	}
	turns := toolFailures(req.Dialect, req.Body, rule.Failures)
	if req.ToolFailures > 0 {
		turns = []turnFailures{{failed: req.ToolFailures, steps: req.ToolFailures / rule.Failures}}
	}
	if len(turns) == 0 {
		return start
	}
	current := turns[len(turns)-1]
	target := min(start+current.steps, len(policy.Tiers)-1)
	if target <= start {
		return start
	}
	d.ToolFailures = current.failed
	moved := 0
	for _, t := range turns {
		if t.steps > 0 {
			moved++
		}
	}
	if rule.MaxTurns > 0 && moved > rule.MaxTurns {
		d.EscalationHeld = EscalationHeldTurns
		return start
	}
	if held := r.escalationSpendHeld(ctx, req.Subject, rule.MaxSpendShare); held != "" {
		d.EscalationHeld = held
		return start
	}
	d.Reason = ReasonToolFailuresEscalated
	return target
}

func (r *Router) escalationSpendHeld(ctx context.Context, s Subject, share float64) string {
	if share <= 0 || r.spend == nil || (s.OrganizationID == 0 && s.UserID == 0) {
		return ""
	}
	key := fmt.Sprintf("org:%d", s.OrganizationID)
	if s.OrganizationID == 0 {
		key = fmt.Sprintf("user:%d", s.UserID)
	}
	spent, ok := r.spendCache.get(key)
	if !ok {
		ctx, cancel := context.WithTimeout(ctx, escalationSpendTimeout)
		defer cancel()
		read, err := r.spend.EscalationSpend(ctx, s.OrganizationID, s.UserID, r.now().Add(-escalationSpendWindow))
		spent = cachedSpend{EscalationSpend: read, failed: err != nil}
		r.spendCache.put(key, spent)
	}
	switch {
	case spent.failed:
		return EscalationHeldSpendFailed
	case spent.Requests < escalationSpendMinSample:
		return ""
	case spent.Escalated.GreaterThan(spent.Total.Mul(decimal.NewFromFloat(share))):
		return EscalationHeldSpend
	}
	return ""
}

type cachedSpend struct {
	EscalationSpend
	failed bool
}

type turnFailures struct {
	failed int
	steps  int
}

type toolLog struct {
	threshold int
	turns     []turnFailures
	inStep    bool
	succeeded bool
	streak    int
}

func (l *toolLog) result(failed bool) {
	if len(l.turns) == 0 {
		l.turns = []turnFailures{{}}
	}
	l.inStep = true
	l.succeeded = l.succeeded || !failed
}

func (l *toolLog) endStep() {
	if !l.inStep {
		return
	}
	failed := !l.succeeded
	l.inStep, l.succeeded = false, false
	if !failed {
		l.streak = 0
		return
	}
	turn := &l.turns[len(l.turns)-1]
	turn.failed++
	l.streak++
	if l.streak == l.threshold {
		turn.steps++
		l.streak = 0
	}
}

func (l *toolLog) human() {
	l.endStep()
	l.streak = 0
	l.turns = append(l.turns, turnFailures{})
}

func mayHaveFailures(dialect Dialect, body []byte) bool {
	switch dialect {
	case DialectMessages:
		return bytes.Contains(body, []byte(`"is_error"`))
	case DialectResponses:
		return bytes.Contains(body, []byte(`_call_output"`))
	default:
		return bytes.Contains(body, []byte(`"tool"`))
	}
}

func toolFailures(dialect Dialect, body []byte, threshold int) []turnFailures {
	log := &toolLog{threshold: threshold}
	if dialect == DialectResponses {
		var req struct {
			Input []toolItem `json:"input"`
		}
		if json.Unmarshal(body, &req) != nil {
			return nil
		}
		for _, it := range req.Input {
			log.item(it)
		}
	} else {
		var req struct {
			Messages []toolItem `json:"messages"`
		}
		if json.Unmarshal(body, &req) != nil {
			return nil
		}
		for _, it := range req.Messages {
			log.item(it)
		}
	}
	log.endStep()
	return log.turns
}

type toolItem struct {
	Role    string          `json:"role"`
	Type    string          `json:"type"`
	Content json.RawMessage `json:"content"`
	Output  json.RawMessage `json:"output"`
}

func (l *toolLog) item(it toolItem) {
	switch {
	case it.Role == "tool":
		l.result(failureText(contentText(it.Content)))
		return
	case strings.HasSuffix(it.Type, "_call_output"):
		l.result(failureText(outputText(it.Output)))
		return
	}
	var blocks []struct {
		Type    string `json:"type"`
		IsError bool   `json:"is_error"`
	}
	user := strings.EqualFold(it.Role, "user")
	if user && json.Unmarshal(it.Content, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "tool_result" {
				l.result(b.IsError)
			}
		}
	}
	l.endStep()
	if user && humanText(contentText(it.Content)) != "" {
		l.human()
	}
}

func outputText(output json.RawMessage) string {
	if text := contentText(output); text != "" {
		return text
	}
	return string(output)
}

var (
	failureStart = regexp.MustCompile(`(?i)^\s*(error\b|<error>|traceback \(most recent call last\)|command failed)`)
	failureExit  = regexp.MustCompile(`(?i)(exited with code|exit code|"exit_code")"?\s*:?\s*-?[1-9]`)
)

func failureText(text string) bool {
	if failureStart.MatchString(text) {
		return true
	}
	if utf8.RuneCountInString(text) > 2*failureTextRunes {
		r := []rune(text)
		return failureExit.MatchString(string(r[:failureTextRunes])) || failureExit.MatchString(string(r[len(r)-failureTextRunes:]))
	}
	return failureExit.MatchString(text)
}
