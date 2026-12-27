package agents

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	atlassianintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/atlassian"
	gitlabintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/gitlab"
	planeintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/plane"
	servicenowintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/servicenow"
	slackintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/slack"
)

// The providers that are connected with a form. What each does differently is
// here, so that the setup code asks and never switches on the provider.

// providerForm is one provider's form and what it becomes.
type providerForm struct {
	// accountField names the field of the account a person types, "" when the
	// provider names the token's own.
	accountField string
	// account is the typed account, cleaned, or "" when it has the wrong form.
	account func(ProviderForm) string
	// hosted are the addresses of the provider's own cloud. Nil has no address field.
	hosted []string
	// webhookSecret reports whether a webhook secret has the provider's form. Nil for a provider without events.
	webhookSecret func(string) bool
	// spec is the provider's part of the resource.
	spec        func(consoleApp) v1.IntegrationSpec
	settingsURL func(consoleApp) string
	// setClient writes the client id to the resource of a provider that signs in with an OAuth client, whose
	// secret is the token. Nil for the others, where a client is that of account linking.
	setClient func(*v1.IntegrationSpec, string)
}

const (
	maxTypedPath = 255
	maxSiteHost  = 253
)

var (
	groupPathPattern   = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)*$`)
	planeSlugPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
	siteHostPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	slackSigningSecret = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
)

var providerForms = map[string]providerForm{
	slackintegration.Provider: {
		webhookSecret: slackSigningSecret.MatchString,
		spec: func(a consoleApp) v1.IntegrationSpec {
			bot := consoleSecretRef(fieldToken)
			return v1.IntegrationSpec{Slack: &v1.IntegrationSlack{
				TeamID: a.Account, SigningSecretRef: consoleSecretRef(fieldWebhookSecret), BotTokenRef: &bot,
			}}
		},
		settingsURL: func(consoleApp) string { return "https://api.slack.com/apps" },
	},
	gitlabintegration.Provider: {
		accountField: integrations.FieldGroup,
		account: func(f ProviderForm) string {
			return matching(strings.Trim(strings.TrimSpace(f.Group), "/"), maxTypedPath, groupPathPattern)
		},
		hosted: []string{"https://gitlab.com"},
		webhookSecret: func(s string) bool {
			if !strings.HasPrefix(s, integrations.StandardWebhooksSecretPrefix) || !validWebhookSecret(s) {
				return false
			}
			_, err := integrations.StandardWebhooksKey(s)
			return err == nil
		},
		spec: func(a consoleApp) v1.IntegrationSpec {
			return v1.IntegrationSpec{
				GitLab: &v1.IntegrationGitLab{
					Group: a.Account, TokenRef: consoleSecretRef(fieldToken), WebhookSecretRef: consoleSecretRef(fieldWebhookSecret),
				},
				Endpoints: v1.IntegrationEndpoints{API: a.Address},
			}
		},
		settingsURL: func(a consoleApp) string {
			origin := a.Address
			if origin == "" {
				origin = "https://gitlab.com"
			}
			return origin + "/" + (&url.URL{Path: a.Account}).EscapedPath()
		},
	},
	planeintegration.Provider: {
		accountField: integrations.FieldWorkspace,
		account: func(f ProviderForm) string {
			return matching(strings.TrimSpace(f.Workspace), maxTypedPath, planeSlugPattern)
		},
		hosted:        []string{"https://api.plane.so", "https://app.plane.so"},
		webhookSecret: validWebhookSecret,
		spec: func(a consoleApp) v1.IntegrationSpec {
			return v1.IntegrationSpec{
				Plane: &v1.IntegrationPlane{
					WorkspaceSlug: a.Account, APITokenRef: consoleSecretRef(fieldToken), WebhookSecretRef: consoleSecretRef(fieldWebhookSecret),
				},
				Endpoints: v1.IntegrationEndpoints{API: a.Address},
			}
		},
		settingsURL: func(a consoleApp) string {
			origin := a.Address
			if origin == "" {
				origin = "https://app.plane.so"
			}
			return origin + "/" + url.PathEscape(a.Account) + "/settings"
		},
	},
	atlassianintegration.Provider: {
		accountField: integrations.FieldSite,
		account: func(f ProviderForm) string {
			return matching(typedHost(f.Site), maxSiteHost, siteHostPattern)
		},
		webhookSecret: validWebhookSecret,
		spec: func(a consoleApp) v1.IntegrationSpec {
			return v1.IntegrationSpec{Atlassian: &v1.IntegrationAtlassian{
				Site: a.Account, CloudID: a.CloudID,
				APIKeyRef: consoleSecretRef(fieldToken), WebhookSecretRef: consoleSecretRef(fieldWebhookSecret),
			}}
		},
		settingsURL: func(consoleApp) string { return "https://admin.atlassian.com" },
	},
	servicenowintegration.Provider: {
		accountField: integrations.FieldSite,
		account: func(f ProviderForm) string {
			instance := typedHost(f.Site)
			if !servicenowintegration.ValidInstance(instance) {
				return ""
			}
			return instance
		},
		spec: func(a consoleApp) v1.IntegrationSpec {
			return v1.IntegrationSpec{ServiceNow: &v1.IntegrationServiceNow{
				Instance: a.Account, ClientID: a.ClientID, ClientSecretRef: consoleSecretRef(fieldToken),
			}}
		},
		settingsURL: func(a consoleApp) string { return "https://" + a.Account },
		setClient:   setServiceNowClient,
	},
}

// typedHost reads the host of a site. A person pastes the address as often as the host.
func typedHost(typed string) string {
	host := strings.ToLower(strings.TrimSpace(typed))
	return strings.TrimSuffix(strings.TrimPrefix(host, "https://"), "/")
}

// setServiceNowClient names the client the integration signs in with.
func setServiceNowClient(spec *v1.IntegrationSpec, id string) { spec.ServiceNow.ClientID = id }

func matching(s string, maxLen int, pattern *regexp.Regexp) string {
	if len(s) > maxLen || !pattern.MatchString(s) {
		return ""
	}
	return s
}

// address reads the typed address of a self-hosted system: its origin, or ""
// for the provider's own cloud. The rules are those the projection applies.
func (p providerForm) address(typed string) (string, error) {
	typed = strings.TrimSuffix(strings.TrimSpace(typed), "/")
	if typed == "" {
		return "", nil
	}
	refuse := func(reason string) (string, error) {
		return "", &integrations.CheckError{Field: integrations.FieldAddress, Reason: reason}
	}
	u, err := url.Parse(typed)
	if p.hosted == nil || err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return refuse(integrations.ReasonMalformed)
	}
	origin := strings.ToLower(u.Scheme + "://" + u.Host)
	if slices.Contains(p.hosted, origin) {
		return "", nil
	}
	if integrations.ValidateEndpoints(integrations.Endpoints{API: origin}) != nil {
		return refuse(integrations.ReasonAddressRefused)
	}
	return origin, nil
}
