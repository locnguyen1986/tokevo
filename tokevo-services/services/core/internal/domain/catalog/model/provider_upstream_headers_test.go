package model

import (
	"context"
	"errors"
	"testing"

	"tokevo/contract/utils/platformerrors"
)

func isValidationError(err error) bool {
	var pe *platformerrors.PlatformError
	return errors.As(err, &pe) && pe.GetErrorType() == platformerrors.ErrorTypeValidation
}

func TestProviderUpstreamHeadersAreValidatedBeforeAnythingIsStored(t *testing.T) {
	s := NewProviderService(nil, nil, nil, nil)
	ctx := context.Background()

	// The repository and key store are nil: reaching them would panic, so a
	// clean validation error proves nothing was written first.
	_, err := s.RegisterProvider(ctx, RegisterProviderInput{Name: "Anthropic", Vendor: "anthropic",
		BaseURL: "https://api.anthropic.com/v1", APIKey: "sk-ant", UpstreamHeaders: map[string]string{"x-api-key": "sk-other"}})
	if !isValidationError(err) {
		t.Fatalf("register: want a validation error, got %v", err)
	}

	p := &Provider{PublicID: "prov_1", Kind: ProviderAnthropic, UpstreamHeaders: map[string]string{"Anthropic-Workspace-Id": "wrkspc_1"}}
	bad := map[string]string{"Anthropic-Workspace-Id": "a\r\nb"}
	key := "sk-new"
	if _, err := s.UpdateProvider(ctx, p, UpdateProviderInput{APIKey: &key, UpstreamHeaders: &bad}); !isValidationError(err) {
		t.Fatalf("update: want a validation error, got %v", err)
	}
	if p.UpstreamHeaders["Anthropic-Workspace-Id"] != "wrkspc_1" {
		t.Fatalf("a refused update must leave the headers: %v", p.UpstreamHeaders)
	}
}

func TestPreviewProviderCarriesNormalizedHeaders(t *testing.T) {
	s := NewProviderService(nil, nil, nil, nil)
	p, err := s.BuildTransientProvider(context.Background(), RegisterProviderInput{Name: "Anthropic", Vendor: "anthropic",
		BaseURL: "https://api.anthropic.com/v1", UpstreamHeaders: map[string]string{"anthropic-workspace-id": " wrkspc_9 "}})
	if err != nil {
		t.Fatal(err)
	}
	if p.UpstreamHeaders["Anthropic-Workspace-Id"] != "wrkspc_9" {
		t.Fatalf("the preview must list models with the headers it will use: %v", p.UpstreamHeaders)
	}
}
