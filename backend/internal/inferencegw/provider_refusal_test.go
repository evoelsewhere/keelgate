package inferencegw

import (
	"fmt"
	"testing"

	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

func TestRefusalText_LeavesOutTheNamesOfErrors(t *testing.T) {
	plain := fmt.Errorf("%w: api_key is required", ErrProviderInvalid)
	if got := refusalText(plain); got != "api_key is required" {
		t.Errorf("refusal = %q", got)
	}
	schema := fmt.Errorf("%w: %w: spec.displayName: must be at most 128 characters", ErrProviderInvalid, dv1.ErrInvalid)
	if got := refusalText(schema); got != "spec.displayName: must be at most 128 characters" {
		t.Errorf("refusal = %q", got)
	}
}
