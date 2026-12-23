package manifest

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// ConsoleSecretName is the Secret name of every credential reference in the
// spec of a console resource. The key names the field.
const ConsoleSecretName = "console"

// ConsoleProblem is a console resource that cannot be part of a set.
type ConsoleProblem struct {
	Resource declarative.ConsoleResource
	Message  string
}

// consoleSecrets are the opened credentials of one console resource.
type consoleSecrets map[string][]byte

// Secret implements SecretStore.
func (c consoleSecrets) Secret(_, name string) (map[string][]byte, bool) {
	if name != ConsoleSecretName {
		return nil, false
	}
	return c, true
}

// FromConsole builds a Set from the tenants of the registry file and the
// resources created in the console. Each resource is decoded, defaulted and
// validated as a document of a file is. One that fails is returned as a problem
// and the others stay. A resource of a tenant that is not active is left out. A
// resource with a credential that box does not open is kept and marked
// Unreadable.
func FromConsole(tenants []declarative.RegistryEntry, resources []declarative.ConsoleResource, box *secretbox.Box) (*Set, []ConsoleProblem) {
	set := &Set{byKey: map[Key]*Resource{}, namespaces: map[string]string{}}
	byID := map[string]declarative.RegistryEntry{}
	for _, t := range tenants {
		if t.State != "" && t.State != "active" {
			continue
		}
		byID[t.ID] = t
		set.namespaces[t.Namespace] = t.ID
		r := &Resource{
			Kind: v1.KindKeelgateTenant, Name: t.ID, Tenant: declarative.PlatformTenant,
			Typed: &v1.KeelgateTenant{Spec: v1.KeelgateTenantSpec{Namespace: t.Namespace, DisplayName: t.DisplayName, APIAuthoring: t.APIAuthoring}},
		}
		set.byKey[r.Key()] = r
		set.Resources = append(set.Resources, r)
	}

	var problems []ConsoleProblem
	sorted := slices.Clone(resources)
	slices.SortFunc(sorted, func(a, b declarative.ConsoleResource) int {
		return cmp.Or(cmp.Compare(a.TenantID, b.TenantID), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	for _, res := range sorted {
		tenant, active := byID[res.TenantID]
		if !active {
			continue
		}
		r, err := consoleResource(tenant, res, box)
		if err == nil && set.byKey[r.Key()] != nil {
			err = fmt.Errorf("%w: %s %q", ErrDuplicate, r.Kind, r.Name)
		}
		if err != nil {
			problems = append(problems, ConsoleProblem{Resource: res, Message: err.Error()})
			continue
		}
		set.byKey[r.Key()] = r
		set.Resources = append(set.Resources, r)
	}
	return set, problems
}

func consoleResource(tenant declarative.RegistryEntry, res declarative.ConsoleResource, box *secretbox.Box) (*Resource, error) {
	switch res.Kind {
	case v1.KindIntegration, v1.KindConnection, v1.KindMCPServer, v1.KindOAuthClient:
	default:
		return nil, fmt.Errorf("%w: kind %q cannot be created in the console", ErrUnknownKind, res.Kind)
	}
	if res.ID == "" {
		return nil, errors.New("the resource has no id")
	}
	var spec map[string]any
	if err := json.Unmarshal(res.Spec, &spec); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSyntax, err)
	}
	r, err := decodeResource("console", map[string]any{
		"apiVersion": v1.APIVersion, "kind": res.Kind,
		"metadata": map[string]any{"name": res.Name, "namespace": tenant.Namespace},
		"spec":     spec,
	})
	if err != nil {
		return nil, err
	}
	r.Tenant, r.ID = tenant.ID, res.ID
	// The other adapters mint from what only an Integration sets up.
	if c, ok := r.Typed.(*v1.Connection); ok && c.Spec.Adapter != platformconns.AdapterAPIKey && c.Spec.Adapter != platformconns.AdapterKubernetesBearer {
		return nil, fmt.Errorf("a %s connection cannot be created in the console", c.Spec.Adapter)
	}

	secrets := consoleSecrets{}
	for field, sealed := range res.SealedCredentials {
		plain, err := openConsoleCredential(box, res, field, sealed)
		if err != nil {
			r.Unreadable = true
			continue
		}
		secrets[field] = plain
	}
	r.Secrets = secrets
	return r, nil
}

func openConsoleCredential(box *secretbox.Box, res declarative.ConsoleResource, field, sealed string) ([]byte, error) {
	if box == nil {
		return nil, secretbox.ErrKey
	}
	return box.Open(secretbox.ConsoleCredentialPlace(res.Kind, res.TenantID, res.Name, field), sealed)
}
