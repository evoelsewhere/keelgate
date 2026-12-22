package apply

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"sigs.k8s.io/yaml"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/claimbinding"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// Files the projections write under Options.OutDir. A directory holds what a
// ConfigMap or Secret of the same name held: the services mount OutDir, or one
// of these directories, and read the file.
const (
	// RegistryFile is the tenant registry every service reads.
	RegistryFile = "tenants.yaml"
	// ClientSecretsDir holds client-secrets.yaml, the OIDC client secret of each
	// confidential tenant, which identity reads.
	ClientSecretsDir  = "tenant-oidc-secrets"
	ClientSecretsFile = "client-secrets.yaml"
	// OIDCSecretKey is the Secret key that holds a tenant's OIDC client secret.
	OIDCSecretKey = "OIDC_CLIENT_SECRET"
)

// projectTenants writes the tenant registry and the client secrets, and returns
// the tenant ids the previous registry listed: they stay in prune scope so a
// tenant removed from the directory loses its items.
func (rn *run) projectTenants(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir := rn.r.opts.OutDir
	if dir == "" {
		return nil, nil
	}
	known := previousTenants(filepath.Join(dir, RegistryFile))

	var entries []declarative.RegistryEntry
	secrets := map[string]string{}
	for _, t := range rn.set.Tenants() {
		spec := t.TenantSpec()
		if !spec.IsActive() {
			continue // a suspended tenant leaves the registry, as it did under the operator
		}
		entries = append(entries, registryEntry(t, spec))
		if ref := spec.OIDC.ClientSecretRef; ref != nil {
			ns := ref.Namespace
			if ns == "" {
				ns = v1.SystemNamespace
			}
			data, _, ok := rn.set.SecretData(ns, ref.Name)
			if !ok || len(data[OIDCSecretKey]) == 0 {
				rn.report.Errors = append(rn.report.Errors, fmt.Errorf("tenant %q: Secret %s/%s has no key %s", t.Name, ns, ref.Name, OIDCSecretKey))
				continue
			}
			secrets[t.Name] = string(data[OIDCSecretKey])
		}
	}
	if err := rn.write(RegistryFile, func() ([]byte, error) { return declarative.MarshalRegistry(entries) }, 0o644); err != nil {
		return known, err
	}
	err := rn.write(filepath.Join(ClientSecretsDir, ClientSecretsFile), func() ([]byte, error) { return yaml.Marshal(secrets) }, 0o600)
	return known, err
}

func registryEntry(t *manifest.Resource, spec v1.KeelgateTenantSpec) declarative.RegistryEntry {
	scopes := spec.OIDC.Scopes
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}
	e := declarative.RegistryEntry{
		ID: t.Name, Namespace: spec.NamespaceOf(t.Name), DisplayName: spec.DisplayName, State: "active",
		OIDC: declarative.RegistryOIDC{
			IssuerURL: spec.OIDC.IssuerURL, ClientID: spec.OIDC.ClientID, Scopes: scopes, EmailDomains: spec.OIDC.EmailDomains,
		},
		APIAuthoring: spec.APIAuthoring,
	}
	if cb := spec.OIDC.ClaimBinding; cb != nil {
		e.OIDC.ClaimBinding = &claimbinding.Binding{Claim: cb.Claim, Values: cb.Values}
	}
	if b := spec.Budget; b != nil {
		e.Budget = &declarative.Budget{LimitUSD: b.LimitUSD, ResetCadence: b.ResetCadence}
	}
	if ev := spec.Events; ev != nil {
		e.Events = &declarative.Events{RetentionDays: ev.RetentionDays}
	}
	return e
}

// previousTenants lists the tenant ids in the registry file at path, or none.
func previousTenants(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var file struct {
		Tenants []struct {
			ID string `json:"id"`
		} `json:"tenants"`
	}
	if yaml.Unmarshal(data, &file) != nil {
		return nil
	}
	var ids []string
	for _, t := range file.Tenants {
		ids = append(ids, t.ID)
	}
	return ids
}

// applyTenants asks keelgate-agents to make sure each active tenant has its
// Docker network. A tenant file creates the tenant record (the registry above)
// and this call creates the network; deleting the tenant removes it.
func (rn *run) applyTenants(ctx context.Context) {
	client := tenantKind.client(rn.r.opts.Clients)
	for _, t := range rn.set.Tenants() {
		spec := t.TenantSpec()
		o := Outcome{Kind: v1.KindKeelgateTenant, Tenant: t.Name, Name: t.Name}
		switch {
		case !spec.IsActive():
			o.Status, o.Message = StatusApplied, "suspended: not in the registry"
		case client == nil:
			o.Status, o.Message = StatusError, errors.New("no client for "+tenantKind.name).Error()
		default:
			body, err := t.SpecJSON()
			if err != nil {
				o.Status, o.Message = StatusError, err.Error()
				break
			}
			res, err := client.Apply(ctx, tenantKind.name, declarative.Item{
				TenantID: t.Name, Namespace: spec.NamespaceOf(t.Name), Name: t.Name, UID: t.UID(),
				Generation: t.Generation(), Spec: body, Repository: t.Repository(),
			})
			switch {
			case err != nil:
				o.Status, o.Message = StatusError, fmt.Sprintf("apply tenant network: %v", err)
			case res.Outcome == declarative.OutcomeProjected && res.Ready:
				o.Status, o.ID = StatusApplied, res.ID
			case res.Outcome == declarative.OutcomeProjected || res.Outcome == declarative.OutcomePending:
				o.Status, o.Message = StatusPending, res.Message
			default:
				o.Status, o.Message = StatusRefused, res.Message
			}
		}
		rn.report.Outcomes = append(rn.report.Outcomes, o)
	}
}

// write renders one file under the output directory and records a change.
func (rn *run) write(rel string, render func() ([]byte, error), mode fs.FileMode) error {
	dir := rn.r.opts.OutDir
	if dir == "" {
		return nil
	}
	data, err := render()
	if err != nil {
		return fmt.Errorf("render %s: %w", rel, err)
	}
	changed, err := declarative.WriteFileAtomic(filepath.Join(dir, rel), data, mode)
	if err != nil {
		return err
	}
	if changed {
		rn.report.Written = append(rn.report.Written, rel)
	}
	return nil
}

// writeSet writes every file of a directory of secrets, one file per key, and
// removes the files the directory held before that no entry names now.
func (rn *run) writeSet(subdir string, files map[string][]byte) error {
	dir := rn.r.opts.OutDir
	if dir == "" {
		return nil
	}
	root := filepath.Join(dir, subdir)
	for name, data := range files {
		changed, err := declarative.WriteFileAtomic(filepath.Join(root, name), data, 0o600)
		if err != nil {
			return err
		}
		if changed {
			rn.report.Written = append(rn.report.Written, filepath.ToSlash(filepath.Join(subdir, name)))
		}
	}
	return removeStale(root, files)
}

// removeStale deletes the files under root that keep does not name. A secret
// removed from the directory leaves the disk with it.
func removeStale(root string, keep map[string][]byte) error {
	dir, err := os.OpenRoot(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	return fs.WalkDir(dir.FS(), ".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		if _, ok := keep[path]; !ok {
			return dir.Remove(path)
		}
		return nil
	})
}

// sortedKeys returns the keys of m in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
