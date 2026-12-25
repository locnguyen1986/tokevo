package signinsettings

import (
	"context"
	"fmt"
)

const AdminSecondFactor = "admin_second_factor"

type Switches struct {
	Password   bool `json:"password"`
	EmailCode  bool `json:"email_code"`
	SelfSignup bool `json:"self_signup"`

	AdminSecondFactor bool `json:"admin_second_factor"`
}

func (s Switches) Get(key string) bool {
	switch key {
	case "password":
		return s.Password
	case "email_code":
		return s.EmailCode
	case "self_signup":
		return s.SelfSignup
	case AdminSecondFactor:
		return s.AdminSecondFactor
	}
	return false
}

type State struct {
	Effective     Switches          `json:"effective"`
	Capable       Switches          `json:"capable"`
	Defaults      Switches          `json:"defaults"`
	Overrides     map[string]bool   `json:"overrides"`
	NotConfigured map[string]string `json:"not_configured"`
}

type Error struct {
	Status  int
	Code    string
	Message string
	Reason  string
}

func (e *Error) Error() string {
	return fmt.Sprintf("auth sign-in settings: %d %s: %s", e.Status, e.Code, e.Message)
}

type Client interface {
	Get(ctx context.Context) (State, error)
	Put(ctx context.Context, settings map[string]bool, updatedBy string) (State, error)
	Reset(ctx context.Context, keys ...string) (State, error)
}
