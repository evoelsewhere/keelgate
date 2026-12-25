package apply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"sigs.k8s.io/yaml"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/claimbinding"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/check"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// Files the projections write under Options.OutDir. The services mount
// OutDir, or one of these directories, and read the file.
const (
	// RegistryFile is the tenant registry every service reads.
	RegistryFile = "tenants.yaml"
	// RemovedTenantsFile lists the removed or suspended tenants whose items are
	// not all deleted yet. Only the command reads it.
	RemovedTenantsFile = "removed-tenants.json"
	// ClientSecretsDir holds client-secrets.yaml, the OIDC client secret of each
	// confidential tenant, which identity reads.
	ClientSecretsDir  = "tenant-oidc-secrets"
	ClientSecretsFile = "client-secrets.yaml"
	// OIDCSecretKey is the Secret key that holds a tenant's OIDC client secret.
	OIDCSecretKey = "OIDC_CLIENT_SECRET"
)

// projectTenants writes the tenant registry and the client secrets, and returns
// the ids of the removed tenants: they stay in prune scope so a tenant removed
// from the directory loses its items.
func (rn *run) projectTenants(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir := rn.r.opts.OutDir
	if dir == "" {
		return nil, nil
	}
	last := lastRegistry(filepath.Join(dir, RegistryFile))
	// Before the registry drops any of them, so that a run that stops between
	// the two still knows them.
	removed, err := rn.keepRemovedTenants(last)
	if err != nil {
		return nil, err
	}

	lastSecrets := rn.lastClientSecrets()
	var entries []declarative.RegistryEntry
	secrets := map[string]string{}
	for _, t := range rn.set.Tenants() {
		spec := t.TenantSpec()
		if !spec.IsActive() {
			continue // a suspended tenant leaves the registry, as it did under the operator
		}
		entries = append(entries, registryEntry(t, spec))
		if secret := rn.clientSecret(t.Name, spec, last, lastSecrets); secret != "" {
			secrets[t.Name] = secret
		}
	}
	err = rn.write(RegistryFile, func() ([]byte, error) { return declarative.MarshalRegistry(entries) }, 0o644)
	if err != nil {
		return removed, err
	}
	err = rn.write(filepath.Join(ClientSecretsDir, ClientSecretsFile), func() ([]byte, error) { return yaml.Marshal(secrets) }, 0o600)
	return removed, err
}

// clientSecret returns a confidential tenant's client secret, or "". A Secret
// that is missing keeps the secret of the last apply while the tenant's issuer
// and client id are the same, under the rule of lastapply.go: an old secret
// never goes to a new provider.
func (rn *run) clientSecret(tenantID string, spec v1.KeelgateTenantSpec, last map[string]declarative.RegistryOIDC, lastSecrets map[string]string) string {
	ref := spec.OIDC.ClientSecretRef
	if ref == nil {
		return ""
	}
	ns := ref.Namespace
	if ns == "" {
		ns = v1.SystemNamespace
	}
	data, _, ok := rn.set.SecretData(ns, ref.Name)
	if ok {
		if secret := check.TrimLineBreak(data[OIDCSecretKey]); len(secret) > 0 {
			return string(secret)
		}
	}
	problem := fmt.Sprintf("tenant %q: Secret %s/%s has no key %s.", tenantID, ns, ref.Name, OIDCSecretKey)
	before, had := last[tenantID]
	kept := ""
	if had && before.IssuerURL == spec.OIDC.IssuerURL && before.ClientID == spec.OIDC.ClientID {
		kept = string(check.TrimLineBreak([]byte(lastSecrets[tenantID])))
	}
	if kept != "" {
		problem = keptMessage(problem)
	}
	rn.report.Errors = append(rn.report.Errors, errors.New(problem))
	return kept
}

// lastClientSecrets reads the client secrets the last apply wrote.
func (rn *run) lastClientSecrets() map[string]string {
	var secrets map[string]string
	if yaml.Unmarshal(rn.lastSecret(ClientSecretsDir, ClientSecretsFile), &secrets) != nil {
		return nil
	}
	return secrets
}

