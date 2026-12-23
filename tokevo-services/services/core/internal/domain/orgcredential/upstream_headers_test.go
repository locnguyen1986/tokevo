package orgcredential

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCreateProbesWithTheKeysHeadersAndRoutesWithThem(t *testing.T) {
	svc, repo := newTestService(t)
	p := svc.prober.(fakeProber)
	p.needHeader = "Anthropic-Workspace-Id"
	svc.prober = p
	ctx := context.Background()

	// Without the header the upstream refuses the probe, so the key is refused.
	if _, err := svc.Create(ctx, org, nil, CreateInput{Kind: KindAnthropic, Alias: "ws", APIKey: "good-key-ws-0001"}); !errors.Is(err, ErrKeyRejected) {
		t.Fatalf("a key whose upstream needs the header must be refused without it: %v", err)
	}
	d, err := svc.Create(ctx, org, nil, CreateInput{Kind: KindAnthropic, Alias: "ws", APIKey: "good-key-ws-0001",
		UpstreamHeaders: map[string]string{"anthropic-workspace-id": "wrkspc_42"}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Credential.UpstreamHeaders["Anthropic-Workspace-Id"] != "wrkspc_42" {
		t.Fatalf("stored headers: %v", d.Credential.UpstreamHeaders)
	}
	r, err := svc.Route(ctx, RouteRequest{OrgID: org, Model: "anthropic/claude-sonnet-5", Dialect: DialectMessages})
	if err != nil || r == nil {
		t.Fatalf("route: %v %v", r, err)
	}
	cred := r.Credential()
	if cred.Headers["Anthropic-Workspace-Id"] != "wrkspc_42" {
		t.Fatalf("the forward's credential must carry the key's headers: %v", cred.Headers)
	}
	cred.Headers["Anthropic-Workspace-Id"] = "mutated"
	if r.Credential().Headers["Anthropic-Workspace-Id"] != "wrkspc_42" {
		t.Fatal("a request's credential must not alias the route's headers")
	}
	if p := r.Provider(); len(p.UpstreamHeaders) != 0 {
		t.Fatalf("the synthetic provider must not carry headers; the credential does: %v", p.UpstreamHeaders)
	}
	_ = repo
}

func TestUpdateReplacesAndClearsHeadersAndLogsNamesOnly(t *testing.T) {
	svc, repo := newTestService(t)
	ctx := context.Background()
	d, err := svc.Create(ctx, org, nil, CreateInput{Kind: KindAnthropic, Alias: "x", APIKey: "good-key-upd-001"})
	if err != nil {
		t.Fatal(err)
	}
	id := d.Credential.PublicID
	set := map[string]string{"Anthropic-Workspace-Id": "wrkspc_secretish"}
	d, err = svc.Update(ctx, org, nil, id, UpdateInput{UpstreamHeaders: &set})
	if err != nil {
		t.Fatal(err)
	}
	if d.Credential.UpstreamHeaders["Anthropic-Workspace-Id"] != "wrkspc_secretish" {
		t.Fatalf("updated: %v", d.Credential.UpstreamHeaders)
	}
	for _, e := range repo.events {
		if strings.Contains(e.Detail, "wrkspc_secretish") {
			t.Fatalf("an event must name headers, never carry a value: %q", e.Detail)
		}
	}
	bad := map[string]string{"X-Api-Key": "sk-other"}
	var in *InputError
	if _, err := svc.Update(ctx, org, nil, id, UpdateInput{UpstreamHeaders: &bad}); !errors.As(err, &in) {
		t.Fatalf("an auth header must be refused as an input error: %v", err)
	}
	empty := map[string]string{}
	d, err = svc.Update(ctx, org, nil, id, UpdateInput{UpstreamHeaders: &empty})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Credential.UpstreamHeaders) != 0 {
		t.Fatalf("{} clears the set: %v", d.Credential.UpstreamHeaders)
	}
	// An update that does not mention headers keeps them.
	if _, err := svc.Update(ctx, org, nil, id, UpdateInput{UpstreamHeaders: &set}); err != nil {
		t.Fatal(err)
	}
	alias := "renamed"
	d, err = svc.Update(ctx, org, nil, id, UpdateInput{Alias: &alias})
	if err != nil || d.Credential.UpstreamHeaders["Anthropic-Workspace-Id"] != "wrkspc_secretish" {
		t.Fatalf("a rename must keep the headers: %v %v", d.Credential.UpstreamHeaders, err)
	}
}

func TestDiscoverRefusesInvalidHeaders(t *testing.T) {
	svc, _ := newTestService(t)
	_, err := svc.Discover(context.Background(), org, KindAnthropic, "good-key-disc-01", map[string]string{"Host": "evil.example"})
	var in *InputError
	if !errors.As(err, &in) {
		t.Fatalf("want an input error, got %v", err)
	}
}
