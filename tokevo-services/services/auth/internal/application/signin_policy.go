package application

import (
	"context"
	"sync"
	"time"
)

type SignInSwitches struct {
	Password   bool `json:"password"`
	EmailCode  bool `json:"email_code"`
	SelfSignup bool `json:"self_signup"`

	AdminSecondFactor bool `json:"admin_second_factor"`
}

func (s SignInSwitches) Get(key string) bool {
	switch key {
	case "password":
		return s.Password
	case "email_code":
		return s.EmailCode
	case "self_signup":
		return s.SelfSignup
	case "admin_second_factor":
		return s.AdminSecondFactor
	}
	return false
}

type SignInOverrideSource interface {
	ListSignInOverrides(ctx context.Context) (map[string]bool, error)
}

type SignInSwitchReader interface {
	Effective(ctx context.Context) SignInSwitches
}

type SignInPolicy struct {
	source   SignInOverrideSource
	defaults SignInSwitches
	capable  SignInSwitches
	reasons  map[string]string
	ttl      time.Duration
	now      func() time.Time

	mu        sync.Mutex
	overrides map[string]bool
	fetched   time.Time
	loaded    bool
}

func NewSignInPolicy(source SignInOverrideSource, defaults, capable SignInSwitches, ttl time.Duration) *SignInPolicy {
	if ttl <= 0 {
		ttl = 5 * time.Second
	}
	return &SignInPolicy{source: source, defaults: defaults, capable: capable, ttl: ttl, now: time.Now}
}

func (p *SignInPolicy) SetReasons(reasons map[string]string) {
	if p != nil {
		p.reasons = reasons
	}
}

type SignInState struct {
	Effective     SignInSwitches    `json:"effective"`
	Capable       SignInSwitches    `json:"capable"`
	Defaults      SignInSwitches    `json:"defaults"`
	Overrides     map[string]bool   `json:"overrides"`
	NotConfigured map[string]string `json:"not_configured"`
}

func (p *SignInPolicy) State(ctx context.Context) SignInState {
	overrides := p.currentOverrides(ctx)
	return SignInState{
		Effective: p.resolve(overrides),
		Capable:   p.capable,
		Defaults:  p.defaults,
		Overrides: overrides,
		NotConfigured: func() map[string]string {
			out := map[string]string{}
			for _, key := range []string{"password", "email_code", "self_signup", "admin_second_factor"} {
				if !p.capable.Get(key) && p.reasons[key] != "" {
					out[key] = p.reasons[key]
				}
			}
			return out
		}(),
	}
}

func (p *SignInPolicy) Effective(ctx context.Context) SignInSwitches {
	if p == nil {
		return SignInSwitches{}
	}
	return p.resolve(p.currentOverrides(ctx))
}

func (p *SignInPolicy) Capable() SignInSwitches {
	if p == nil {
		return SignInSwitches{}
	}
	return p.capable
}

func (p *SignInPolicy) Invalidate() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.fetched = time.Time{}
	p.mu.Unlock()
}

func (p *SignInPolicy) resolve(overrides map[string]bool) SignInSwitches {
	pick := func(key string, def, capable bool) bool {
		if !capable {
			return false
		}
		if v, ok := overrides[key]; ok {
			return v
		}
		return def
	}
	return SignInSwitches{
		Password:   pick("password", p.defaults.Password, p.capable.Password),
		EmailCode:  pick("email_code", p.defaults.EmailCode, p.capable.EmailCode),
		SelfSignup: pick("self_signup", p.defaults.SelfSignup, p.capable.SelfSignup),

		AdminSecondFactor: pick("admin_second_factor", p.defaults.AdminSecondFactor, p.capable.AdminSecondFactor),
	}
}

func (p *SignInPolicy) currentOverrides(ctx context.Context) map[string]bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.loaded && p.now().Sub(p.fetched) < p.ttl {
		return copyOverrides(p.overrides)
	}
	if p.source != nil {
		if fresh, err := p.source.ListSignInOverrides(ctx); err == nil {
			p.overrides, p.loaded, p.fetched = fresh, true, p.now()
			return copyOverrides(fresh)
		}
	}
	return copyOverrides(p.overrides)
}

func copyOverrides(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
