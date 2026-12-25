package api

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/grants"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/roles"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/routes"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/vocabulary"
)

var errWrite = errors.New("connection reset")

// brokenPurgeRoles fails the purge of the roles while err is set.
type brokenPurgeRoles struct {
	roles.Repository
	err error
}

func (r *brokenPurgeRoles) PurgeScopeFromAll(ctx context.Context, scope string) error {
	if r.err != nil {
		return r.err
	}
	if r.Repository == nil {
		return nil
	}
	return r.Repository.PurgeScopeFromAll(ctx, scope)
}

// orphanVocab holds one scope its service no longer declares, and keeps it when
// the cascade fails, as the transaction of the real store does.
type orphanVocab struct {
	vocabulary.Repository
	orphans []string
}

func (v *orphanVocab) Upsert(context.Context, *vocabulary.ScopeEntry) (bool, error) {
	return false, nil
}

func (v *orphanVocab) DeleteOrphans(ctx context.Context, _ string, _, _ []string, cascade func(context.Context, string) error) ([]string, error) {
	for _, scope := range v.orphans {
		if err := cascade(ctx, scope); err != nil {
			return nil, err
		}
	}
	deleted := v.orphans
	v.orphans = nil
	return deleted, nil
}

type recordingGrants struct {
	grants.Repository
	purged []string
}

func (g *recordingGrants) PurgeScopeFromAll(_ context.Context, scope string) error {
	g.purged = append(g.purged, scope)
	return nil
}

func keepOnly(scope string) []routes.ScopeDeclaration {
	return []routes.ScopeDeclaration{{Scope: scope, ResourceType: "test", Action: "read", PathSegments: []string{}}}
}

func TestRegisterRoutes_AFailedScopeRemovalFailsAndIsRepeated(t *testing.T) {
	vocab := &orphanVocab{orphans: []string{"inference:old:use"}}
	grantRepo := &recordingGrants{}
	roleRepo := &brokenPurgeRoles{err: errWrite}
	routeRepo := newFakeRouteRepo()
	s := &Service{vocabRepo: vocab, grantRepo: grantRepo, roleRepo: roleRepo, routeStore: routes.NewStore(),
		routeRepo: routeRepo, rebuild: &countingKicker{}, logger: logging.NewLoggerWithOutput(io.Discard)}
	register := func() error {
		return s.RegisterRoutesWithPrune(context.Background(), "inference-gateway", "", nil, keepOnly("inference:invoke"), true)
	}

	if err := register(); !errors.Is(err, errWrite) {
		t.Fatalf("registration with a failing purge = %v, want the failure", err)
	}
	if stored, _ := routeRepo.List(context.Background()); len(stored) != 0 || kicks(s) != 0 {
		t.Errorf("after the failure: %d registrations stored, %d rebuilds asked for", len(stored), kicks(s))
	}

	roleRepo.err = nil
	grantRepo.purged = nil
	if err := register(); err != nil {
		t.Fatalf("repeated registration: %v", err)
	}
	if !slices.Equal(grantRepo.purged, []string{"inference:old:use"}) || len(vocab.orphans) != 0 || kicks(s) != 1 {
		t.Errorf("repeated registration purged %v, left %v, asked for %d rebuilds", grantRepo.purged, vocab.orphans, kicks(s))
	}
}

// The scope, the grants and the roles change together or not at all.
func TestPostgres_ScopeRemoval_IsAllOrNothing(t *testing.T) {
	dsn := os.Getenv("KEELGATE_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set KEELGATE_TEST_DB_URL to run policy Postgres integration tests")
	}
	ctx := context.Background()
	raw, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	service, tenant := "test-"+uuid.NewString(), "test-"+uuid.NewString()
	t.Cleanup(func() {
		_, _ = raw.Exec(ctx, `DELETE FROM policy_scope_vocabulary WHERE registered_by = $1`, service)
		for _, table := range []string{"policy_grants", "policy_role_scopes", "event_outbox"} {
			_, _ = raw.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id = $1`, tenant)
		}
		raw.Close()
	})
	db := storage.NewPool(raw)
	vocab, grantRepo := vocabulary.NewPostgresRepository(db), grants.NewPostgresRepository(db)
	roleRepo := &brokenPurgeRoles{Repository: roles.NewPostgresRepository(db), err: errWrite}

	gone, kept := "test:"+service+":gone", "test:"+service+":kept"
	if _, err := vocab.Upsert(ctx, &vocabulary.ScopeEntry{Scope: gone, ResourceType: "test", Action: "gone", RegisteredBy: service}); err != nil {
		t.Fatalf("seed scope: %v", err)
	}
	grant := &grants.Grant{TenantID: tenant, PrincipalType: grants.PrincipalTypeAgent, PrincipalID: "agent:a", Scopes: []string{gone, kept}}
	if err := grantRepo.Create(ctx, grant); err != nil {
		t.Fatalf("seed grant: %v", err)
	}
	if err := roleRepo.Upsert(ctx, &roles.RoleEntry{TenantID: tenant, Role: "engineer", Scopes: []string{gone, kept}}); err != nil {
		t.Fatalf("seed role: %v", err)
	}
	s := &Service{vocabRepo: vocab, grantRepo: grantRepo, roleRepo: roleRepo, routeStore: routes.NewStore(),
		routeRepo: newFakeRouteRepo(), rebuild: &countingKicker{}, logger: logging.NewLoggerWithOutput(io.Discard)}

	// holders reports whether the vocabulary, the grant and the role hold the scope.
	holders := func() [3]bool {
		listed, err := vocab.Exists(ctx, gone)
		if err != nil {
			t.Fatal(err)
		}
		g, err := grantRepo.GetByID(ctx, grant.ID)
		if err != nil {
			t.Fatal(err)
		}
		r, err := roleRepo.GetByRole(ctx, tenant, "engineer")
		if err != nil {
			t.Fatal(err)
		}
		return [3]bool{listed, slices.Contains(g.Scopes, gone), slices.Contains(r.Scopes, gone)}
	}
	register := func(keep ...string) error {
		return s.RegisterRoutesWithPrune(ctx, service, "", nil, keepOnly(kept), true, keep...)
	}

	// Something the service has and does not declare now keeps its scopes.
	if err := register("test:other:", "test:"+service+":go"); err != nil {
		t.Errorf("registration that keeps the scope: %v", err)
	}
	if got := holders(); got != [3]bool{true, true, true} {
		t.Fatalf("a kept scope is in the list, grant, role: %v; want all three", got)
	}

	if err := register("test:other:"); !errors.Is(err, errWrite) {
		t.Errorf("registration with a failing purge = %v, want the failure", err)
	}
	if got := holders(); got != [3]bool{true, true, true} {
		t.Fatalf("after the failure the scope is in the list, grant, role: %v; want all three", got)
	}

	roleRepo.err = nil
	if err := register(); err != nil {
		t.Fatalf("repeated registration: %v", err)
	}
	if got := holders(); got != [3]bool{} {
		t.Errorf("after the removal the scope is in the list, grant, role: %v; want none", got)
	}
}
