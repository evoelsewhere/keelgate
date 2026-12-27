package check

import (
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// ContractSpec is the part of an Integration resource a Definition reads. The
// caller sets PlatformMCP.
func ContractSpec(name, namespace string, s v1.IntegrationSpec) integrations.Spec {
	spec := integrations.Spec{
		Name:           name,
		Namespace:      namespace,
		DisplayName:    s.DisplayName,
		AccountLinking: s.AccountLinking != nil,
		EmailMatching:  s.AccountLinking != nil && s.AccountLinking.EmailMatching,
		Endpoints: integrations.Endpoints{
			API: s.Endpoints.API, OAuthAuthorize: s.Endpoints.OAuthAuthorize,
			OAuthToken: s.Endpoints.OAuthToken, MCP: s.Endpoints.MCP,
		},
	}
	ref := func(r v1.SecretKeyRef) integrations.SecretKeyRef {
		return integrations.SecretKeyRef{Name: r.Name, Key: r.Key}
	}
	if gh := s.GitHub; gh != nil {
		spec.GitHub = &integrations.GitHubSpec{
			AppID: gh.AppID, InstallationID: gh.InstallationID, Owner: gh.Owner,
			PrivateKeyRef: ref(gh.PrivateKeyRef), WebhookSecretRef: ref(gh.WebhookSecretRef),
			Permissions: gh.Permissions,
		}
		if gh.CommentTokenRef != nil {
			token := ref(*gh.CommentTokenRef)
			spec.GitHub.CommentTokenRef = &token
		}
	}
	if sl := s.Slack; sl != nil {
		spec.Slack = &integrations.SlackSpec{TeamID: sl.TeamID, SigningSecretRef: ref(sl.SigningSecretRef)}
		if sl.BotTokenRef != nil {
			bot := ref(*sl.BotTokenRef)
			spec.Slack.BotTokenRef = &bot
		}
	}
	if p := s.Plane; p != nil {
		spec.Plane = &integrations.PlaneSpec{
			WorkspaceSlug: p.WorkspaceSlug, APITokenRef: ref(p.APITokenRef), WebhookSecretRef: ref(p.WebhookSecretRef),
		}
	}
	if g := s.GitLab; g != nil {
		spec.GitLab = &integrations.GitLabSpec{
			Group: g.Group, TokenRef: ref(g.TokenRef), WebhookSecretRef: ref(g.WebhookSecretRef),
			MCPToolsets: g.MCPToolsets,
		}
	}
	if a := s.Atlassian; a != nil {
		spec.Atlassian = &integrations.AtlassianSpec{
			Site: a.Site, CloudID: a.CloudID, APIKeyRef: ref(a.APIKeyRef), WebhookSecretRef: ref(a.WebhookSecretRef),
		}
	}
	if n := s.ServiceNow; n != nil {
		spec.ServiceNow = &integrations.ServiceNowSpec{Instance: n.Instance, ClientID: n.ClientID, ClientSecretRef: ref(n.ClientSecretRef)}
	}
	return spec
}
