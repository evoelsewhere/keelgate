package api

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/grants"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/roles"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/vocabulary"
)

// The people of a factory on a real store: who has what, a role that is given, changed and taken away, and access that
// follows an agent which leaves.
func TestPostgres_FactoryPeople(t *testing.T) {
	r := newScopeRace(t)
	ctx := context.Background()
	id, other, slug := uuid.NewString(), uuid.NewString(), "helper-"+uuid.NewString()[:8]
	declare := func(scope string, path []string, resource, action string, requires ...string) {
		t.Helper()
		if requires == nil {
			requires = []string{}
		}
		if _, err := r.vocab.Upsert(ctx, &vocabulary.ScopeEntry{Scope: scope, ResourceType: resource, PathSegments: path, Action: action, RegisteredBy: r.owner, Requires: requires}); err != nil {
			t.Fatal(err)
		}
	}
	seesAgent := "agents:types:" + slug + ":read"
	declare(seesAgent, []string{"types", slug}, "agents", "read")
	for _, f := range []string{id, other} {
		declare("factories:"+f+":read", []string{f}, "factories", "read", seesAgent)
		declare("factories:"+f+":run", []string{f}, "factories", "run", "factories:"+f+":read")
		declare("factories:"+f+":triggers:switch", []string{f, "triggers"}, "factories", "switch")
		declare("factories:"+f+":triggers:write", []string{f, "triggers"}, "factories", "write")
		declare("factories:"+f+":agents:delegated:write", []string{f, "agents", "delegated"}, "factories", "write")
		declare("factories:"+f+":agents:autonomous:write", []string{f, "agents", "autonomous"}, "factories", "write")
		declare("factories:"+f+":manage", []string{f}, "factories", "manage")
	}
	if _, err := r.svc.CreateGrant(ctx, r.tenant, grants.PrincipalTypeHuman, "ann", []string{"factories:" + other + ":run"}, nil, false); err != nil {
		t.Fatal(err)
	}
	// Given in Policy together with something else.
	if _, err := r.svc.CreateGrant(ctx, r.tenant, grants.PrincipalTypeHuman, "bob", []string{"factories:" + id + ":run", seesAgent}, nil, false); err != nil {
		t.Fatal(err)
	}
	for role, scopes := range map[string][]string{"desk": {"factories:" + id + ":read"}, "others": {seesAgent}} {
		if err := r.roles.Upsert(ctx, &roles.RoleEntry{TenantID: r.tenant, Role: role, Scopes: scopes}); err != nil {
			t.Fatal(err)
		}
	}
	people := func() *factoryPeople {
		t.Helper()
		p, err := r.svc.FactoryPeople(ctx, r.tenant, id)
		if err != nil {
			t.Fatal(err)
		}
		// The roles of the platform hold what the vocabulary of this database has.
		p.Groups = slices.DeleteFunc(p.Groups, func(g factoryGroup) bool { return g.Reserved })
		return p
	}
	set := func(who, role string) error {
		t.Helper()
		if given, ok := policy.FactoryRoleNamed(role); ok {
			return r.svc.SetFactoryRole(ctx, r.tenant, id, who, &given)
		}
		return r.svc.SetFactoryRole(ctx, r.tenant, id, who, nil)
	}
	desk := []factoryGroup{{Name: "desk", Role: "viewer"}}
	bob := []factoryPerson{{"bob", "runner"}}
	for _, step := range []struct {
		who, role string
		want      factoryPeople
	}{
		{"nobody", "", factoryPeople{[]factoryPerson{}, bob, desk}},
		{"ann", "viewer", factoryPeople{[]factoryPerson{{"ann", "viewer"}}, bob, desk}},
		{"ann", "manager", factoryPeople{[]factoryPerson{{"ann", "manager"}}, bob, desk}},
		{"ann", "builder", factoryPeople{[]factoryPerson{{"ann", "builder"}}, bob, desk}},
		{"ann", "runner", factoryPeople{[]factoryPerson{{"ann", "runner"}}, bob, desk}},
		// What bob holds elsewhere stays, and is more.
		{"bob", "viewer", factoryPeople{[]factoryPerson{{"ann", "runner"}, {"bob", "viewer"}}, bob, desk}},
		{"ann", "viewer", factoryPeople{[]factoryPerson{{"ann", "viewer"}, {"bob", "viewer"}}, bob, desk}},
		{"bob", "", factoryPeople{[]factoryPerson{{"ann", "viewer"}}, bob, desk}},
	} {
		if err := set(step.who, step.role); err != nil {
			t.Fatal(err)
		}
		if got := people(); !reflect.DeepEqual(*got, step.want) {
			t.Errorf("after %s is %q: %+v\nwant %+v", step.who, step.role, *got, step.want)
		}
	}
	held, _, err := r.grants.List(ctx, r.tenant, grants.PrincipalTypeHuman, "ann", 0, 0)
	if err != nil || len(held) != 2 {
		t.Errorf("ann has %d grants, want one for each factory, %v", len(held), err)
	}
	sees := func() bool {
		t.Helper()
		scopes, err := r.svc.EffectiveScopes(ctx, r.tenant, "HUMAN", "ann", nil)
		if err != nil {
			t.Fatal(err)
		}
		return slices.Contains(scopes, seesAgent)
	}
	if err := r.grants.Delete(ctx, held[slices.IndexFunc(held, func(g *grants.Grant) bool { return g.Scopes[0] == "factories:"+other+":run" })].ID, r.tenant); err != nil {
		t.Fatal(err)
	}
	if !sees() {
		t.Error("the factory does not carry its agent")
	}
	declare("factories:"+id+":read", []string{id}, "factories", "read")
	if sees() {
		t.Error("an agent that left the factory is still seen")
	}
	// A factory that is gone, or General, has no scope to give.
	var unknown *ScopeVocabularyError
	if err := r.svc.SetFactoryRole(ctx, r.tenant, "general", "ann", &policy.FactoryRoles[0]); !errors.As(err, &unknown) {
		t.Errorf("a role in General = %v", err)
	}
}
