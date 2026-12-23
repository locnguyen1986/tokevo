package responses

import (
	"context"
	"errors"
	"testing"

	"tokevo/contract/utils/platformerrors"
)

func TestErrorTextLeavesInternalsOut(t *testing.T) {
	err := platformerrors.NewError(context.Background(), platformerrors.LayerHandler, platformerrors.ErrorTypeValidation,
		"model is required", errors.New("pq: relation missing"), "id")
	if got := ErrorText(err); got != "model is required" {
		t.Fatalf("got %q", got)
	}
}
