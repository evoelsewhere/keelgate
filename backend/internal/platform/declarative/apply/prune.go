package apply

import (
	"context"
	"fmt"
	"slices"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// held records, per tenant, the uids and names of the resources the directory
// declares. An item a service holds under one of them stays.
type held map[string]struct{ uids, names map[string]bool }

func (h held) add(tenantID, uid, name string) {
	e, ok := h[tenantID]
	if !ok {
		e.uids, e.names = map[string]bool{}, map[string]bool{}
		h[tenantID] = e
	}
	e.uids[uid], e.names[name] = true, true
}

// holds reports whether a declared resource of the tenant has the item's uid or
// name. The name keeps an item that a resource recreated under the same name
// has just applied again.
func (h held) holds(tenantID string, d declarative.Declared) bool {
	e := h[tenantID]
	return e.uids[d.UID] || e.names[d.Name]
}

// prune deletes the items the directory no longer declares, and returns the
// removed tenants that still have something left. The services list only the
// items whose source is the declarative one, so an item built through the API
// is never named. Deletes run from the kinds that reference to the kinds
// referenced, and a delete a service refuses for now (an environment an agent
// still uses) is retried once the others are done. A tenant's network goes
// after its last item. A console run deletes console sources and nothing else.
func (rn *run) prune(ctx context.Context, removed []string) []string {
	if rn.console() {
		items, _ := rn.undeclaredItems(ctx, rn.consolePruneTenants())
		rn.report.PruneDeferred = len(rn.deleteWithRetries(ctx, items))
		return nil
	}
	tenants := map[string]bool{declarative.PlatformTenant: true}
	for _, t := range rn.set.Tenants() {
		tenants[t.Name] = true
	}
	for _, id := range removed {
		tenants[id] = true
	}

	items, unclean := rn.undeclaredItems(ctx, tenants)
	items = rn.deleteWithRetries(ctx, items)
	for _, tg := range items {
		unclean[tg.tenantID] = true
	}
	networks, err := rn.undeclaredTenants(ctx)
	if err != nil {
		rn.report.Errors = append(rn.report.Errors, fmt.Errorf("list declared tenants: %w", err))
		for _, id := range removed {
			unclean[id] = true
		}
	}
	networks = slices.DeleteFunc(networks, func(tg pruneTarget) bool { return unclean[tg.name] })
	networks = rn.deleteWithRetries(ctx, networks)
	for _, tg := range networks {
		unclean[tg.name] = true
	}
	rn.report.PruneDeferred = len(items) + len(networks)
	return slices.DeleteFunc(slices.Clone(removed), func(id string) bool { return !unclean[id] })
}

// deleteWithRetries deletes the items in passes and returns those still refused.
func (rn *run) deleteWithRetries(ctx context.Context, pending []pruneTarget) []pruneTarget {
	for pass := 0; len(pending) > 0 && pass <= rn.r.opts.Retries; pass++ {
		pending = rn.deleteItems(ctx, pending)
	}
	return pending
}

// pruneTarget is one item to delete.
type pruneTarget struct {
	kind     declaredKind
	tenantID string
	name     string
}

// holders returns the items the directory declares, by the service's name of their kind.
func (rn *run) holders() map[string]held {
	out := map[string]held{}
	for _, res := range rn.declaredResources() {
		d := rn.kindOf(res.Kind)
		if d == "" {
			continue
		}
		if out[d] == nil {
			out[d] = held{}
		}
		out[d].add(res.Tenant, res.UID(), res.Name)
	}
	// Every console resource holds its source, also one that cannot be projected now or whose tenant is not active:
	// deleting a source detaches the triggers made on it, and keelgate-triggers refuses deliveries for such a tenant.
	for _, res := range rn.in.resources {
		if res.Kind != v1.KindIntegration {
			continue
		}
		d := rn.kindOf(v1.KindTriggerSource)
		if out[d] == nil {
			out[d] = held{}
		}
		out[d].add(res.TenantID, declarative.ConsoleUID(res.ID), res.Name)
	}
	return out
}

// undeclaredItems lists the tenants' items the directory does not declare, from the kinds that reference to the kinds
// referenced, and the tenants a list failed for.
func (rn *run) undeclaredItems(ctx context.Context, tenants map[string]bool) (out []pruneTarget, unlisted map[string]bool) {
	holders := rn.holders()
	unlisted = map[string]bool{}
	for _, t := range slices.Backward(tiers) {
		client := t.client(rn.r.opts.Clients)
		if client == nil || rn.console() && t.kind != v1.KindTriggerSource {
			continue
		}
		// A platform-wide kind is listed once. Its service ignores the tenant, so a list under a tenant would name every
		// item as one that tenant does not declare.
		scopes := sortedKeys(tenants)
		if manifest.PlatformWide(t.kind) {
			scopes = []string{declarative.PlatformTenant}
		}
		for _, tenantID := range scopes {
			items, err := client.List(ctx, t.name, tenantID)
			if err != nil {
				rn.report.Errors = append(rn.report.Errors, fmt.Errorf("list declared %s for tenant %q: %w", t.name, tenantID, err))
				unlisted[tenantID] = true
				continue
			}
			for _, d := range items {
				// Each writer deletes what it created. The items of an import go with their repository.
				if !declarative.IsRepositoryUID(d.UID) && declarative.IsConsoleUID(d.UID) == rn.console() && !holders[t.name].holds(tenantID, d) {
					out = append(out, pruneTarget{t.declaredKind, tenantID, d.Name})
				}
			}
		}
	}
	return out, unlisted
}

// undeclaredTenants lists the tenants the directory does not declare.
func (rn *run) undeclaredTenants(ctx context.Context) ([]pruneTarget, error) {
	client := tenantKind.client(rn.r.opts.Clients)
	if client == nil {
		return nil, nil
	}
	items, err := client.List(ctx, tenantKind.name, declarative.PlatformTenant)
	var out []pruneTarget
	for _, d := range items {
		if rn.set.Get(manifest.Key{Kind: v1.KindKeelgateTenant, Name: d.Name}) == nil {
			out = append(out, pruneTarget{tenantKind, d.Name, d.Name})
		}
	}
	return out, err
}

// deleteItems deletes the items and returns those a service refused for now.
func (rn *run) deleteItems(ctx context.Context, items []pruneTarget) []pruneTarget {
	var refused []pruneTarget
	for _, tg := range items {
		err := tg.kind.client(rn.r.opts.Clients).Delete(ctx, tg.kind.name, tg.tenantID, tg.name)
		if err != nil {
			rn.r.opts.Logger.Warn(ctx, "declared item delete deferred",
				logging.Field{Key: "kind", Value: tg.kind.name},
				logging.Field{Key: "tenant", Value: tg.tenantID},
				logging.Field{Key: "name", Value: tg.name},
				logging.Field{Key: "error", Value: err.Error()})
			refused = append(refused, tg)
			continue
		}
		rn.report.Pruned = append(rn.report.Pruned, fmt.Sprintf("%s %s/%s", tg.kind.name, tg.tenantID, tg.name))
	}
	return refused
}

// declaredResources lists every resource the directory declares for the
// Applier contract, whatever its outcome: a resource that is waiting or was
// refused still holds its item, so a slow reference never deletes it. A
// standalone TriggerSource an Integration should provide holds none.
func (rn *run) declaredResources() []*manifest.Resource {
	var out []*manifest.Resource
	for _, t := range tiers {
		for _, res := range rn.set.OfKind(t.kind) {
			if !rn.r.tenantActive(rn.set, res) {
				continue
			}
			if ts, ok := res.Typed.(*v1.TriggerSource); ok && providesSource(ts.Spec.Provider) {
				continue
			}
			out = append(out, res)
		}
	}
	for _, ig := range rn.igs {
		if !rn.r.tenantActive(rn.set, ig.res) {
			continue
		}
		switch {
		case ig.triggerSource != nil:
			out = append(out, ig.triggerSource)
		case ig.problem != "":
			// The Integration is still declared, so its source stays: deleting it would lose the webhook address and
			// the triggers on it.
			out = append(out, &manifest.Resource{Kind: v1.KindTriggerSource, Name: ig.res.Name, Namespace: ig.res.Namespace, Tenant: ig.res.Tenant})
		}
	}
	return out
}

// kindOf returns the Applier kind of a manifest kind.
func (rn *run) kindOf(kind string) string {
	i := slices.IndexFunc(tiers, func(t struct {
		kind string
		declaredKind
	}) bool {
		return t.kind == kind
	})
	if i < 0 {
		return ""
	}
	return tiers[i].name
}

// sweepLinks tells identity which integrations each tenant still declares, so
// it unlinks the accounts of the others.
func (rn *run) sweepLinks(ctx context.Context) {
	if rn.r.opts.SweepLinks == nil {
		return
	}
	keep := rn.keepDeclaredLinks()
	if rn.console() {
		keep = rn.keepConsoleLinks()
	}
	for _, tenantID := range sortedKeys(keep) {
		if err := rn.r.opts.SweepLinks(ctx, tenantID, keep[tenantID]); err != nil {
			rn.report.Errors = append(rn.report.Errors, fmt.Errorf("remove the account links of tenant %q: %w", tenantID, err))
		}
	}
}

// keepDeclaredLinks lists the integrations each active tenant declares.
func (rn *run) keepDeclaredLinks() map[string][]IntegrationRef {
	keep := map[string][]IntegrationRef{}
	for _, t := range rn.set.Tenants() {
		if t.TenantSpec().IsActive() {
			keep[t.Name] = []IntegrationRef{}
		}
	}
	for _, ig := range rn.igs {
		if _, ok := keep[ig.res.Tenant]; ok {
			keep[ig.res.Tenant] = append(keep[ig.res.Tenant], IntegrationRef{Name: ig.res.Name, UID: ig.res.UID()})
		}
	}
	return keep
}
