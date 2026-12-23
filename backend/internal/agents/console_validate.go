package agents

import (
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/check"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// validateDefinition applies the rules of the provider's integration definition,
// which the reconciler applies when it projects the resource.
func validateDefinition(name string, spec v1.IntegrationSpec) error {
	def, ok := integrations.ByProvider(spec.Provider)
	if !ok {
		return invalidf("%q is not an integration", spec.Provider)
	}
	if err := def.Validator.Validate(check.ContractSpec(name, "", spec)); err != nil {
		return invalidf("%s", strings.TrimPrefix(err.Error(), integrations.ErrInvalid.Error()+": "))
	}
	return nil
}
