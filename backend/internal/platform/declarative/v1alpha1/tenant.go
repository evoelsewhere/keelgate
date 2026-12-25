package v1alpha1

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// KeelgateTenant declares a tenant: its identity provider, whether it is
// active, whether the API may write its declarable items, its budget and its
// event retention. metadata.name is the tenant id. It has no namespace of its
// own. The tenant's resources sit in the namespace spec.namespace names, or in
// keelgate-tenant-<name> when it is unset.
type KeelgateTenant struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec KeelgateTenantSpec `json:"spec"`
}

// KeelgateTenantSpec is the declared tenant.
type KeelgateTenantSpec struct {
	// DisplayName is the human-readable tenant name.
	DisplayName string `json:"displayName"`
	// Active false suspends the tenant: the services stop seeing it. Unset means true.
	Active *bool `json:"active,omitempty"`
	// Namespace selects the tenant's namespace. It defaults to
	// keelgate-tenant-<name>.
	Namespace string `json:"namespace,omitempty"`
	// OIDC configures the identity provider.
	OIDC TenantOIDCSpec `json:"oidc"`
	// APIAuthoring is Enabled or Disabled. Disabled makes the tenant's agents,
	// environments, triggers, trigger sources and roles read-only through the
	// API. Unset means Enabled.
	APIAuthoring string `json:"apiAuthoring,omitempty"`
	// Budget is the tenant's spending limit. It replaces one set through the API.
	Budget *TenantBudget `json:"budget,omitempty"`
	// TicketLimitUSD is what all runs of one ticket may cost together before triggers start no more of them. It
	// replaces one set through the API. Unset means no limit.
	TicketLimitUSD float64 `json:"ticketLimitUSD,omitempty"`
	// Events configures the tenant's events.
	Events *TenantEvents `json:"events,omitempty"`
	// StageLabelPrefix is what the label of an issue or a pull request starts with that names its stage on the page of
	// tickets, such as stage:. It replaces one set in the console. Unset shows no stage unless the console sets one.
	StageLabelPrefix string `json:"stageLabelPrefix,omitempty"`
	// ManagesPlatform lets this tenant's admins change the settings that hold for every tenant, such as the product
	// name and the theme. At most one tenant sets it. An install with one tenant needs none.
	ManagesPlatform bool `json:"managesPlatform,omitempty"`
	// Admins names the people who get the platform-admin role of this tenant when they sign in.
	Admins *TenantAdmins `json:"admins,omitempty"`
}

// TenantAdmins names the admins of a tenant. A person is one when any of the lists names them.
type TenantAdmins struct {
	// Groups are compared exactly with the roles and groups claims of the ID token.
	Groups []string `json:"groups,omitempty"`
	// Emails are compared without case, and only when the ID token says email_verified is true.
	Emails []string `json:"emails,omitempty"`
	// Subjects are exact sub claims, for a provider that sends no verified email and no groups.
	Subjects []string `json:"subjects,omitempty"`
}

// IsActive reports whether the tenant is active.
func (s KeelgateTenantSpec) IsActive() bool { return s.Active == nil || *s.Active }

// NamespaceOf returns the namespace of the tenant named name.
func (s KeelgateTenantSpec) NamespaceOf(name string) string {
	if s.Namespace != "" {
		return s.Namespace
	}
	return TenantNamespacePrefix + name
}

// TenantBudget is a tenant budget.
type TenantBudget struct {
	LimitUSD     float64 `json:"limitUSD"`
	ResetCadence string  `json:"resetCadence,omitempty"`
}

// TenantEvents configures a tenant's events.
type TenantEvents struct {
	// RetentionDays is how long the tenant's events are kept.
	RetentionDays int `json:"retentionDays,omitempty"`
}

// TenantOIDCSpec is the identity provider of a tenant.
type TenantOIDCSpec struct {
	IssuerURL string `json:"issuerURL"`
	ClientID  string `json:"clientID"`
	// ClientSecretRef names the Secret holding the OIDC client secret. Omit it
	// for a public client.
	ClientSecretRef *TenantSecretRef `json:"clientSecretRef,omitempty"`
	// Scopes defaults to openid, profile and email.
	Scopes []string `json:"scopes,omitempty"`
	// EmailDomains are the email domains Home Realm Discovery routes here.
	EmailDomains []string `json:"emailDomains,omitempty"`
	// ClaimBinding restricts membership to people whose ID token claim matches.
	// Tenants that share an email domain must share issuerURL and clientID and
	// each set a claimBinding.
	ClaimBinding *ClaimBinding `json:"claimBinding,omitempty"`
}

// TenantSecretRef names a Secret. Namespace defaults to the system namespace.
type TenantSecretRef struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
}

// ClaimBinding names an ID token claim and the values that bind a person to the
// tenant. A scalar claim must equal one of Values. An array claim such as
// groups must contain one of them.
type ClaimBinding struct {
	Claim  string   `json:"claim"`
	Values []string `json:"values"`
}

// maxStageLabelPrefix is the longest name GitHub gives a label.
const maxStageLabelPrefix = 50

// StageLabelPrefixRule is what a stage label prefix must be, as the end of a sentence.
const StageLabelPrefixRule = "must be one line of at most 50 characters with no space at its start"

// ValidStageLabelPrefix reports whether prefix may start the labels that name a ticket's stage. Empty shows no stage.
func ValidStageLabelPrefix(prefix string) bool {
	return utf8.ValidString(prefix) && utf8.RuneCountInString(prefix) <= maxStageLabelPrefix &&
		!strings.ContainsFunc(prefix, unicode.IsControl) && strings.TrimLeftFunc(prefix, unicode.IsSpace) == prefix
}
