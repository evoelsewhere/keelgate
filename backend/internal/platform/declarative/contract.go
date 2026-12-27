package declarative

import (
	"context"
	"encoding/json"
	"errors"
)

// Kinds, as they appear in the endpoint paths. Each is the kind's plural in lower case.
const (
	KindVirtualModels  = "virtualmodels"
	KindEnvironments   = "environments"
	KindAgents         = "agents"
	KindTriggerSources = "triggersources"
	KindTriggers       = "triggers"
	KindPolicyRoles    = "policyroles"
	KindGraders        = "graders"
	KindSkillBundles   = "skillbundles"
)

// More kinds with an owning service.
const (
	// KindInferenceProviders is served by inference-gateway, which keeps the
	// providers in its database.
	KindInferenceProviders = "inferenceproviders"
	// KindSandboxImages is served by keelgate-agents, which validates the image
	// and pins its digest.
	KindSandboxImages = "sandboximages"
	// KindTenants is served by keelgate-agents. An apply makes sure the tenant's
	// Docker network exists and a delete removes it. The tenant record itself is
	// the registry file the config command writes.
	KindTenants = "keelgatetenants"
)

// Sources of a projected row: built through the API or projected from a resource.
const (
	SourceAPI      = "api"
	SourceDeclared = "declared"
)

// OriginConsole marks what belongs to an item created in the console, where the other origin is a file.
const OriginConsole = "console"

// AnnotationRepository names the repository that drives a resource, such as
// github.com/acme/payments-agents. Services show it on the item. It is display
// only and grants nothing.
const AnnotationRepository = "keelgate.evoelsewhere.asia/repository"

// PlatformTenant is the tenant the config command sends for platform-wide kinds such
// as VirtualModel. It is not a valid tenant name, so it cannot collide with one.
const PlatformTenant = "_platform"

// Outcomes a service reports for an applied item.
const (
	// OutcomeProjected means the current spec is applied. Ready says whether
	// the item is live.
	OutcomeProjected = "Projected"
	// OutcomeNameConflict means an item built through the API holds the key.
	OutcomeNameConflict = "NameConflict"
	// OutcomeInvalid means the spec fails the API's validation. Message says why.
	OutcomeInvalid = "Invalid"
	// OutcomePending means the service cannot apply the spec yet, such as a
	// scope missing from the vocabulary. The config command retries.
	OutcomePending = "Pending"
)

// Item is one declared resource the config command asks a service to apply.
type Item struct {
	// ID is the id a new item takes, when the config command already knows it: the webhook address of a source
	// created in the console is part of the GitHub App before the source exists.
	ID         string          `json:"id,omitempty"`
	TenantID   string          `json:"tenant_id"`
	Namespace  string          `json:"namespace"`
	Name       string          `json:"name"`
	UID        string          `json:"uid"`
	Generation int64           `json:"generation"`
	Spec       json.RawMessage `json:"spec"`
	// Repository is the resource's AnnotationRepository value, for display.
	Repository string `json:"repository,omitempty"`
	// Refs holds resolved ids keyed by RefEnvironment, RefAgent and RefSource.
	Refs map[string]string `json:"refs,omitempty"`
	// Secret is the TriggerSource signing secret. Other kinds leave it empty.
	Secret []byte `json:"secret,omitempty"`
	// Integration names the Integration that owns the resource, or "" for a standalone one.
	Integration string `json:"integration,omitempty"`
	// Import holds the terms of an import from a repository, nil for an item of `keelgate apply`.
	Import *ImportTerms `json:"import,omitempty"`
}

// Result is the service's outcome. The config command prints it and uses ID to resolve references.
type Result struct {
	Outcome string `json:"outcome"`
	Message string `json:"message,omitempty"`
	ID      string `json:"id,omitempty"`
	Ready   bool   `json:"ready"`
}

// Declared is one item a service holds for a resource.
type Declared struct {
	Name string `json:"name"`
	UID  string `json:"uid"`
}

// Applier is implemented by each owning service once per kind. Apply is
// idempotent. Delete of an item that does not exist succeeds.
type Applier interface {
	Apply(ctx context.Context, item Item) (Result, error)
	Delete(ctx context.Context, tenantID, name string) error
	List(ctx context.Context, tenantID string) ([]Declared, error)
}

// ImportApplier is an Applier whose items an import from a repository can hold. keelgate-agents imports, and
// `keelgate apply` never calls the two methods.
type ImportApplier interface {
	Applier
	// Holder says who holds the name in the tenant.
	Holder(ctx context.Context, tenantID, name string) (Holding, error)
	// Release turns every item of an import into one built through the API. uids is what RepositoryUIDs returns.
	Release(ctx context.Context, tenantID, uids string) error
	// Export returns the item with the id as its resource would be written in a repository, or ErrNoItem.
	Export(ctx context.Context, tenantID, id string) (Exported, error)
	// Change returns the item with the id as its resource is and as it would be after a change. It writes nothing.
	Change(ctx context.Context, tenantID, id string, change Change) (Changed, error)
}

// Change is an update of an item as the API takes it.
type Change struct {
	Request json.RawMessage `json:"request"`
	// Agents are the names of the agents that the request may name by their ids.
	Agents map[string]string `json:"agents,omitempty"`
}

// Changed is an item before and after a change.
type Changed struct {
	Before Exported `json:"before"`
	After  Exported `json:"after"`
	// Problem says why a file cannot say the change, "" when it can.
	Problem string `json:"problem,omitempty"`
}

// ErrNoItem is returned by an Export of an item that is not there.
var ErrNoItem = errors.New("there is no such item")

// Exported is an item as a resource of a repository.
type Exported struct {
	Name string `json:"name"`
	// Spec is the spec of its resource. An item that names another one calls it by its name.
	Spec json.RawMessage `json:"spec,omitempty"`
	// Unsaid says why a file cannot hold the item, "" when it can. Spec is then empty.
	Unsaid string `json:"unsaid,omitempty"`
	// State changes when a person changes the item, and not when it runs or a trigger is turned on or off.
	State string `json:"state,omitempty"`
	// Environments are the ids of the environments that an agent runs in.
	Environments []string `json:"environments,omitempty"`
}

// ErrInUse is wrapped by a Delete refused because another item still uses this one.
// The endpoint answers 409, and the config command retries the delete.
var ErrInUse = errors.New("the declared item is still in use")

// RefEnvironment is the Item.Refs key holding the id of the Environment name.
func RefEnvironment(name string) string { return "environment/" + name }

// RefAgent is the Item.Refs key holding the id of the Agent name.
func RefAgent(name string) string { return "agent/" + name }

// RefSource is the Item.Refs key holding the id of the TriggerSource name.
func RefSource(name string) string { return "source/" + name }
