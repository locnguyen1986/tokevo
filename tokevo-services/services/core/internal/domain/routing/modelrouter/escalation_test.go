package modelrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func toolBody(script string) []byte {
	var msgs []map[string]any
	for i, step := range strings.Fields(script) {
		switch {
		case strings.HasPrefix(step, "ask"):
			msgs = append(msgs, map[string]any{"role": "user", "content": "please fix the build of service " + step})
			continue
		default:
			msgs = append(msgs, map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": fmt.Sprint(i)}}})
			var results []map[string]any
			for _, r := range step {
				results = append(results, map[string]any{"type": "tool_result", "is_error": r == 'x', "content": "out"})
			}
			results = append(results, map[string]any{"type": "text", "text": "<system-reminder>go on</system-reminder>"})
			msgs = append(msgs, map[string]any{"role": "user", "content": results})
		}
	}
	raw, _ := json.Marshal(map[string]any{"messages": msgs})
	return raw
}

func TestToolFailuresCountStepsOfEachTurn(t *testing.T) {
	for script, want := range map[string][]turnFailures{
		"ask x x x":             {{failed: 3, steps: 1}},
		"ask x x . x":           {{failed: 3}},
		"ask x x x . . x":       {{failed: 4, steps: 1}},
		"ask x x x x x x":       {{failed: 6, steps: 2}},
		"ask xxx xxx":           {{failed: 2}},
		"ask x x. x x":          {{failed: 3}},
		"ask x x ask2 x":        {{failed: 2}, {failed: 1}},
		"ask x x x ask2 . x":    {{failed: 3, steps: 1}, {failed: 1}},
		"ask":                   {{}},
		"ask x x x ask2 ask3 .": {{failed: 3, steps: 1}, {}, {}},
	} {
		require.Equal(t, want, toolFailures(DialectMessages, toolBody(script), 3), script)
	}
}

func TestToolFailuresReadTheOtherDialects(t *testing.T) {
	outputs := map[string]bool{
		"Error: no such file":                                                 true,
		"Traceback (most recent call last):\n  File":                          true,
		"Wall time: 0.1 seconds\nProcess exited with code 2\nOut":             true,
		`{"output":"boom","metadata":{"exit_code":1}}`:                        true,
		strings.Repeat("log line\n", 500) + "exit code: 101":                  true,
		"ok: 12 tests, errors: 0":                                             false,
		"Process exited with code 0\nOutput: errors are fine":                 false,
		strings.Repeat("a", 2000) + "exit code 1" + strings.Repeat("b", 2000): false,
		"": false,
	}
	for out, failed := range outputs {
		text, _ := json.Marshal(out)
		chat := fmt.Sprintf(`{"messages":[{"role":"user","content":"go"},{"role":"assistant","tool_calls":[]},{"role":"tool","content":%s}]}`, text)
		responses := fmt.Sprintf(`{"input":[{"role":"user","content":"go"},{"type":"function_call"},{"type":"function_call_output","output":%s}]}`, text)
		want := []turnFailures{{}}
		if failed {
			want[0].failed = 1
		}
		require.Equal(t, want, toolFailures(DialectChat, []byte(chat), 3), out)
		require.Equal(t, want, toolFailures(DialectResponses, []byte(responses), 3), out)
	}
	require.Empty(t, toolFailures(DialectResponses, []byte(`{"input":"text"}`), 3))
	require.False(t, mayHaveFailures(DialectMessages, []byte(`{"messages":[]}`)))
}

type fakeSpend struct {
	spend EscalationSpend
	err   error
	calls int
}

func (f *fakeSpend) EscalationSpend(context.Context, uint, uint, time.Time) (EscalationSpend, error) {
	f.calls++
	return f.spend, f.err
}

func escalatingRouter(e ToolFailureEscalation, tier string) *Router {
	p := validPolicy()
	p.EscalateOnToolFailures = &e
	p.StickyMinContextTokens = 1
	r, _ := newTestRouter(p, &fakeClassifier{answer: classified(tier, 0.9)}, resolverWith(allModels(p)...), nil)
	return r
}

func allModels(p *Policy) []string {
	var out []string
	for _, tier := range p.Tiers {
		out = append(out, tier.Models...)
	}
	return out
}

func TestRoute_RepeatedToolFailuresMoveTheTurnUp(t *testing.T) {
	r := escalatingRouter(ToolFailureEscalation{Failures: 3, MaxTurns: 1}, "fast")
	at := func(script string) *Decision {
		d, err := r.Route(context.Background(), Request{Subject: Subject{OrganizationID: 5}, Dialect: DialectMessages,
			Body: toolBody(script), Session: "s", EstimatedInputTokens: 100})
		require.NoError(t, err)
		return d
	}
	d := at("ask x x")
	require.Equal(t, 0, d.TierRank)
	require.Zero(t, d.ToolFailures)
	d = at("ask x x x")
	require.Equal(t, ReasonToolFailuresEscalated, d.Reason)
	require.Equal(t, 1, d.TierRank)
	require.Equal(t, "fast", d.ClassifiedTier)
	require.Equal(t, 3, d.ToolFailures)
	require.Equal(t, 1, at("ask x x x . .").TierRank, "the turn stays up after a success")
	require.Equal(t, 2, at("ask x x x x x x x x x x x x").TierRank)

	d = at("ask x x x ask2")
	require.Equal(t, 0, d.TierRank, "the next turn starts from its own tier, and is not kept on the stronger model")
	require.False(t, d.Sticky)
	d = at("ask x x x ask2 x x x")
	require.Equal(t, EscalationHeldTurns, d.EscalationHeld)
	require.Equal(t, 0, d.TierRank)
	require.Equal(t, ReasonClassified, d.Reason)

	d, err := escalatingRouter(ToolFailureEscalation{Failures: 3}, "frontier").Route(context.Background(),
		Request{Dialect: DialectMessages, Body: toolBody("ask x x x")})
	require.NoError(t, err)
	require.Equal(t, ReasonClassified, d.Reason, "already the strongest tier")
}

func TestRoute_ToolFailuresStopAtTheSpendShare(t *testing.T) {
	usd := func(v int64) decimal.Decimal { return decimal.NewFromInt(v) }
	for name, c := range map[string]struct {
		spend EscalationSpend
		err   error
		held  string
	}{
		"below":          {spend: EscalationSpend{Requests: 100, Total: usd(100), Escalated: usd(25)}},
		"above":          {spend: EscalationSpend{Requests: 100, Total: usd(100), Escalated: usd(26)}, held: EscalationHeldSpend},
		"too few":        {spend: EscalationSpend{Requests: 19, Total: usd(1), Escalated: usd(1)}},
		"cannot be read": {err: errors.New("down"), held: EscalationHeldSpendFailed},
	} {
		reader := &fakeSpend{spend: c.spend, err: c.err}
		r := escalatingRouter(ToolFailureEscalation{Failures: 2, MaxSpendShare: 0.25}, "fast").CapEscalationSpend(reader)
		for range 2 {
			d, err := r.Route(context.Background(), Request{Subject: Subject{OrganizationID: 5}, Dialect: DialectMessages, Body: toolBody("ask x x")})
			require.NoError(t, err, name)
			require.Equal(t, c.held, d.EscalationHeld, name)
			require.Equal(t, c.held == "", d.TierRank == 1, name)
		}
		require.Equal(t, 1, reader.calls, "the figure is kept for a minute")
	}
}

func TestPolicy_ToolFailureEscalationLimits(t *testing.T) {
	for _, bad := range []ToolFailureEscalation{{Failures: 1}, {Failures: 21}, {Failures: 3, MaxTurns: -1}, {Failures: 3, MaxSpendShare: 1.5}} {
		p := validPolicy()
		p.EscalateOnToolFailures = &bad
		require.ErrorContains(t, p.Validate(), "escalate_on_tool_failures", "%+v", bad)
	}
}
