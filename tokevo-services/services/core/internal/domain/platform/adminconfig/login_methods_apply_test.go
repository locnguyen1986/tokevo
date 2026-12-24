package adminconfig

import (
	"reflect"
	"testing"

	"tokevo/core/internal/config"
)

func TestLoginMethodsApplyUsesTheBootParser(t *testing.T) {
	cfg := &config.Config{LoginMethods: []string{"google"}}
	applyToConfig(cfg, "LOGIN_METHODS", " Microsoft ,google,MICROSOFT")
	if want := []string{"microsoft", "google"}; !reflect.DeepEqual(cfg.LoginMethods, want) {
		t.Fatalf("LoginMethods = %q, want %q", cfg.LoginMethods, want)
	}
	applyToConfig(cfg, "LOGIN_METHODS", "none")
	if want := []string{"none"}; !reflect.DeepEqual(cfg.LoginMethods, want) {
		t.Fatalf("LoginMethods = %q, want %q", cfg.LoginMethods, want)
	}
}

func TestLoginMethodsApplyIgnoresAValueBootWouldRefuse(t *testing.T) {
	cfg := &config.Config{LoginMethods: []string{"google"}}
	applyToConfig(cfg, "LOGIN_METHODS", "google,saml")
	if want := []string{"google"}; !reflect.DeepEqual(cfg.LoginMethods, want) {
		t.Fatalf("an unusable stored value must leave the list alone, got %q", cfg.LoginMethods)
	}
}
