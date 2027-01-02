package capture

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func full(r Rules) Decision {
	r, err := r.Normalize()
	if err != nil {
		panic(err)
	}
	s := DefaultSettings(1)
	s.Mode, s.Rules = ModeFull, r
	return Decide(true, s, false, "", false)
}

func TestTheRuleThatRecordsLeastWins(t *testing.T) {
	r := Rules{Rest: ModeMetadataOnly, Items: []Rule{
		{Record: ModeFull, Scope: Scope{APIKeyIDs: []string{"research"}}},
		{Record: ModeOff, Scope: Scope{Models: []string{"claude-haiku*"}}},
		{Record: ModeMetadataOnly, Scope: Scope{UserIDs: []string{"7"}, TeamIDs: []int64{3}}},
	}}
	for _, c := range []struct {
		name string
		call Call
		want Mode
	}{
		{"a key", Call{APIKeyID: "research", Models: []string{"gpt"}}, ModeFull},
		{"everything else", Call{APIKeyID: "other"}, ModeMetadataOnly},
		{"do not record beats record", Call{APIKeyID: "research", Models: []string{"tokevo/auto", "Claude-Haiku-5.5"}}, Mode("")},
		{"every condition of a rule has to hold", Call{APIKeyID: "research", UserID: "7", TeamID: 4}, ModeFull},
		{"both hold", Call{APIKeyID: "research", UserID: "7", TeamID: 3}, ModeMetadataOnly},
	} {
		d := ApplyRules(full(r), c.call)
		require.Equal(t, c.want, d.Mode, c.name)
		require.Equal(t, c.want == ModeMetadataOnly, d.ContentOmitted, c.name)
	}
}

func TestARuleNeverRecordsMoreThanTheMode(t *testing.T) {
	r := Rules{Items: []Rule{{Record: ModeFull, Scope: Scope{Tags: []string{"research"}}}}}
	d := full(r)
	d.Mode = ModeMetadataOnly
	require.Equal(t, ModeMetadataOnly, ApplyRules(d, Call{Tags: []string{"research"}}).Mode)
	require.False(t, ApplyRules(Decision{}, Call{Tags: []string{"research"}}).Capture)
}

func TestASampleKeepsWholeSessionsAndNotTheRules(t *testing.T) {
	r := Rules{SamplePercent: 10, Items: []Rule{{Record: ModeFull, Scope: Scope{Tags: []string{"research"}}}}}
	d, kept := full(r), 0
	for n := range 5000 {
		c := Call{Session: fmt.Sprintf("session-%d", n)}
		got := ApplyRules(d, c).Capture
		if got {
			kept++
		}
		require.Equal(t, got, ApplyRules(d, c).Capture)
		c.Tags = []string{"research"}
		require.True(t, ApplyRules(d, c).Capture)
	}
	require.InDelta(t, 500, kept, 90)
}

func TestRulesAreChecked(t *testing.T) {
	for name, r := range map[string]Rules{
		"no condition":   {Items: []Rule{{Record: ModeOff}}},
		"blank value":    {Items: []Rule{{Record: ModeOff, Scope: Scope{Models: []string{" "}}}}},
		"unknown record": {Items: []Rule{{Record: "some", Scope: Scope{Tags: []string{"a"}}}}},
		"star inside":    {Items: []Rule{{Record: ModeOff, Scope: Scope{Models: []string{"a*b"}}}}},
		"rest":           {Rest: "some"},
		"sample":         {SamplePercent: 101},
		"too many":       {Items: make([]Rule, maxRules+1)},
	} {
		_, err := r.Normalize()
		require.ErrorIs(t, err, ErrInvalid, name)
	}
	r, err := Rules{Items: []Rule{{Record: ModeOff, Scope: Scope{Tags: []string{"a", " a "}, TeamIDs: []int64{3, 1, 3}}}}}.Normalize()
	require.NoError(t, err)
	require.Equal(t, Scope{Tags: []string{"a"}, TeamIDs: []int64{1, 3}}, r.Items[0].Scope)
	require.Equal(t, 100, r.SamplePercent)
}

func TestTheSmallerStorageLimitApplies(t *testing.T) {
	s := &Service{cfg: Config{PlatformQuotaBytes: 1000}}
	for _, c := range []struct {
		own, used int64
		org       bool
		limit     int64
		state     string
	}{
		{0, 500, false, 1000, StorageOK}, {0, 950, false, 1000, StorageNear}, {0, 1000, false, 1000, StorageFull},
		{200, 200, false, 200, StorageFull}, {5000, 1000, false, 1000, StorageFull},
		{0, 9000, true, 0, StorageOK}, {5000, 4600, true, 5000, StorageNear},
	} {
		got := s.StorageOf(Settings{StorageLimitBytes: c.own, StorageUsedBytes: c.used}, c.org)
		require.Equal(t, Storage{UsedBytes: c.used, LimitBytes: c.limit, State: c.state}, got)
	}
}