// emptied reports a file run whose directory declares nothing while the registry
// of the last one names tenants, unless that is allowed.
func (rn *run) emptied() bool {
	if rn.console() || rn.r.opts.AllowEmpty || rn.r.opts.OutDir == "" || len(rn.set.Resources) > 0 {
		return false
	}
	return len(lastRegistry(filepath.Join(rn.r.opts.OutDir, RegistryFile))) > 0
}

// keepRemovedTenants records the ids of the tenants that the last registry or
// the file of an earlier run names and the directory does not declare, and
// returns them. A suspended tenant counts as one: it leaves the registry too,
// and its items are deleted.
func (rn *run) keepRemovedTenants(last map[string]declarative.RegistryOIDC) ([]string, error) {
	path := filepath.Join(rn.r.opts.OutDir, RemovedTenantsFile)
	var ids []string
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("read %s: %w", path, err)
	default:
		if err := json.Unmarshal(data, &ids); err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
	}
	listed := len(ids) > 0
	ids = append(ids, sortedKeys(last)...)
	ids = slices.DeleteFunc(ids, func(id string) bool {
		t := rn.set.Get(manifest.Key{Kind: v1.KindKeelgateTenant, Name: id})
		return id == "" || t != nil && t.TenantSpec().IsActive()
	})
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 && !listed {
		return nil, nil
	}
	return ids, rn.writeRemovedTenants(ids)
}

func (rn *run) writeRemovedTenants(ids []string) error {
	return rn.write(RemovedTenantsFile, func() ([]byte, error) { return json.Marshal(append([]string{}, ids...)) }, 0o644)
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
		APIAuthoring: spec.APIAuthoring, TicketLimit: spec.TicketLimitUSD, StageLabelPrefix: spec.StageLabelPrefix, ManagesPlatform: spec.ManagesPlatform,
	}
	if a := spec.Admins; a != nil {
		e.Admins = &declarative.Admins{Groups: a.Groups, Emails: a.Emails, Subjects: a.Subjects}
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

// lastRegistry returns the sign-in settings of each tenant in the registry file
// at path, or none.
func lastRegistry(path string) map[string]declarative.RegistryOIDC {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var file struct {
		Tenants []declarative.RegistryEntry `json:"tenants"`
	}
	if yaml.Unmarshal(data, &file) != nil {
		return nil
	}
	out := make(map[string]declarative.RegistryOIDC, len(file.Tenants))
	for _, t := range file.Tenants {
		out[t.ID] = t.OIDC
	}
	return out
}

// specWithoutAdmins renders the tenant's spec without spec.admins.
func specWithoutAdmins(t *manifest.Resource) ([]byte, error) {
	spec := t.TenantSpec()
	spec.Admins = nil
	body, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("marshal tenant spec: %w", err)
	}
	return body, nil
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
			// keelgate-agents only makes the network, so the admins, who may be named by email, are not sent to it.
			body, err := specWithoutAdmins(t)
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
// removes the files of this run's origin that no entry names now. A console run
// writes them sealed.
func (rn *run) writeSet(subdir string, files map[string][]byte) error {
	dir := rn.r.opts.OutDir
	if dir == "" {
		return nil
	}
	root := filepath.Join(dir, subdir)
	for name, data := range files {
		if rn.console() {
			var err error
			if data, err = rn.sealSecret(subdir, name, data); err != nil {
				return err
			}
		}
		changed, err := declarative.WriteFileAtomic(filepath.Join(root, name), data, 0o600)
		if err != nil {
			return err
		}
		if changed {
			rn.report.Written = append(rn.report.Written, filepath.ToSlash(filepath.Join(subdir, name)))
		}
	}
	return removeStale(root, files, rn.ownsSecret)
}

// removeStale deletes the files under root that keep does not name and whose
// content owns reports as this run's. A secret removed from the directory leaves
// the disk with it.
func removeStale(root string, keep map[string][]byte, owns func([]byte) bool) error {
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
		if _, ok := keep[path]; ok {
			return nil
		}
		// A file that cannot be read counts as not sealed.
		data, _ := dir.ReadFile(path)
		if !owns(data) {
			return nil
		}
		return dir.Remove(path)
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
