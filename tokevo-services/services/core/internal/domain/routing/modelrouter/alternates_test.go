package modelrouter

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func alternatePolicy() *Policy {
	p := validPolicy()
	p.Tiers = []Tier{
		{Name: "fast", Description: "easy", Models: []string{"m/f1", "m/f2"}},
		{Name: "balanced", Description: "medium", Models: []string{"m/b1"}},
		{Name: "frontier", Description: "hard", Models: []string{"m/x1"}},
	}
	p.FallbackTier = "frontier"
	return p
}

func modelsOf(alts []Alternate) []string {
	out := []string{}
	for _, a := range alts {
		out = append(out, a.Model)
	}
	return out
}

func TestRoute_AlternatesFollowTheCandidateWalk(t *testing.T) {
	for name, tc := range map[string]struct {
		choice   string
		servable []string
		want     []string
	}{
		"same tier first, then stronger":    {"fast", []string{"m/f1", "m/f2", "m/b1", "m/x1"}, []string{"m/f2", "m/b1"}},
		"skips what cannot serve":           {"fast", []string{"m/f1", "m/x1"}, []string{"m/x1"}},
		"the strongest tier goes down":      {"frontier", []string{"m/f1", "m/f2", "m/b1", "m/x1"}, []string{"m/b1", "m/f1"}},
		"nothing else serves: no alternate": {"fast", []string{"m/f1"}, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := newTestRouter(alternatePolicy(), &fakeClassifier{answer: classified(tc.choice, 0.9)}, resolverWith(tc.servable...), nil)
			d, err := route(t, r, chatBody("hi"))
			require.NoError(t, err)
			require.Equal(t, tc.want, modelsOf(d.Alternates()))
		})
	}
}

func TestRoute_PreviewsAndContinuationsHaveNoAlternates(t *testing.T) {
	r, _ := newTestRouter(alternatePolicy(), &fakeClassifier{answer: classified("fast", 0.9)}, resolverWith("m/f1", "m/f2"), nil)
	d, err := r.Preview(context.Background(), alternatePolicy(), Request{Dialect: DialectChat, Body: chatBody("hi")})
	require.NoError(t, err)
	require.Empty(t, d.Alternates())
	d, err = r.Route(context.Background(), Request{Dialect: DialectChat, Body: chatBody("hi"), Continuation: &Continuation{Model: "m/f1"}})
	require.NoError(t, err)
	require.Empty(t, d.Alternates())
}

func TestUseAlternate_TheSessionRemembersTheModelThatAnswered(t *testing.T) {
	r, _ := newTestRouter(alternatePolicy(), &fakeClassifier{answer: classified("fast", 0.9)}, resolverWith("m/f1", "m/f2", "m/b1"), nil)
	req := Request{Subject: Subject{OrganizationID: 7}, Dialect: DialectChat, Session: "s1", Body: conversation("first question")}
	d, err := r.Route(context.Background(), req)
	require.NoError(t, err)
	served := d.UseAlternate(1)
	require.Equal(t, "m/b1", served.Model)
	require.Equal(t, []string{"m/f1", "m/f2"}, served.FallbackFrom)
	require.Equal(t, "m/f1", d.Model, "the first attempt's own record is untouched")

	req.Body = conversation("first question", "second question")
	next, err := r.Route(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, "m/b1", next.PreviousModel)
}
