package manifest

import (
	"fmt"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/claimbinding"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// claimTenant is the routing view of a tenant for the email domain overlap rule.
func claimTenant(t *Resource) claimbinding.Tenant {
	spec := t.TenantSpec()
	var b *claimbinding.Binding
	if cb := spec.OIDC.ClaimBinding; cb != nil {
		b = &claimbinding.Binding{Claim: cb.Claim, Values: cb.Values}
	}
	return claimbinding.Tenant{
		ID: t.Name, IssuerURL: spec.OIDC.IssuerURL, ClientID: spec.OIDC.ClientID,
		EmailDomains: spec.OIDC.EmailDomains, Binding: b,
	}
}

// emailDomainConflict says why tenant may not claim its email domains, or
// returns "". Two active tenants may share a domain only when they meet the
// shared-domain rule. The tenant whose id sorts first keeps a contested domain.
func emailDomainConflict(tenant *Resource, tenants []*Resource) string {
	mine := claimTenant(tenant)
	for _, other := range tenants {
		if other.Name == tenant.Name || !other.TenantSpec().IsActive() || other.Name > tenant.Name {
			continue
		}
		if d := claimbinding.Overlap(mine, claimTenant(other)); d != "" {
			return fmt.Sprintf("email domain %q belongs to tenant %q, which does not share it through claimBinding", d, other.Name)
		}
	}
	return ""
}

// checkUnique applies the rules that hold a key to one resource: a catalog
// model, a role claim, an OAuth client id, a skill repository and a connection
// the egress gateway could not tell from another.
func (s *Set) checkUnique() []error {
	var errs []error
	fail := func(r *Resource, format string, args ...any) {
		errs = append(errs, duplicate(r, format, args...))
	}
	models := map[string]*Resource{}
	roles := map[string]*Resource{}
	clients := map[string]*Resource{}
	repos := map[string]*Resource{}
	conns := map[string][]*Resource{}
	var manager *Resource
	for _, r := range s.Resources {
		switch t := r.Typed.(type) {
		case *v1.KeelgateTenant:
			if !t.Spec.ManagesPlatform {
				continue
			}
			if manager != nil {
				fail(r, "KeelgateTenant %q (%s) and KeelgateTenant %q (%s) both set spec.managesPlatform: true; only one tenant may manage the platform",
					manager.Name, manager.File, r.Name, r.File)
				continue
			}
			manager = r
		case *v1.VirtualModel:
			key := t.Spec.Family + "/" + t.Spec.Name
			if prev, dup := models[key]; dup {
				fail(r, "VirtualModel %q already declares %s (%s)", prev.Name, key, prev.File)
				continue
			}
			models[key] = r
		case *v1.PolicyRole:
			if prev := claimRole(roles, r, t); prev != nil {
				fail(r, "PolicyRole %s/%s already declares role %q or the name %q for tenant %q", prev.Namespace, prev.Name, roleName(t), t.Name, r.Tenant)
			}
		case *v1.OAuthClient:
			// The identity service looks a client up by id alone, across tenants.
			if prev, dup := clients[t.Spec.ClientID]; dup {
				fail(r, "OAuthClient %s/%s already declares clientId %q", prev.Namespace, prev.Name, t.Spec.ClientID)
				continue
			}
			clients[t.Spec.ClientID] = r
		case *v1.SkillMarketplace:
			key := r.Tenant + "/" + t.RepoKey()
			if prev, dup := repos[key]; dup {
				fail(r, "SkillMarketplace %q already serves repository %s for tenant %q", prev.Name, t.RepoKey(), r.Tenant)
				continue
			}
			repos[key] = r
		case *v1.Connection:
			conns[r.Tenant] = append(conns[r.Tenant], r)
		case *v1.MCPServer:
			if r.Namespace != v1.SystemNamespace && t.Spec.CallerIdentity == v1.CallerIdentityForward {
				errs = append(errs, &FileError{File: r.File, Err: fmt.Errorf("%w: MCPServer %q sets callerIdentity: forward, which only a server in the %s namespace may", ErrNamespace, r.Name, v1.SystemNamespace)})
			}
		}
	}
	return append(errs, checkConnections(conns)...)
}

// claimRole records the role's claim and name as taken. It returns the role that holds one of them already, or nil.
func claimRole(taken map[string]*Resource, r *Resource, t *v1.PolicyRole) *Resource {
	for _, key := range []string{r.Tenant + "/role/" + roleName(t), r.Tenant + "/name/" + t.Name} {
		if prev, dup := taken[key]; dup && prev != r {
			return prev
		}
		taken[key] = r
	}
	return nil
}

// checkConnections refuses a connection the egress gateway could not tell from an earlier one of its tenant.
func checkConnections(byTenant map[string][]*Resource) []error {
	var errs []error
	for _, list := range byTenant {
		for i, a := range list {
			for _, b := range list[:i] {
				if ConnectionsConflict(a.Typed.(*v1.Connection), b.Typed.(*v1.Connection)) {
					errs = append(errs, duplicate(a, "Connection %q conflicts with %q: the egress gateway cannot tell them apart. github_app connections on one host must each declare a different config.owner, and other connections must use different base hosts", a.Name, b.Name))
					break
				}
			}
		}
	}
	return errs
}

// duplicate is the error of a resource that takes a key another holds.
func duplicate(r *Resource, format string, args ...any) error {
	return &FileError{File: r.File, Err: fmt.Errorf("%w: %s", ErrDuplicate, fmt.Sprintf(format, args...))}
}

func roleName(r *v1.PolicyRole) string {
	if r.Spec.Role != "" {
		return r.Spec.Role
	}
	return r.Name
}

// RoleName is the role claim a PolicyRole defines: spec.role, or
// metadata.name when spec.role is empty.
func RoleName(r *v1.PolicyRole) string { return roleName(r) }

// ConnectionsConflict reports whether the egress gateway cannot tell a and b apart.
func ConnectionsConflict(a, b *v1.Connection) bool {
	return platformconns.Conflict(connectionIdentity(a), connectionIdentity(b))
}

func connectionIdentity(c *v1.Connection) platformconns.Identity {
	return platformconns.Identity{
		Adapter: c.Spec.Adapter, BaseHost: c.Spec.BaseHost,
		Owner: platformconns.ConfigOwner(c.Spec.Config),
	}
}
