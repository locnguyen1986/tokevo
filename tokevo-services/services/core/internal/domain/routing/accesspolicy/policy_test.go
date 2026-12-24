package accesspolicy

import "testing"

func allow(kind ScopeKind, models ...string) Policy {
	return Policy{ScopeKind: kind, AllowedModels: models, EnforcementMode: ModeBlock}
}

func TestIntersectionNarrowsNeverWidens(t *testing.T) {
	set := NewSet(
		allow(ScopePlatform, "claude-opus-5", "claude-sonnet-5"),
		allow(ScopeOrg, "claude-sonnet-5"),
	)
	if d := set.AllowsModel("claude-sonnet-5", "anthropic"); !d.Allowed {
		t.Error("a model both levels permit must survive")
	}
	if d := set.AllowsModel("claude-opus-5", "anthropic"); d.Allowed {
		t.Error("the org's narrower list must win over the platform's")
	}

	widening := NewSet(
		allow(ScopePlatform, "claude-sonnet-5"),
		allow(ScopeAPIKey, "claude-opus-5", "claude-sonnet-5"),
	)
	if d := widening.AllowsModel("claude-opus-5", "anthropic"); d.Allowed {
		t.Error("a key policy must not widen past the platform ceiling")
	}
}

func TestEmptyMeansAll(t *testing.T) {
	set := NewSet(
		Policy{ScopeKind: ScopePlatform, EnforcementMode: ModeBlock},
		allow(ScopeTeam, "claude-opus-5"),
	)
	if d := set.AllowsModel("claude-opus-5", "anthropic"); !d.Allowed {
		t.Error("an empty platform list must not restrict anything")
	}
	if d := set.AllowsModel("gpt-5.5", "openai"); d.Allowed {
		t.Error("the team's list must still apply")
	}
	if d := NewSet().AllowsModel("anything", "anyone"); !d.Allowed {
		t.Error("no policies at all means no restriction")
	}
}

func TestProvidersComposeIndependently(t *testing.T) {
	set := NewSet(Policy{
		ScopeKind:        ScopeOrg,
		AllowedProviders: []string{"anthropic"},
		EnforcementMode:  ModeBlock,
	})
	if d := set.AllowsModel("claude-opus-5", "anthropic"); !d.Allowed {
		t.Error("permitted provider must pass")
	}
	if d := set.AllowsModel("claude-opus-5", "bedrock"); d.Allowed {
		t.Error("a disallowed provider must refuse even for an allowed model")
	}
}

func TestBlockBeatsObserveRegardlessOfOrder(t *testing.T) {
	set := NewSet(
		Policy{ScopeKind: ScopePlatform, AllowedModels: []string{"a"}, EnforcementMode: ModeObserve},
		Policy{ScopeKind: ScopeTeam, AllowedModels: []string{"c"}, EnforcementMode: ModeBlock},
	)
	d := set.AllowsModel("b", "p")
	if d.Allowed {
		t.Fatal("expected refusal")
	}
	if !d.Enforced {
		t.Error("a block policy anywhere in the set must enforce, even behind a wider observe policy")
	}
	if d.Reason != ScopeTeam {
		t.Errorf("reason = %q, want team (the level that blocks)", d.Reason)
	}
	if got := set.FilterModels([]Candidate{{ModelPublicID: "b", ProviderPublicID: "p"}}); len(got) != 0 {
		t.Errorf("blocked candidate survived FilterModels: %+v", got)
	}

	observeOnly := NewSet(
		Policy{ScopeKind: ScopePlatform, AllowedModels: []string{"a"}, EnforcementMode: ModeObserve},
		Policy{ScopeKind: ScopeTeam, AllowedModels: []string{"a", "b"}, EnforcementMode: ModeObserve},
	)
	if d := observeOnly.AllowsModel("b", "p"); d.Enforced {
		t.Error("observe-only refusals must not enforce")
	}
}

func TestRefusalNamesTheRefusingLevel(t *testing.T) {
	set := NewSet(
		allow(ScopePlatform, "a", "b"),
		allow(ScopeTeam, "a"),
	)
	d := set.AllowsModel("b", "p")
	if d.Allowed {
		t.Fatal("expected refusal")
	}
	if d.Reason != ScopeTeam {
		t.Errorf("reason = %q, want team (the level that actually refused)", d.Reason)
	}
}

func TestObserveModeDoesNotEnforce(t *testing.T) {
	set := NewSet(Policy{
		ScopeKind:       ScopeOrg,
		AllowedModels:   []string{"claude-opus-5"},
		EnforcementMode: ModeObserve,
	})
	d := set.AllowsModel("gpt-5.5", "openai")
	if d.Allowed {
		t.Error("the decision must still record a refusal")
	}
	if d.Enforced {
		t.Error("observe mode must not enforce")
	}
}

func TestFilterModelsDropsDisallowedCandidates(t *testing.T) {
	set := NewSet(allow(ScopeTeam, "claude-opus-5"))
	got := set.FilterModels([]Candidate{
		{ModelPublicID: "claude-opus-5", ProviderPublicID: "anthropic"},
		{ModelPublicID: "gpt-5.5", ProviderPublicID: "openai"},
		{ModelPublicID: "claude-fable-5", ProviderPublicID: "anthropic"},
	})
	if len(got) != 1 || got[0].ModelPublicID != "claude-opus-5" {
		t.Fatalf("filtered candidates = %+v, want only claude-opus-5", got)
	}

	observing := NewSet(Policy{
		ScopeKind: ScopeTeam, AllowedModels: []string{"claude-opus-5"},
		EnforcementMode: ModeObserve,
	})
	if got := observing.FilterModels([]Candidate{
		{ModelPublicID: "gpt-5.5", ProviderPublicID: "openai"},
	}); len(got) != 1 {
		t.Errorf("observe mode must not filter candidates, got %d", len(got))
	}
}

func TestUnknownEnforcementModeFailsClosed(t *testing.T) {
	for _, mode := range []EnforcementMode{"", "dry-run", "warn", "BLOCK"} {
		t.Run(string(mode), func(t *testing.T) {
			set := NewSet(Policy{
				ScopeKind:       ScopeOrg,
				AllowedModels:   []string{"claude-opus-5"},
				EnforcementMode: mode,
			})
			d := set.AllowsModel("gpt-4o", "openai")
			if d.Allowed {
				t.Fatalf("mode %q: allowed a model outside the allowlist", mode)
			}
			if !d.Enforced {
				t.Fatalf("mode %q: refusal not enforced — degraded to observe", mode)
			}
		})
	}
}
