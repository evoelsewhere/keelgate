package agents

import (
	"strings"

	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	githubintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/github"
)

// validateGitHubSpec applies the rules of the GitHub integration definition,
// which the reconciler applies when it projects the resource.
func validateGitHubSpec(name string, spec v1.IntegrationSpec) error {
	// Importing the integration's package above registers its definition.
	def, ok := integrations.ByProvider(githubintegration.Provider)
	if !ok || spec.GitHub == nil {
		return invalidf("the integration has no github block")
	}
	ref := func(r v1.SecretKeyRef) integrations.SecretKeyRef {
		return integrations.SecretKeyRef{Name: r.Name, Key: r.Key}
	}
	gh := spec.GitHub
	err := def.Validator.Validate(integrations.Spec{
		Name: name, DisplayName: spec.DisplayName,
		GitHub: &integrations.GitHubSpec{
			AppID: gh.AppID, InstallationID: gh.InstallationID, Owner: gh.Owner,
			PrivateKeyRef: ref(gh.PrivateKeyRef), WebhookSecretRef: ref(gh.WebhookSecretRef), Permissions: gh.Permissions,
		},
		Endpoints: integrations.Endpoints{
			API: spec.Endpoints.API, OAuthAuthorize: spec.Endpoints.OAuthAuthorize,
			OAuthToken: spec.Endpoints.OAuthToken, MCP: spec.Endpoints.MCP,
		},
	})
	if err != nil {
		return invalidf("%s", strings.TrimPrefix(err.Error(), integrations.ErrInvalid.Error()+": "))
	}
	return nil
}
